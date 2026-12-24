package service

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"log/slog"

	"note_all_backend/global"
	"note_all_backend/models"
	"note_all_backend/pkg/prompt"
	"note_all_backend/pkg/synonym"
)

// AgentResponse Agent 响应结构
type AgentResponse struct {
	Content    string          `json:"content"`    // 最终回复
	SessionID  uint            `json:"session_id"` // 会话 ID
	References []ReferenceItem `json:"references"` // 引用文档
	Intent     string          `json:"intent"`     // 意图类型
	Confidence float32         `json:"confidence"` // 意图置信度
	ToolCalls  []ToolCallInfo  `json:"tool_calls"` // 工具调用过程
}

// ReferenceItem 文档级引用
type ReferenceItem struct {
	DocumentID uint    `json:"document_id"`
	Title      string  `json:"title"`
	Summary    string  `json:"summary"`
	Relevance  float32 `json:"relevance"`
}

// Agent 核心组件
type Agent struct {
	sessionManager *SessionManager
	intentAnalyzer *IntentAnalyzer
	queryRewriter  *QueryRewriter
	toolExecutor   *ToolExecutor
}

// defaultAgent 全局单例 Agent
var defaultAgent = NewAgent()

// NewAgent 创建 Agent
func NewAgent() *Agent {
	te := NewToolExecutor()

	// 注册前置钩子
	te.PreExecuteHooks[ToolSaveNote] = func(call *ToolCall, previousResults []ToolResult, state *QueryState) error {
		if len(previousResults) > 0 && previousResults[len(previousResults)-1].Output != "" {
			if call.Parameters == nil {
				call.Parameters = make(map[string]interface{})
			}
			if content, ok := call.Parameters["content"].(string); !ok || content == "" {
				call.Parameters["content"] = previousResults[len(previousResults)-1].Output
			}
			if title, ok := call.Parameters["title"].(string); !ok || title == "" {
				call.Parameters["title"] = "整理笔记_" + time.Now().Format("2006-01-02")
			}
		}
		return nil
	}

	te.PreExecuteHooks[ToolGenerate] = func(call *ToolCall, previousResults []ToolResult, state *QueryState) error {
		if state != nil && len(state.Messages) > 0 {
			if call.Parameters == nil {
				call.Parameters = make(map[string]interface{})
			}
			prompt, _ := call.Parameters["prompt"].(string)
			if prompt == "" {
				prompt, _ = call.Parameters["query"].(string)
			}
			if strings.Contains(prompt, "基于当前对话") || strings.Contains(prompt, "基于上下文") {
				historyText := "\n\n【参考当前对话历史】开始：\n"
				for _, msg := range state.Messages {
					if !strings.Contains(msg.Content, "需要确认：工具") && !strings.Contains(msg.Content, "[[") && msg.Content != "" {
						historyText += fmt.Sprintf("[%s]: %s\n", msg.Role, msg.Content)
					}
				}
				historyText += "【参考当前对话历史】结束\n"
				call.Parameters["prompt"] = prompt + historyText
			}
		}
		return nil
	}

	return &Agent{
		sessionManager: NewSessionManager(),
		intentAnalyzer: NewIntentAnalyzer(),
		queryRewriter:  NewQueryRewriter(),
		toolExecutor:   te,
	}
}

// BuildSystemPrompt 构建全局系统提示词
func (a *Agent) BuildSystemPrompt(includeMemory bool) string {
	var sb strings.Builder

	// 0. 身份与基本定位 (Identity)
	sb.WriteString(prompt.Get("system_identity", "=== IDENTITY ===\nYou are **NAIA (Note-All Intelligence Agent)**...\n"))

	// 1. 基础协议与 ReAct 规范 (Global Protocol)
	sb.WriteString(prompt.Get("system_core_protocol", "=== CORE PROTOCOL ===\n...\n"))
	sb.WriteString("=== CITATION FORMAT ===\nWhen a fact comes from a retrieved note, cite it inline with [[完整笔记标题]] using the exact title shown in the supplied note context. Do not use 《》 or shortened titles as citation markup, and only cite notes you actually used.\n\n")

	// 3. 记录协议 (Record Protocol)
	sb.WriteString(prompt.Get("system_record_protocol", "=== RECORD PROTOCOL ===\n...\n"))
	sb.WriteString("=== STRUCTURED DATA TOOL ===\n")
	sb.WriteString("For precise counting, aggregation, time-range filtering, keyword containment, sorting or structured listing over the note database, call `Action: sql_query({\"query\": \"<用户自然语言问题>\"})` instead of semantic search. The tool generates and executes a read-only SQL query and returns the organized result.\n\n")

	if includeMemory {
		// 2. 身份与记忆 (Memory & Identity)
		memory := GetMemoryManager()
		sb.WriteString(memory.GetMemoryPrompt())
		sb.WriteString("\n")
	}

	// 3. 技能列表 (Capabilities)
	sb.WriteString("=== AVAILABLE SKILLS ===\n")
	registry := GetSkillRegistry()
	for _, skill := range registry.List() {
		sb.WriteString(fmt.Sprintf("- %s: %s (Usage: %s)\n", skill.Name(), skill.Description(), skill.Usage()))
	}

	return sb.String()
}

// AgentAsk 提供简化的包级调用，注入 TraceID
func AgentAsk(ctx context.Context, sessionID uint, query string) (*AgentResponse, error) {
	return AgentAskStream(ctx, sessionID, query, nil)
}

// AgentAskStream 与 AgentAsk 相同，但会把最终回答的增量文本实时交给 onToken。
func AgentAskStream(ctx context.Context, sessionID uint, query string, onToken func(string)) (*AgentResponse, error) {
	traceID := uuid.New().String()
	ctx = context.WithValue(ctx, "trace_id", traceID)
	return defaultAgent.ask(ctx, sessionID, query, onToken)
}

// Ask 执行问答流程（使用 QueryLoop 状态机）
func (a *Agent) Ask(ctx context.Context, sessionID uint, query string) (*AgentResponse, error) {
	return a.ask(ctx, sessionID, query, nil)
}

func (a *Agent) ask(ctx context.Context, sessionID uint, query string, onToken func(string)) (*AgentResponse, error) {
	requestStartedAt := time.Now()
	var firstTokenAt time.Time
	if onToken != nil {
		userOnToken := onToken
		onToken = func(delta string) {
			if firstTokenAt.IsZero() {
				firstTokenAt = time.Now()
			}
			userOnToken(delta)
		}
	}
	traceID, _ := ctx.Value("trace_id").(string)
	slog.InfoContext(ctx, "========== 开始处理 ==========", "trace_id", traceID)
	slog.InfoContext(ctx, "会话请求参数", "sessionID", sessionID, "input_len", len([]rune(query)), "trace_id", traceID)

	originalQuery := query // 保存原始输入，用于后续持久化历史

	// 1. 加载会话历史
	session, err := a.sessionManager.LoadSession(sessionID)
	if err != nil {
		log.Printf("[Agent] [警告] 加载会话失败: %v，创建新会话", err)
		session = &ConversationSession{
			ID:       0,
			Messages: []ConversationMessage{},
			Context:  &SessionContext{},
		}
	} else {
		log.Printf("[Agent] 会话历史: %d 条消息, %d 个活跃文档", len(session.Messages), len(session.Context.ActiveDocuments))
	}

	// 1.2 处理提及 (Mentions [[Title]])
	a.processMentions(&query, session.Context)

	// 1.2.5 检查高风险确认指令令牌
	var confirmedTools []Tool
	var explicitIntentOverride bool
	var explicitIntent IntentResult

	if strings.Contains(query, "[[session_confirm:generate]]") {
		// 加入本 Session 授权列表
		alreadyConfirmed := false
		for _, t := range session.Context.ConfirmedTools {
			if t == "generate" {
				alreadyConfirmed = true
				break
			}
		}
		if !alreadyConfirmed {
			session.Context.ConfirmedTools = append(session.Context.ConfirmedTools, "generate")
			// 立即持久化保存授权状态到会话上下文！
			a.sessionManager.UpdateContext(session.ID, session.Context)
		}

		confirmedTools = append(confirmedTools, ToolGenerate)
		query = strings.ReplaceAll(query, "[[session_confirm:generate]]", "")
		explicitIntent = IntentResult{Type: IntentRecord, Confidence: 1.0}
		explicitIntentOverride = true
	} else if strings.Contains(query, "[[confirm:generate]]") {
		confirmedTools = append(confirmedTools, ToolGenerate)
		query = strings.ReplaceAll(query, "[[confirm:generate]]", "")
		// 强行设为记录意图，让它继续“总结+保存”多步任务
		explicitIntent = IntentResult{Type: IntentRecord, Confidence: 1.0}
		explicitIntentOverride = true
	} else if strings.Contains(query, "[[tool:summarize]]") {
		explicitIntent = IntentResult{Type: IntentSummarize, Confidence: 1.0}
		query = strings.ReplaceAll(query, "[[tool:summarize]]", "")
		explicitIntentOverride = true
	} else if strings.Contains(query, "[[tool:search]]") {
		explicitIntent = IntentResult{Type: IntentSearch, Confidence: 1.0}
		query = strings.ReplaceAll(query, "[[tool:search]]", "")
		explicitIntentOverride = true
	} else if strings.Contains(query, "[[tool:compare]]") {
		explicitIntent = IntentResult{Type: IntentCompare, Confidence: 1.0}
		query = strings.ReplaceAll(query, "[[tool:compare]]", "")
		explicitIntentOverride = true
	} else if strings.Contains(query, "[[tool:generate]]") {
		explicitIntent = IntentResult{Type: IntentGenerate, Confidence: 1.0}
		query = strings.ReplaceAll(query, "[[tool:generate]]", "")
		explicitIntentOverride = true
	} else if strings.Contains(query, "[[tool:save_note]]") {
		explicitIntent = IntentResult{Type: IntentRecord, Confidence: 1.0}
		query = strings.ReplaceAll(query, "[[tool:save_note]]", "")
		explicitIntentOverride = true
	} else if strings.Contains(query, "[[tool:sql_query]]") {
		explicitIntent = IntentResult{Type: IntentSQLQuery, Confidence: 1.0}
		query = strings.ReplaceAll(query, "[[tool:sql_query]]", "")
		explicitIntentOverride = true
	}

	// 将本 Session 已经持久化授权的工具自动并入本次的 confirmedTools 列表中
	for _, ct := range session.Context.ConfirmedTools {
		toolType := Tool(ct)
		// 检查是否已经在 confirmedTools 中
		exists := false
		for _, t := range confirmedTools {
			if t == toolType {
				exists = true
				break
			}
		}
		if !exists {
			confirmedTools = append(confirmedTools, toolType)
		}
	}

	inferenceQuery := strings.TrimSpace(query)

	// 2. 分析意图（在 QueryLoop 之前）
	var intent IntentResult
	intentStartedAt := time.Now()
	if explicitIntentOverride {
		intent = explicitIntent
	} else {
		intent = a.intentAnalyzer.Analyze(query, session.Messages, session.Context)
	}
	log.Printf("[Agent] 意图分析结果: type=%s, confidence=%.2f, duration_ms=%d",
		intent.Type, intent.Confidence, time.Since(intentStartedAt).Milliseconds())
	if intent.Type == IntentMultiStep && len(intent.SubTasks) > 0 {
		log.Printf("[Agent] 多步任务拆解: %d 个子任务", len(intent.SubTasks))
		for i, sub := range intent.SubTasks {
			log.Printf("[Agent]   子任务[%d]: intent=%s, query_len=%d", i+1, sub.Intent, len([]rune(sub.Query)))
		}
	}
	// 2.5 智能决策是否拼入长期记忆画像，并构建全局系统提示词
	includeMemory := shouldIncludeMemory(originalQuery, intent)
	systemPrompt := a.BuildSystemPrompt(includeMemory)
	if includeMemory {
		log.Printf("[Agent] 决策结果: 载入全局用户长期记忆画像")
	} else {
		log.Printf("[Agent] 决策结果: 意图明确且无主动拉起，保持提示词清爽，不载入记忆")
	}

	// 2.7 隐式话题切换检测：如果判定为独立的大任务意图（如检索、总结、对比、生成），且当前新 query 与最近历史没有词汇/实体级语义关联，
	// 说明用户在当前窗口发起了全新的提问，隐式作为新话题处理，清空冗余的历史消息与上下文包袱，避免前文覆盖污染！
	if len(session.Messages) > 0 && !explicitIntentOverride {
		isMajorIntent := intent.Type == IntentNewTopic ||
			intent.Type == IntentSearch ||
			intent.Type == IntentSummarize ||
			intent.Type == IntentCompare ||
			intent.Type == IntentGenerate ||
			intent.Type == IntentMultiStep

		if isMajorIntent && !IsRelatedToHistory(query, session.Messages) {
			log.Printf("[Agent] 检测到用户发起了与前文完全不关联的新提问 (%s)，自动执行隐式话题切换，清空旧历史以防覆盖！", intent.Type)
			session.Context = &SessionContext{}
			session.Messages = []ConversationMessage{}
		}
	}

	// 3. 创建 QueryLoop 状态
	state := NewQueryState(session.ID, session.Messages, session.Context)
	state.OnToken = onToken

	// 4. 根据意图类型，决定初始工具调用
	var initialToolCalls []ToolCall
	switch intent.Type {
	case IntentMultiStep:
		// 多步任务：按意图构建工具调用序列
		for _, subTask := range intent.SubTasks {
			initialToolCalls = append(initialToolCalls, ToolCall{
				Tool:       mapSubIntentToTool(subTask.Intent),
				Parameters: map[string]interface{}{"query": subTask.Query},
			})
		}
	case IntentSearch:
		initialToolCalls = []ToolCall{{Tool: ToolSearch, Parameters: map[string]interface{}{"query": cleanQueryForSearch(query)}}}
	case IntentSummarize:
		if len(session.Context.ActiveDocuments) > 0 {
			initialToolCalls = []ToolCall{{
				Tool: ToolSummarize,
				Parameters: map[string]interface{}{
					"query":     query,
					"documents": append([]uint(nil), session.Context.ActiveDocuments...),
				},
			}}
		} else {
			initialToolCalls = []ToolCall{
				{Tool: ToolSearch, Parameters: map[string]interface{}{"query": cleanQueryForSearch(query)}},
				{Tool: ToolSummarize, Parameters: map[string]interface{}{"query": query}},
			}
		}
	case IntentCompare:
		if len(session.Context.ActiveDocuments) >= 2 {
			initialToolCalls = []ToolCall{{
				Tool: ToolCompare,
				Parameters: map[string]interface{}{
					"query":     query,
					"documents": append([]uint(nil), session.Context.ActiveDocuments...),
				},
			}}
		} else {
			initialToolCalls = []ToolCall{
				{Tool: ToolSearch, Parameters: map[string]interface{}{"query": cleanQueryForSearch(query)}},
				{Tool: ToolCompare, Parameters: map[string]interface{}{"query": query}},
			}
		}
	case IntentGenerate:
		params := map[string]interface{}{"query": query}
		if len(session.Context.ActiveDocuments) > 0 {
			params["documents"] = append([]uint(nil), session.Context.ActiveDocuments...)
		}
		initialToolCalls = []ToolCall{{Tool: ToolGenerate, Parameters: params}}
	case IntentSQLQuery:
		initialToolCalls = []ToolCall{{Tool: ToolSQLQuery, Parameters: map[string]interface{}{"query": query}}}
	case IntentFollowUp, IntentClarify:
		// 追问/澄清：如果已有文档，不触发新检索
		if len(session.Context.ActiveDocuments) > 0 {
			// 有活跃文档，直接让 LLM 处理（不触发新检索）
			log.Printf("[Agent] 追问模式: 有 %d 个活跃文档，不触发新检索", len(session.Context.ActiveDocuments))
			initialToolCalls = nil // 不设置工具调用
		} else {
			// 无活跃文档，使用查询重写检索
			rewrite := a.queryRewriter.Rewrite(query, session.Messages, session.Context)
			initialToolCalls = []ToolCall{{Tool: ToolSearch, Parameters: map[string]interface{}{"query": rewrite.RewrittenQuery}}}
		}
	case IntentFreeChat:
		// 随意闲聊：绝对不触发任何工具调用（包括 ToolSearch），保持最高清爽度
		log.Printf("[Agent] 检测到闲聊意图 (free_chat)，纯文本直接对话，不调用工具")
		initialToolCalls = nil
	case IntentSwitch:
		// 切换话题：清空上下文
		session.Context = &SessionContext{}
		session.Messages = []ConversationMessage{}
		state = NewQueryState(session.ID, session.Messages, session.Context)
		initialToolCalls = []ToolCall{{Tool: ToolSearch, Parameters: map[string]interface{}{"query": query}}}
	case IntentRecord:
		// 记录意图安全检查：如果是疑问句（如“怎么保存”、“如何记笔记”），不触发自动保存，转为 RAG 回答
		if isQuestion(query) {
			log.Printf("[Agent] 记录意图检测到疑问特征，转为 RAG 回答")
			initialToolCalls = []ToolCall{{Tool: ToolSearch, Parameters: map[string]interface{}{"query": query}}}
		} else {
			// 确认为“记录指令”：智能寻找上一轮 Assistant 的高质量生成内容，直接秒级保存
			var lastAssistantContent string
			for i := len(session.Messages) - 1; i >= 0; i-- {
				m := session.Messages[i]
				// 排除权限确认警告等干扰类系统日志
				if m.Role == "assistant" && !strings.Contains(m.Content, "需要确认：工具") && m.Content != "" {
					lastAssistantContent = m.Content
					break
				}
			}

			if lastAssistantContent != "" {
				log.Printf("[Agent] 找到上一轮 Assistant 生成的有效内容(长度: %d)，直接继承并单步保存", len(lastAssistantContent))

				// 智能提取回答的首个大标题 `# ` 作为笔记名称
				noteTitle := ""
				lines := strings.Split(lastAssistantContent, "\n")
				for _, line := range lines {
					line = strings.TrimSpace(line)
					if strings.HasPrefix(line, "# ") {
						noteTitle = strings.TrimPrefix(line, "# ")
						break
					}
					if strings.HasPrefix(line, "## ") {
						noteTitle = strings.TrimPrefix(line, "## ")
						break
					}
				}
				if noteTitle == "" {
					noteTitle = "整理笔记_" + time.Now().Format("2006-01-02")
				}

				// 截取标题长度防止过长
				if len(noteTitle) > 100 {
					noteTitle = noteTitle[:100]
				}

				initialToolCalls = []ToolCall{
					{
						Tool: ToolSaveNote,
						Parameters: map[string]interface{}{
							"title":   noteTitle,
							"content": lastAssistantContent,
						},
					},
				}
			} else {
				// 兜底：如果第一轮就说保存，则走原有的“总结+保存”多步任务
				initialToolCalls = []ToolCall{
					{Tool: ToolGenerate, Parameters: map[string]interface{}{"query": "请基于当前对话内容，整理出一份结构清晰、专业、详细的 Markdown 笔记，包含核心要点、代码片段或方案建议。"}},
					{Tool: ToolSaveNote, Parameters: map[string]interface{}{"title": "整理笔记_" + time.Now().Format("2006-01-02")}},
				}
			}
		}
	default:
		// 新话题：使用 RAG 流程
		initialToolCalls = []ToolCall{{Tool: ToolSearch, Parameters: map[string]interface{}{"query": cleanQueryForSearch(query)}}}
	}

	// 5. 设置初始工具调用
	state.ActiveToolCalls = initialToolCalls

	// 工具先执行时，也必须把本轮原始问题放进推理上下文。
	// 旧逻辑执行工具后会把 query 清空，导致 LLM 只看到“检索到若干文档”，
	// 却不知道用户究竟问了什么。
	if len(initialToolCalls) > 0 && strings.TrimSpace(query) != "" {
		state.Messages = append(state.Messages, ConversationMessage{
			Role:      "user",
			Content:   query,
			Timestamp: time.Now(),
		})
		query = ""
	}

	// 提前声明，供追问模式和循环使用
	var finalResponse *AgentResponse
	var toolCallInfos []ToolCallInfo
	var allToolResults []ToolResult // 收集所有工具执行结果

	// 5.5 追问模式：加载已有文档到 state.ToolResults 和 allToolResults（含分片）
	if len(initialToolCalls) == 0 && len(session.Context.ActiveDocuments) > 0 {
		// 加载活跃文档内容（含分片信息，用于精简上下文）
		docs, hitChunks := loadDocumentsByIDWithChunks(session.Context.ActiveDocuments, inferenceQuery)
		if len(docs) > 0 {
			// 优先使用分片上下文，若无分片则使用完整文档
			var output string
			if len(hitChunks) > 0 {
				output = BuildRAGContextFromChunks(docs, hitChunks)
			} else {
				output = BuildRAGContext(docs)
			}
			toolResult := ToolResult{
				Output:    output,
				Documents: docs,
				HitChunks: hitChunks,
			}
			state.ToolResults = []ToolResult{toolResult}
			allToolResults = []ToolResult{toolResult} // 同时加入收集列表，用于构建 References
			log.Printf("[Agent] 加载 %d 个活跃文档到上下文（含 %d 个分片）", len(docs), len(hitChunks))
		}
	}

	// 6. 执行 QueryLoop（多轮循环）
	maxIterations := 5 // 防止无限循环
	iterations := 0

loop:
	for iterations < maxIterations {
		iterations++
		log.Printf("[Agent] QueryLoop iteration=%d, tool_calls=%d", iterations, len(state.ActiveToolCalls))

		// 如果有待执行的工具调用，先执行工具
		if len(state.ActiveToolCalls) > 0 {
			results, infos, hasError := a.executeToolCalls(ctx, state, confirmedTools)
			toolCallInfos = append(toolCallInfos, infos...)
			allToolResults = append(allToolResults, results...) // 收集结果

			// 将工具结果加入状态（供 LLM 获取文档上下文）
			state.ToolResults = append(state.ToolResults, results...)

			// 将工具结果加入消息
			for _, result := range results {
				state.Messages = append(state.Messages, ConversationMessage{
					Role:      "user",
					Content:   "[工具执行结果]\n" + result.Output,
					Timestamp: time.Now(),
				})
			}

			// 如果执行失败，立即中断并返回
			if hasError {
				log.Printf("[Agent] 工具执行存在错误，中断流程并返回")
				finalResponse = a.buildResponse(results, toolCallInfos, intent, state.SessionID)
				break loop
			}
			if len(results) > 0 && results[len(results)-1].NeedsConfirmation {
				finalResponse = a.buildResponse(results, toolCallInfos, intent, state.SessionID)
				break loop
			}
			if hasFinalToolResult(results) {
				log.Printf("[Agent] 工具已直接产出最终回答，跳过重复 LLM 改写")
				finalResponse = buildDirectFinalResponse(results, toolCallInfos, intent, state.SessionID)
				break loop
			}

			// 清空已执行的工具调用
			state.ActiveToolCalls = nil
			state.TurnCount++

			// 继续循环，让 LLM 处理工具结果（下一轮不需要再次发送原始 query）
			query = ""
			continue
		}

		// 执行 QueryLoop（调用 LLM，传入系统提示词）
		result := QueryLoop(ctx, state, query, systemPrompt)

		switch result.Transition {
		case TransitionStop:
			// 正常停止
			if result.Error != nil {
				log.Printf("[Agent] QueryLoop 错误: %v", result.Error)
				// 返回部分结果（如果有）
				if result.Response != nil {
					// 合并文档引用
					result.Response.References = buildCitedReferences(result.Response.Content, extractDocsFromResults(allToolResults))
					result.Response.ToolCalls = toolCallInfos
					result.Response.Intent = string(intent.Type)
					result.Response.Confidence = intent.Confidence
					return result.Response, nil
				}
				return nil, result.Error
			}
			if result.Response != nil {
				finalResponse = result.Response
				// 合并文档引用（从工具执行结果中提取）
				finalResponse.References = buildCitedReferences(finalResponse.Content, extractDocsFromResults(allToolResults))
				finalResponse.ToolCalls = toolCallInfos
				finalResponse.Intent = string(intent.Type)
				finalResponse.Confidence = intent.Confidence
			}
			break loop // 跳出外层 for 循环

		case TransitionRecover:
			// 进入恢复分支，继续循环
			log.Printf("[Agent] 进入恢复分支，继续循环")
			query = "" // 续写时不需要新 query
			continue

		case TransitionContinue:
			// 继续循环，下一轮不需要再次发送原始 query（历史记录中已包含）
			query = ""
			continue

		case TransitionInterrupt:
			// 用户中断
			log.Printf("[Agent] 用户中断")
			return nil, fmt.Errorf("用户中断")

		default:
			log.Printf("[Agent] 未知状态转移: %s", result.Transition)
			break loop // 跳出外层 for 循环
		}
	}

	// 7. 检查是否超过最大迭代次数
	if iterations >= maxIterations && finalResponse == nil {
		log.Printf("[Agent] [警告] 超过最大迭代次数 %d，QueryLoop 未返回响应，使用 RAG 兜底", maxIterations)
	}

	// 8. 如果 QueryLoop 没有返回响应，使用 RAG 流程兜底
	if finalResponse == nil {
		log.Printf("[Agent] QueryLoop 未返回响应，使用 RAG 流程兜底")
		answer, results, _, err := RAGAskWithHistory(inferenceQuery, session.Messages)
		if err != nil {
			return nil, err
		}
		finalResponse = a.buildResponse([]ToolResult{{Output: answer, Documents: results}}, toolCallInfos, intent, state.SessionID)
	}

	// 9. 更新上下文：只跟踪回答中实际引用且通过去重的文档，避免未使用候选污染追问。
	a.updateContext(session.Context, finalResponse.References, intent)

	// 10. 保存对话历史
	newSessionID, err := a.sessionManager.SaveTurn(session.ID, ConversationMessage{
		Role:      "user",
		Content:   originalQuery,
		Intent:    string(intent.Type),
		Timestamp: time.Now(),
	})
	if err != nil {
		log.Printf("[Agent] 保存用户消息失败: %v", err)
	}

	_, err = a.sessionManager.SaveTurn(newSessionID, ConversationMessage{
		Role:       "assistant",
		Content:    finalResponse.Content,
		References: extractDocIDsFromResponse(finalResponse),
		Intent:     string(intent.Type),
		Timestamp:  time.Now(),
	})
	if err != nil {
		log.Printf("[Agent] 保存助手消息失败: %v", err)
	}

	// 11. 更新会话上下文到数据库
	a.sessionManager.UpdateContext(newSessionID, session.Context)

	// 12. 检查是否需要压缩历史
	a.sessionManager.CompressHistoryAsync(newSessionID)

	finalResponse.SessionID = newSessionID

	log.Printf("[Agent] ========== 处理完成 ==========")
	log.Printf("[Agent] 会话ID: %d, 意图: %s, 置信度: %.2f", newSessionID, intent.Type, intent.Confidence)
	log.Printf("[Agent] 引用文档: %d 个, 工具调用: %d 次", len(finalResponse.References), len(finalResponse.ToolCalls))
	log.Printf("[Agent] 回复长度: %d", len([]rune(finalResponse.Content)))
	firstTokenMs := int64(0)
	if !firstTokenAt.IsZero() {
		firstTokenMs = firstTokenAt.Sub(requestStartedAt).Milliseconds()
	}
	log.Printf("[Agent] 总耗时: duration_ms=%d, llm_ms=%d, first_token_ms=%d, prompt_tokens=%d, completion_tokens=%d, reasoning_tokens=%d, total_tokens=%d",
		time.Since(requestStartedAt).Milliseconds(), state.TotalLLMDurationMs, firstTokenMs,
		state.TotalUsage.InputTokens, state.TotalUsage.OutputTokens, state.TotalUsage.ReasoningTokens, state.TotalUsage.TotalTokens)

	// 13. 仅在用户明确表达长期偏好/习惯时异步更新画像，
	// 避免把普通知识查询误写进长期记忆，也避免每轮额外调用一次 LLM。
	if shouldReflectOnConversation(originalQuery) {
		reflectionMessages := append([]ConversationMessage(nil), session.Messages...)
		reflectionMessages = append(reflectionMessages,
			ConversationMessage{Role: "user", Content: originalQuery, Timestamp: time.Now()},
			ConversationMessage{Role: "assistant", Content: finalResponse.Content, Timestamp: time.Now()},
		)
		GetMemoryManager().ReflectOnConversation(reflectionMessages)
	}

	return finalResponse, nil
}

// executeToolCalls 批量执行状态中的工具调用请求
func (a *Agent) executeToolCalls(ctx context.Context, state *QueryState, confirmedTools []Tool) ([]ToolResult, []ToolCallInfo, bool) {
	log.Printf("[Agent] 执行工具调用序列: %d 个工具", len(state.ActiveToolCalls))
	traceID, _ := ctx.Value("trace_id").(string)
	results := make([]ToolResult, 0)
	infos := make([]ToolCallInfo, 0)
	hasError := false

	for i, call := range state.ActiveToolCalls {
		if call.Parameters == nil {
			call.Parameters = make(map[string]interface{})
		}

		// 文档型工具优先继承前一步检索结果；若没有前一步结果，则继承
		// 当前会话的活跃文档。这样“先找再总结/对比”和单轮总结都能闭环。
		if call.Tool == ToolSummarize || call.Tool == ToolCompare || call.Tool == ToolGenerate {
			if len(parseIDsFromInterface(call.Parameters["documents"])) == 0 &&
				len(parseIDsFromInterface(call.Parameters["prev_documents"])) == 0 {
				docIDs := extractDocIDsFromResults(results)
				if len(docIDs) == 0 && len(results) == 0 && state.Context != nil {
					docIDs = append([]uint(nil), state.Context.ActiveDocuments...)
				}
				if len(docIDs) > 0 {
					call.Parameters["documents"] = docIDs
				}
			}
		}

		// 1. 工具调用去重检查
		if isDuplicateCall(call, state.ExecutedCalls) {
			log.Printf("[Agent] [警告] 检测到重复工具调用: %s, 参数字段: %s。跳过执行以防止死循环。", call.Tool, summarizeParams(call.Parameters))
			results = append(results, ToolResult{Output: fmt.Sprintf("错误：检测到重复工具调用 (%s)。请不要反复尝试相同的操作，尝试换个思路或提供更多信息。", call.Tool), IsError: true})
			infos = append(infos, ToolCallInfo{Tool: string(call.Tool)})
			hasError = true // 标记为错误以触发熔断
			continue
		}

		slog.InfoContext(ctx, "执行工具", "tool", call.Tool, "params", summarizeParams(call.Parameters), "trace_id", traceID)
		result, info := a.toolExecutor.ExecuteWithTiming(ctx, i+1, &call, confirmedTools, results, state, state.OnToken)
		results = append(results, result)
		infos = append(infos, info)

		// 记录已执行的工具调用
		state.ExecutedCalls = append(state.ExecutedCalls, call)

		// 只认工具执行层返回的结构化状态，绝不检查 AI 正文里是否出现“失败”等业务词。
		if result.IsError {
			log.Printf("[Agent] [警告] 工具[%d] 执行被中断或失败: %s", i+1, result.Output)
			hasError = true
			break
		}
		if result.NeedsConfirmation {
			log.Printf("[Agent] 工具[%d] (%s) 等待用户确认，非错误", i+1, call.Tool)
			break
		}
		log.Printf("[Agent] 工具[%d] 完成: 耗时%dms, 输出摘要: %q", i+1, info.Duration, truncateOutput(result.Output, 50))
	}

	return results, infos, hasError
}

// isDuplicateCall 检查工具调用是否重复
func isDuplicateCall(call ToolCall, history []ToolCall) bool {
	for _, h := range history {
		if h.Tool == call.Tool {
			// 比较参数 JSON 是否一致
			newParams, _ := json.Marshal(call.Parameters)
			oldParams, _ := json.Marshal(h.Parameters)
			if string(newParams) == string(oldParams) {
				return true
			}
		}
	}
	return false
}

// summarizeParams 生成参数摘要（避免过长）
func summarizeParams(params map[string]interface{}) string {
	if params == nil {
		return "nil"
	}
	if len(params) == 0 {
		return "{}"
	}
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	return fmt.Sprintf("{%s}", strings.Join(keys, ","))
}

// truncateOutput 截断输出（避免日志过长）
func truncateOutput(output string, maxLen int) string {
	if len(output) <= maxLen {
		return output
	}
	return output[:maxLen] + "..."
}

// extractDocIDsFromResponse 从响应提取文档 ID
func extractDocIDsFromResponse(response *AgentResponse) []uint {
	ids := make([]uint, 0)
	for _, ref := range response.References {
		ids = append(ids, ref.DocumentID)
	}
	return ids
}

// executeMultiStep 执行多步任务
func (a *Agent) executeMultiStep(subTasks []SubTask, session *ConversationSession) ([]ToolResult, []ToolCallInfo) {
	results := make([]ToolResult, 0)
	infos := make([]ToolCallInfo, 0)
	prevDocIDs := make([]uint, 0)

	for i, task := range subTasks {
		log.Printf("[Agent] 多步任务 [%d]: query_len=%d, intent=%s", i, len([]rune(task.Query)), task.Intent)

		// 构建工具调用
		call := ToolCall{
			Tool:       mapSubIntentToTool(task.Intent),
			Parameters: map[string]interface{}{"query": task.Query},
		}

		// 如果有前一步的文档，传递给当前步骤
		if len(prevDocIDs) > 0 && (call.Tool == ToolSummarize || call.Tool == ToolCompare || call.Tool == ToolGenerate) {
			call.Parameters["prev_documents"] = prevDocIDs
		}

		// 执行工具
		if call.Tool == ToolSaveNote && i > 0 && results[i-1].Output != "" {
			call.Parameters["content"] = results[i-1].Output
			if call.Parameters["title"] == nil || call.Parameters["title"] == "" {
				call.Parameters["title"] = "整理笔记_" + time.Now().Format("2006-01-02")
			}
		}

		result, info := a.toolExecutor.ExecuteWithTiming(context.Background(), i+1, &call, nil, nil, nil, nil)
		results = append(results, result)
		infos = append(infos, info)

		if result.IsError {
			log.Printf("[Agent] 多步任务 [%d] 执行失败，中断后续步骤", i)
			break
		}

		// 保存文档ID供后续步骤使用
		for _, doc := range result.Documents {
			prevDocIDs = append(prevDocIDs, doc.ID)
		}
	}

	return results, infos
}

// executeFollowUp 执行追问/澄清
func (a *Agent) executeFollowUp(query string, session *ConversationSession, intent IntentResult) ([]ToolResult, []ToolCallInfo) {
	// 重写查询
	rewrite := a.queryRewriter.Rewrite(query, session.Messages, session.Context)

	// 判断是否仅使用关注文档（不需要新检索）
	if a.queryRewriter.FocusOnly(rewrite) && len(rewrite.FocusDocuments) > 0 {
		// 直接使用已有文档回答
		log.Printf("[Agent] 追问模式：使用 %d 个关注文档", len(rewrite.FocusDocuments))

		call := ToolCall{
			Tool: ToolSummarize,
			Parameters: map[string]interface{}{
				"documents": rewrite.FocusDocuments,
				"prompt":    query,
			},
		}

		result, info := a.toolExecutor.ExecuteWithTiming(context.Background(), 1, &call, nil, nil, nil, nil)
		return []ToolResult{result}, []ToolCallInfo{info}
	}

	// 需要新检索，使用重写后的查询
	log.Printf("[Agent] 追问模式：重写查询 %s -> %s", query, rewrite.RewrittenQuery)

	// 如果有多个检索词，使用批量检索
	if len(rewrite.ExpandedTerms) > 1 {
		call := ToolCall{
			Tool: ToolSearch,
			Parameters: map[string]interface{}{
				"queries": rewrite.ExpandedTerms,
			},
		}
		result, info := a.toolExecutor.ExecuteWithTiming(context.Background(), 1, &call, nil, nil, nil, nil)
		return []ToolResult{result}, []ToolCallInfo{info}
	}

	// 单查询检索
	call := ToolCall{
		Tool:       ToolSearch,
		Parameters: map[string]interface{}{"query": rewrite.RewrittenQuery},
	}
	result, info := a.toolExecutor.ExecuteWithTiming(context.Background(), 1, &call, nil, nil, nil, nil)
	return []ToolResult{result}, []ToolCallInfo{info}
}

// executeNewTopic 执行新话题检索（带历史对话）
func (a *Agent) executeNewTopic(query string, history []ConversationMessage) ([]ToolResult, []ToolCallInfo) {
	log.Printf("[Agent] 新话题模式: query_len=%d, history_len=%d", len([]rune(query)), len(history))

	// 使用带历史的 RAG 流程
	answer, results, _, err := RAGAskWithHistory(query, history)
	if err != nil {
		log.Printf("[Agent] RAG 执行失败: %v", err)
		return []ToolResult{
			{Output: "处理失败: " + err.Error()},
		}, []ToolCallInfo{}
	}

	// 构建 ToolCallInfo（模拟一步）
	info := ToolCallInfo{
		Step:      1,
		Tool:      "rag_search",
		Input:     map[string]interface{}{"query": query, "history_len": len(history)},
		Output:    fmt.Sprintf("检索到 %d 篇文档", len(results)),
		Documents: extractDocIDsFromResults([]ToolResult{{Documents: results}}),
		Duration:  0,
		Timestamp: time.Now().Format("2006-01-02 15:04:05"),
	}

	return []ToolResult{
		{Output: answer, Documents: results},
	}, []ToolCallInfo{info}
}

// buildResponse 构建响应
func (a *Agent) buildResponse(toolResults []ToolResult, toolCallInfos []ToolCallInfo, intent IntentResult, sessionID uint) *AgentResponse {
	// 合并所有输出
	var content string
	var allDocs []SearchResult

	if len(toolResults) == 1 {
		content = toolResults[0].Output
		allDocs = toolResults[0].Documents
	} else if len(toolResults) > 1 {
		// 多步任务：合并输出
		var sb strings.Builder
		for i, result := range toolResults {
			if i > 0 {
				sb.WriteString("\n\n---\n\n")
			}
			sb.WriteString(result.Output)
			allDocs = append(allDocs, result.Documents...)
		}
		content = sb.String()
	}

	// 去重文档
	uniqueDocs := uniqueSearchResults(allDocs)

	// 构建引用列表：只保留回答中实际通过 [[标题]] 引用的文档。
	references := buildCitedReferences(content, uniqueDocs)

	return &AgentResponse{
		Content:    content,
		SessionID:  sessionID,
		References: references,
		Intent:     string(intent.Type),
		Confidence: intent.Confidence,
		ToolCalls:  toolCallInfos,
	}
}

func hasFinalToolResult(toolResults []ToolResult) bool {
	for _, result := range toolResults {
		if result.Final {
			return true
		}
	}
	return false
}

// buildDirectFinalResponse 汇总已由生成类工具直接产出的最终回答。
// 中间检索摘要不拼入正文，但所有工具涉及的文档仍参与引用筛选。
func buildDirectFinalResponse(toolResults []ToolResult, toolCallInfos []ToolCallInfo, intent IntentResult, sessionID uint) *AgentResponse {
	var sb strings.Builder
	allDocs := make([]SearchResult, 0)
	for _, result := range toolResults {
		allDocs = append(allDocs, result.Documents...)
		if !result.Final {
			continue
		}
		if sb.Len() > 0 {
			sb.WriteString("\n\n---\n\n")
		}
		sb.WriteString(result.Output)
	}
	content := sb.String()
	return &AgentResponse{
		Content:    content,
		SessionID:  sessionID,
		References: buildCitedReferences(content, uniqueSearchResults(allDocs)),
		Intent:     string(intent.Type),
		Confidence: intent.Confidence,
		ToolCalls:  toolCallInfos,
	}
}

// updateContext 更新会话上下文
func (a *Agent) updateContext(context *SessionContext, refs []ReferenceItem, intent IntentResult) {
	newDocs := make([]uint, 0, len(refs))
	for _, ref := range refs {
		newDocs = append(newDocs, ref.DocumentID)
	}
	switch intent.Type {
	case IntentNewTopic, IntentSearch, IntentMultiStep:
		// 新话题：替换 ActiveDocuments
		if len(newDocs) > 0 {
			context.ActiveDocuments = newDocs
			// 提取话题（从第一个文档标题）
			if len(newDocs) > 0 {
				context.ActiveTopic = a.queryRewriter.getDocumentTitle(newDocs[0])
			}
		} else {
			// 新检索无结果时必须清空旧文档，防止下一轮追问误用上个话题。
			context.ActiveDocuments = nil
			context.ActiveTopic = ""
		}

	case IntentFollowUp, IntentClarify:
		// 追问：追加文档（不替换）
		for _, docID := range newDocs {
			if !containsUint(context.ActiveDocuments, docID) {
				context.ActiveDocuments = append(context.ActiveDocuments, docID)
			}
		}
		// 限制最多 10 个
		if len(context.ActiveDocuments) > 10 {
			context.ActiveDocuments = context.ActiveDocuments[len(context.ActiveDocuments)-10:]
		}

	case IntentSwitch:
		// 切换：清空
		context.ActiveDocuments = nil
		context.ActiveTopic = ""
	case IntentSQLQuery:
		// 列表型 SQL 会返回命中文章；聚合查询则清空旧文档，避免污染后续追问。
		if len(newDocs) > 0 {
			context.ActiveDocuments = newDocs
			context.ActiveTopic = a.queryRewriter.getDocumentTitle(newDocs[0])
		} else {
			context.ActiveDocuments = nil
			context.ActiveTopic = ""
		}
	}

	if intent.Type != IntentSQLQuery {
		context.LastSQL = ""
	}
	context.LastIntent = string(intent.Type)
}

// 辅助函数

func mapSubIntentToTool(intent IntentType) Tool {
	switch intent {
	case IntentSearch:
		return ToolSearch
	case IntentSummarize:
		return ToolSummarize
	case IntentCompare:
		return ToolCompare
	case IntentGenerate:
		return ToolGenerate
	case IntentRecord:
		return ToolSaveNote
	case IntentSQLQuery:
		return ToolSQLQuery
	default:
		return ToolSearch
	}
}

func extractDocIDsFromResults(results []ToolResult) []uint {
	ids := make([]uint, 0)
	for _, result := range results {
		for _, doc := range result.Documents {
			ids = append(ids, doc.ID)
		}
	}
	return uniqueUintIDs(ids)
}

func extractDocsFromResults(results []ToolResult) []SearchResult {
	docs := make([]SearchResult, 0)
	for _, result := range results {
		docs = append(docs, result.Documents...)
	}
	return uniqueSearchResults(docs)
}

// loadDocumentsByID 从数据库加载文档内容
func loadDocumentsByID(docIDs []uint) []SearchResult {
	if len(docIDs) == 0 {
		return nil
	}

	var notes []models.NoteItem
	global.DB.Where("id IN ? AND deleted_at IS NULL", docIDs).Find(&notes)

	results := make([]SearchResult, 0, len(notes))
	for _, note := range notes {
		results = append(results, SearchResult{
			NoteItem: note,
			Score:    1.0, // 已确认的文档，置信度高
		})
	}
	return results
}

// loadDocumentsByIDWithChunks 从数据库加载文档内容及其分片信息
func loadDocumentsByIDWithChunks(docIDs []uint, query string) ([]SearchResult, map[uint][]ChunkSearchResult) {
	if len(docIDs) == 0 {
		return nil, nil
	}

	var notes []models.NoteItem
	global.DB.Where("id IN ? AND deleted_at IS NULL", docIDs).Find(&notes)

	results := make([]SearchResult, 0, len(notes))
	hitChunks := make(map[uint][]ChunkSearchResult)

	for _, note := range notes {
		results = append(results, SearchResult{
			NoteItem: note,
			Score:    1.0,
		})

		// 加载文档分片后按当前追问做词法排序，避免把所有分片都标成
		// 满分命中，最终永远只截取文档开头的前 5 片。
		var chunks []models.NoteChunk
		global.DB.Where("note_id = ?", note.ID).Order("chunk_index").Find(&chunks)
		ranked := rankDocumentChunks(chunks, query)
		if len(ranked) > 0 {
			hitChunks[note.ID] = ranked
		}
	}
	return results, hitChunks
}

func rankDocumentChunks(chunks []models.NoteChunk, query string) []ChunkSearchResult {
	if len(chunks) == 0 {
		return nil
	}

	cleaned := cleanQueryForSearch(query)
	terms := []string{cleaned}
	if jieba := synonym.GetJieba(); jieba != nil {
		for _, term := range jieba.Cut(cleaned, true) {
			term = strings.TrimSpace(term)
			if len([]rune(term)) >= 2 && !isStopWord(term) {
				terms = append(terms, term)
			}
		}
	}
	terms = uniqueStrings(terms)

	ranked := make([]ChunkSearchResult, 0)
	for _, chunk := range chunks {
		contentLower := strings.ToLower(chunk.Heading + "\n" + chunk.Content)
		score := float32(0)
		for i, term := range terms {
			term = strings.ToLower(strings.TrimSpace(term))
			if term == "" || !strings.Contains(contentLower, term) {
				continue
			}
			if i == 0 {
				score += 3
			} else {
				score += 1
			}
		}
		if score > 0 {
			ranked = append(ranked, ChunkSearchResult{
				ChunkID:    chunk.ID,
				NoteID:     chunk.NoteID,
				Content:    chunk.Content,
				Heading:    chunk.Heading,
				ChunkIndex: chunk.ChunkIndex,
				Score:      score,
			})
		}
	}

	if len(ranked) == 0 {
		// 没有字面命中时保留少量开头上下文，避免整篇长文灌入提示词。
		fallbackCount := 2
		if len(chunks) < fallbackCount {
			fallbackCount = len(chunks)
		}
		for _, chunk := range chunks[:fallbackCount] {
			ranked = append(ranked, ChunkSearchResult{
				ChunkID:    chunk.ID,
				NoteID:     chunk.NoteID,
				Content:    chunk.Content,
				Heading:    chunk.Heading,
				ChunkIndex: chunk.ChunkIndex,
				Score:      0.1,
			})
		}
		return ranked
	}

	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].Score == ranked[j].Score {
			return ranked[i].ChunkIndex < ranked[j].ChunkIndex
		}
		return ranked[i].Score > ranked[j].Score
	})
	if len(ranked) > 5 {
		ranked = ranked[:5]
	}
	return ranked
}

func uniqueUintIDs(ids []uint) []uint {
	seen := make(map[uint]bool)
	result := make([]uint, 0)
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			result = append(result, id)
		}
	}
	return result
}

func containsUint(list []uint, item uint) bool {
	for _, v := range list {
		if v == item {
			return true
		}
	}
	return false
}

func uniqueSearchResults(docs []SearchResult) []SearchResult {
	seen := make(map[uint]bool)
	result := make([]SearchResult, 0)
	for _, doc := range docs {
		if !seen[doc.ID] {
			seen[doc.ID] = true
			result = append(result, doc)
		}
	}
	return result
}

func buildReferences(docs []SearchResult) []ReferenceItem {
	refs := make([]ReferenceItem, 0, len(docs))
	for _, doc := range docs {
		summary := doc.AiSummary
		// 正确计算 rune 数量（中文字符）
		runes := []rune(summary)
		if len(runes) > 100 {
			summary = string(runes[:100]) + "..."
		}
		refs = append(refs, ReferenceItem{
			DocumentID: doc.ID,
			Title:      doc.OriginalName,
			Summary:    summary,
			Relevance:  doc.Score,
		})
	}
	return refs
}

// buildCitedReferences 将检索候选收窄为回答正文中实际提及的笔记。
// 这样“智能引证”不会把模型未采用的低相关候选一并展示给用户。
func buildCitedReferences(content string, docs []SearchResult) []ReferenceItem {
	if content == "" || len(docs) == 0 {
		return nil
	}
	targets := extractCitationTargets(content)

	ranked := selectRankedUniqueResults(append([]SearchResult(nil), docs...), len(docs))
	cited := make([]SearchResult, 0, len(ranked))
	for _, doc := range ranked {
		if documentMatchesAnyCitation(doc, targets, content) {
			cited = append(cited, doc)
		}
	}
	return buildReferences(cited)
}

var wikiLinkTargetPattern = regexp.MustCompile(`\[\[([^\[\]]+)\]\]`)
var quotedTitlePattern = regexp.MustCompile(`《([^《》]+)》`)

func extractCitationTargets(content string) []string {
	targets := make(map[string]struct{})
	add := func(raw string) {
		raw = strings.TrimSpace(raw)
		raw = strings.TrimPrefix(raw, "note:")
		if raw != "" {
			targets[raw] = struct{}{}
		}
	}
	for _, match := range wikiLinkTargetPattern.FindAllStringSubmatch(content, -1) {
		if len(match) < 2 {
			continue
		}
		for _, part := range strings.Split(match[1], "|") {
			add(part)
		}
	}
	for _, match := range quotedTitlePattern.FindAllStringSubmatch(content, -1) {
		if len(match) >= 2 {
			add(match[1])
		}
	}
	out := make([]string, 0, len(targets))
	for target := range targets {
		out = append(out, target)
	}
	return out
}

func normalizeCitationText(text string) string {
	return strings.Join(strings.Fields(strings.ToLower(strings.TrimSpace(text))), "")
}

func documentMatchesAnyCitation(doc SearchResult, targets []string, content string) bool {
	names := []string{normalizeCitationText(doc.OriginalName), normalizeCitationText(doc.AiTitle)}
	normalizedContent := normalizeCitationText(content)
	for _, name := range names {
		if name == "" {
			continue
		}
		// 完整标题直接出现在正文中（不使用引用标记）时也算实际引用。
		// 仅对较长标题启用，避免“新增文档”这类通用短名误判。
		if len([]rune(name)) >= 8 && strings.Contains(normalizedContent, name) {
			return true
		}
		for _, rawTarget := range targets {
			target := normalizeCitationText(rawTarget)
			if target == "" {
				continue
			}
			if target == name {
				return true
			}
			// 模型有时用标题前缀或简称，如《AI图像生成提示词宝库》。
			if len([]rune(target)) >= 4 && strings.HasPrefix(name, target) {
				return true
			}
			if len([]rune(target)) >= 4 && citationBigramContainment(target, name) >= 0.6 {
				return true
			}
		}
	}
	return false
}

func citationBigramContainment(target, name string) float64 {
	targetRunes, nameRunes := []rune(target), []rune(name)
	if len(targetRunes) < 2 || len(nameRunes) < 2 {
		return 0
	}
	nameBigrams := runeBigramSet(nameRunes)
	targetBigrams := runeBigramSet(targetRunes)
	if len(targetBigrams) == 0 {
		return 0
	}
	matched := 0
	for bigram := range targetBigrams {
		if _, ok := nameBigrams[bigram]; ok {
			matched++
		}
	}
	return float64(matched) / float64(len(targetBigrams))
}

func cleanQueryForSearch(query string) string {
	jieba := synonym.GetJieba()
	if jieba == nil {
		// 回退到基础过滤
		fillers := []string{
			"查找一下", "搜索一下", "查询一下", "帮我找找", "有没有关于",
			"我想看下", "最近的", "的相关记录", "的所有文档",
			"请问", "是什么", "什么是", "为什么", "如何", "怎么", "有哪些",
		}
		result := query
		for _, f := range fillers {
			result = strings.ReplaceAll(result, f, "")
		}
		return strings.TrimSpace(result)
	}

	// 使用词性标注提取核心词，并尝试保留原始连接结构
	tags := jieba.Tag(query)

	// 定义干扰词性
	ignorePOS := map[string]bool{
		"uj": true, "ul": true, "p": true, "r": true, "m": true, "q": true,
		"c": true, "d": true, "f": true, "u": true, "w": true,
	}

	// 强制移除的常见动词和形容词
	stopWords := map[string]bool{
		"查找": true, "搜索": true, "查询": true, "显示": true, "找": true, "看": true, "输出": true,
		"最近": true, "一下": true, "帮我": true, "请": true, "有没有": true,
		"请问": true, "是": true, "什么": true, "为什么": true, "如何": true, "怎么": true,
		"哪些": true, "有哪些": true, "介绍": true, "解释": true, "意思": true,
	}

	var sb strings.Builder
	lastWasFiltered := false

	for _, tag := range tags {
		parts := strings.SplitN(tag, "/", 2)
		if len(parts) != 2 {
			continue
		}
		word := parts[0]
		pos := parts[1]

		// 过滤
		if ignorePOS[pos] || stopWords[word] {
			lastWasFiltered = true
			continue
		}

		// 额外的标点符号检查
		if pos == "x" && regexp.MustCompile(`[^\w\x{4e00}-\x{9fa5}]`).MatchString(word) {
			lastWasFiltered = true
			continue
		}

		// 如果前一个被过滤了，且当前不是第一个词，加个空格分隔（避免歧义）
		if lastWasFiltered && sb.Len() > 0 {
			sb.WriteString(" ")
		}
		sb.WriteString(word)
		lastWasFiltered = false
	}

	result := strings.TrimSpace(sb.String())
	if result == "" {
		return query // 兜底
	}

	log.Printf("[Agent] Query 清洗: 原长度=%d, 新长度=%d", len([]rune(query)), len([]rune(result)))
	return result
}

// processMentions 处理 [[标题]] 或 [[note:ID|标题]] 提及，将其内容注入上下文
func (a *Agent) processMentions(query *string, ctx *SessionContext) {
	// 匹配 [[note:123|标题]] 或 [[标题]]
	re := regexp.MustCompile(`\[\[(note:)?(\d+)?\|?(.*?)\]\]`)
	matches := re.FindAllStringSubmatch(*query, -1)
	if len(matches) == 0 {
		return
	}

	log.Printf("[Agent] 检测到 %d 个提及标记", len(matches))
	for _, match := range matches {
		isNoteFormat := match[1] == "note:"
		idStr := match[2]
		title := strings.TrimSpace(match[3])

		var note models.NoteItem
		var found bool

		if isNoteFormat && idStr != "" {
			// 直接通过 ID 精确匹配
			var id uint
			_, err := fmt.Sscanf(idStr, "%d", &id)
			if err == nil {
				result := global.DB.First(&note, id)
				if result.Error == nil {
					found = true
				}
			}
		}

		if !found && title != "" {
			// 兜底通过标题或原始名匹配 (Wiki link 兼容)
			// 特殊情况：如果是 [[tool:xxx]]，应该跳过
			if strings.HasPrefix(title, "tool:") {
				continue
			}
			result := global.DB.Where("ai_title = ? OR original_name = ?", title, title).First(&note)
			if result.Error == nil {
				found = true
			}
		}

		if found {
			log.Printf("[Agent] 成功注入提及笔记内容: %s (ID: %d)", note.OriginalName, note.ID)
			// 避免重复注入
			exists := false
			for _, docID := range ctx.ActiveDocuments {
				if docID == note.ID {
					exists = true
					break
				}
			}
			if !exists {
				ctx.ActiveDocuments = append(ctx.ActiveDocuments, note.ID)
			}
		} else {
			log.Printf("[Agent] 未找到提及笔记: %s (ID string: %s)", title, idStr)
		}
	}
}

// isQuestion 简单判断是否为疑问句
func isQuestion(query string) bool {
	query = strings.ToLower(strings.TrimSpace(query))
	questionMarkers := []string{"怎么", "如何", "什么", "吗", "呢", "能否", "为什么", "how", "what", "can", "why", "help"}
	for _, marker := range questionMarkers {
		if strings.Contains(query, marker) {
			return true
		}
	}
	return strings.HasSuffix(query, "?") || strings.HasSuffix(query, "？")
}

// shouldIncludeMemory 智能判定本轮问答是否引入长期用户画像记忆
func shouldIncludeMemory(query string, intent IntentResult) bool {
	// 1. 主动拉起：用户 query 中包含明确关于“偏好”、“记忆”、“习惯”、“画像”或“我之前”等主观敏感词
	queryLower := strings.ToLower(query)
	triggerKeywords := []string{
		"偏好", "记忆", "习惯", "画像", "我之前", "我以前", "我习惯",
		"我的偏好", "我的习惯", "我的记忆", "我的设定", "我是谁", "我喜欢",
	}
	for _, kw := range triggerKeywords {
		if strings.Contains(queryLower, kw) {
			log.Printf("[Agent] 检测到用户主动拉起长期记忆，关键词: %s", kw)
			return true
		}
	}

	// 2. 语义模糊判定（再模糊，才尝试记忆 + LLM）：
	// 如果经过 LLM 精准识别后，发现依然是模糊意图 (IntentNewTopic / unknown) 或者置信度偏低，说明是闲聊、泛指疑问或开放式通用问题。
	// 此时，我们才开启长期用户记忆画像介入，配合 LLM 提供贴心、有温度的个性化破局应答！
	if intent.Type == IntentNewTopic || intent.Type == "unknown" || intent.Confidence < 0.7 {
		log.Printf("[Agent] 语义模糊或通用闲聊 (Type=%s, Confidence=%.2f)，开启 记忆+LLM 模式破局", intent.Type, intent.Confidence)
		return true
	}

	return false
}

// shouldReflectOnConversation 仅为明确、可长期复用的用户偏好触发画像学习。
func shouldReflectOnConversation(query string) bool {
	queryLower := strings.ToLower(strings.TrimSpace(query))
	triggers := []string{
		"我喜欢", "我不喜欢", "我的偏好", "我的习惯", "我习惯",
		"以后请", "以后不要", "以后都", "请记住", "记住我",
		"总是用", "不要再", "称呼我", "我的职业", "我从事",
	}
	for _, trigger := range triggers {
		if strings.Contains(queryLower, trigger) {
			return true
		}
	}
	return false
}
