package service

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"note_all_backend/global"
	"note_all_backend/models"
	"note_all_backend/pkg"
	"note_all_backend/pkg/prompt"
)

// Tool 工具类型
type Tool string

const (
	ToolSearch    Tool = "search"    // 检索文档
	ToolSummarize Tool = "summarize" // 总结文档
	ToolCompare   Tool = "compare"   // 对比分析
	ToolGenerate  Tool = "generate"  // 生成内容
	ToolAnalyze   Tool = "analyze"   // 分析关系
	ToolSaveNote  Tool = "save_note" // 保存笔记
	ToolSQLQuery  Tool = "sql_query" // 只读结构化数据库查询
)

// ToolCall 工具调用请求
type ToolCall struct {
	Tool       Tool
	Parameters map[string]interface{}
}

// ToolResult 工具执行结果
type ToolResult struct {
	Output            string                       // 输出内容
	Documents         []SearchResult               // 涉及的文档
	HitChunks         map[uint][]ChunkSearchResult // 命中的分片（key 为文档 ID）
	Metadata          map[string]interface{}
	IsError           bool // 工具执行层错误；不得通过检查正文是否含有“失败”等字样推断
	NeedsConfirmation bool // 正常等待用户授权的确认提示，不是错误
	Final             bool // Output 是面向用户的最终回答片段，无需再调用一次 LLM 改写
}

// ToolCallInfo 返回给前端的工具调用信息
type ToolCallInfo struct {
	Step      int                    `json:"step"`
	Tool      string                 `json:"tool"`
	Input     map[string]interface{} `json:"input"`
	Output    string                 `json:"output"`
	Documents []uint                 `json:"documents"`
	Duration  int64                  `json:"duration"`
	Timestamp string                 `json:"timestamp"`
}

// PreExecuteHook 工具执行前置钩子
type PreExecuteHook func(call *ToolCall, previousResults []ToolResult, state *QueryState) error

// ToolExecutor 工具执行器
type ToolExecutor struct {
	PreExecuteHooks map[Tool]PreExecuteHook
}

// NewToolExecutor 创建工具执行器
func NewToolExecutor() *ToolExecutor {
	return &ToolExecutor{
		PreExecuteHooks: make(map[Tool]PreExecuteHook),
	}
}

// Execute 执行工具调用（带权限检查和前置钩子）
func (te *ToolExecutor) Execute(ctx context.Context, call *ToolCall, confirmedTools []Tool, previousResults []ToolResult, state *QueryState, onToken func(string)) ToolResult {
	log.Printf("[ToolExecutor] 执行工具: %s, 参数字段: %s", call.Tool, summarizeParams(call.Parameters))

	// 执行前置钩子
	if hook, ok := te.PreExecuteHooks[call.Tool]; ok {
		if err := hook(call, previousResults, state); err != nil {
			return ToolResult{Output: fmt.Sprintf("执行前置处理失败: %v", err), IsError: true}
		}
	}

	// 权限检查
	var permResult PermissionResult
	pm := NewPermissionManager()

	isConfirmed := false
	for _, t := range confirmedTools {
		if t == call.Tool {
			isConfirmed = true
			break
		}
	}

	if isConfirmed {
		log.Printf("[ToolExecutor] 工具 %s 已在确认列表中，直接允许执行", call.Tool)
		permResult = PermissionAllow
	} else {
		permResult = pm.CheckPermission(call.Tool, call.Parameters)
	}

	switch permResult {
	case PermissionDeny:
		return ToolResult{Output: "权限拒绝：该工具不允许执行", IsError: true}
	case PermissionAsk:
		// 高风险工具需要用户确认，返回需要确认的提示
		permInfo := pm.GetPermissionInfo(call.Tool)
		return ToolResult{
			Output: fmt.Sprintf("需要确认：工具 %s 属于高风险操作（%s），请确认是否继续执行。\n工具描述：%s",
				call.Tool, permInfo.RiskLevel, permInfo.Description),
			NeedsConfirmation: true,
		}
	}

	// 执行工具
	switch call.Tool {
	case ToolSearch:
		return te.executeSearch(*call)
	case ToolSummarize:
		return te.executeSummarize(ctx, *call, state, onToken)
	case ToolCompare:
		return te.executeCompare(ctx, *call, state, onToken)
	case ToolGenerate:
		return te.executeGenerate(ctx, *call, state, onToken)
	case ToolAnalyze:
		return te.executeAnalyze(*call)
	case ToolSaveNote:
		return te.executeSaveNote(*call)
	case ToolSQLQuery:
		return te.executeSQLQuery(ctx, *call, state, onToken)
	default:
		return ToolResult{
			Output:  fmt.Sprintf("未知工具: %s", call.Tool),
			IsError: true,
		}
	}
}

// executeSearch 执行检索（返回分片结果，避免完整大文档）
func (te *ToolExecutor) executeSearch(call ToolCall) ToolResult {
	var finalQueries []string

	// 1. 尝试获取 queries 列表 (来自 Agent 预处理)
	if qs, ok := call.Parameters["queries"].([]interface{}); ok {
		for _, q := range qs {
			if s, ok := q.(string); ok {
				finalQueries = append(finalQueries, s)
			}
		}
	} else if qs, ok := call.Parameters["queries"].([]string); ok {
		finalQueries = qs
	}

	// 2. 如果没有 queries，则处理单个 query 字符串
	if len(finalQueries) == 0 {
		query, _ := call.Parameters["query"].(string)
		if query == "" {
			return ToolResult{Output: "检索查询为空", IsError: true}
		}
		// 清洗查询词
		cleanQuery := cleanQueryForSearch(query)
		finalQueries = []string{cleanQuery}
	}

	// 3. 对所有入口统一做清洗与受控同义词扩展。旧逻辑只有 RAG
	// 兜底路径会扩展，Agent 主路径反而不会，导致两条检索链效果不一致。
	normalizedQueries := make([]string, 0, len(finalQueries))
	for _, q := range finalQueries {
		cleaned := cleanQueryForSearch(q)
		if cleaned == "" {
			continue
		}
		normalizedQueries = append(normalizedQueries, cleaned)
		if global.DB != nil {
			normalizedQueries = append(normalizedQueries, QueryRewrite(cleaned)...)
		}
	}
	finalQueries = uniqueStrings(normalizedQueries)
	if len(finalQueries) > 6 {
		finalQueries = finalQueries[:6]
	}
	if len(finalQueries) == 0 {
		return ToolResult{Output: "检索查询为空", IsError: true}
	}

	log.Printf("[ToolExecutor] 检索查询数量: %d", len(finalQueries))

	// 使用分片级混合检索（限制为 4 个结果）
	results, hitChunks, err := BatchHybridSearchWithChunks(finalQueries, 4)
	if err != nil {
		log.Printf("[ToolExecutor] 检索失败: %v", err)
		return ToolResult{Output: "检索失败: " + err.Error(), IsError: true}
	}

	// 构建简短输出摘要
	var output string
	if len(results) == 0 {
		output = "未找到相关文档"
	} else {
		ranked := make([]string, 0, len(results))
		for _, result := range results {
			ranked = append(ranked, fmt.Sprintf("id=%d score=%.4f vec=%.4f fts=%.4f tag=%.4f title=%q",
				result.ID, result.Score, result.VectorScore, result.FtsScore, result.TagScore, result.OriginalName))
		}
		log.Printf("[ToolExecutor] 检索排名: %s", strings.Join(ranked, " | "))
		topTitles := make([]string, 0, 3)
		for i := 0; i < 3 && i < len(results); i++ {
			topTitles = append(topTitles, results[i].OriginalName)
		}
		output = fmt.Sprintf("检索到 %d 篇相关文档，最相关：%s", len(results), strings.Join(topTitles, ", "))
	}

	return ToolResult{
		Output:    output,
		Documents: results,
		HitChunks: hitChunks,
		Metadata:  map[string]interface{}{"queries": finalQueries, "count": len(results)},
	}
}

// callStreamingToolLLM 统一承载生成类工具的流式 LLM 调用、协议门控与 usage 统计。
func callStreamingToolLLM(
	ctx context.Context,
	state *QueryState,
	onToken func(string),
	toolName string,
	messages []map[string]string,
	systemPrompt string,
	maxTokens int,
) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	var onDelta func(string)
	var gate *streamingTokenGate
	if onToken != nil {
		gate = newStreamingTokenGate(onToken)
		onDelta = gate.Write
	}
	streamResult, err := pkg.AskAIStreamWithConfig(ctx, messages, systemPrompt, maxTokens, onDelta)
	if gate != nil {
		gate.Flush()
	}
	if state != nil {
		state.TotalLLMDurationMs += streamResult.Duration.Milliseconds()
		state.TotalUsage.InputTokens += streamResult.Usage.PromptTokens
		state.TotalUsage.OutputTokens += streamResult.Usage.CompletionTokens
		state.TotalUsage.TotalTokens += streamResult.Usage.TotalTokens
		state.TotalUsage.ReasoningTokens += streamResult.Usage.ReasoningTokens
	}
	log.Printf("[ToolLLM] tool=%s duration_ms=%d ttft_ms=%d prompt_tokens=%d completion_tokens=%d reasoning_tokens=%d total_tokens=%d",
		toolName, streamResult.Duration.Milliseconds(), streamResult.TTFT.Milliseconds(),
		streamResult.Usage.PromptTokens, streamResult.Usage.CompletionTokens,
		streamResult.Usage.ReasoningTokens, streamResult.Usage.TotalTokens)
	return streamResult.Content, err
}

// executeSummarize 执行总结
func (te *ToolExecutor) executeSummarize(ctx context.Context, call ToolCall, state *QueryState, onToken func(string)) ToolResult {
	// 获取文档ID列表
	docIDs := te.extractDocIDs(call.Parameters)
	if len(docIDs) == 0 {
		return ToolResult{Output: "无文档可总结", IsError: true}
	}

	// 获取文档内容
	var notes []models.NoteItem
	global.DB.Where("id IN ? AND deleted_at IS NULL", docIDs).Find(&notes)
	if len(notes) == 0 {
		return ToolResult{Output: "文档不存在或已删除", IsError: true}
	}

	// 构建 RAG 上下文
	context := BuildRAGContextFromNotes(notes)

	// 调用 LLM 总结
	systemPrompt := prompt.Format("tool_summarize", "你是一个知识总结助手。请根据给定的文档内容，提炼出核心要点和关键结论。\n要求：\n1. 结构清晰，使用 Markdown 格式\n2. 提炼关键信息，避免冗长\n3. 如有多个文档，合并相关内容\n\n【文档内容】开始：\n%s\n【文档内容】结束", context)

	request, _ := call.Parameters["query"].(string)
	if request == "" {
		request, _ = call.Parameters["prompt"].(string)
	}
	if request == "" {
		request = "请总结以上文档的核心要点"
	}

	summary, err := callStreamingToolLLM(ctx, state, onToken, string(ToolSummarize), []map[string]string{
		{"role": "user", "content": request},
	}, systemPrompt, 4096)

	if err != nil {
		return ToolResult{Output: "总结失败: " + err.Error(), IsError: true}
	}

	// 构建 SearchResult 列表
	results := make([]SearchResult, 0, len(notes))
	for _, note := range notes {
		results = append(results, SearchResult{NoteItem: note, Score: 0.8})
	}

	return ToolResult{
		Output:    summary,
		Documents: results,
		Metadata:  map[string]interface{}{"doc_count": len(notes)},
		Final:     true,
	}
}

// executeCompare 执行对比分析
func (te *ToolExecutor) executeCompare(ctx context.Context, call ToolCall, state *QueryState, onToken func(string)) ToolResult {
	docIDs := te.extractDocIDs(call.Parameters)
	if len(docIDs) < 2 {
		return ToolResult{Output: "对比需要至少 2 个文档", IsError: true}
	}

	var notes []models.NoteItem
	global.DB.Where("id IN ? AND deleted_at IS NULL", docIDs).Find(&notes)
	if len(notes) < 2 {
		return ToolResult{Output: "文档不足，无法对比", IsError: true}
	}

	// 构建对比上下文
	context := BuildRAGContextFromNotes(notes)

	systemPrompt := prompt.Format("tool_compare", "你是一个对比分析助手。请对给定的多个文档进行对比分析。\n要求：\n1. 找出相同点和不同点\n2. 使用表格或列表展示对比结果\n3. 突出关键差异\n\n【文档内容】开始：\n%s\n【文档内容】结束", context)

	request, _ := call.Parameters["query"].(string)
	if request == "" {
		request, _ = call.Parameters["prompt"].(string)
	}
	if request == "" {
		request = "请对比分析以上文档的异同"
	}

	compareResult, err := callStreamingToolLLM(ctx, state, onToken, string(ToolCompare), []map[string]string{
		{"role": "user", "content": request},
	}, systemPrompt, 8192)

	if err != nil {
		return ToolResult{Output: "对比分析失败: " + err.Error(), IsError: true}
	}

	results := make([]SearchResult, 0, len(notes))
	for _, note := range notes {
		results = append(results, SearchResult{NoteItem: note, Score: 0.8})
	}

	return ToolResult{
		Output:    compareResult,
		Documents: results,
		Metadata:  map[string]interface{}{"doc_count": len(notes)},
		Final:     true,
	}
}

// executeGenerate 执行生成内容
func (te *ToolExecutor) executeGenerate(ctx context.Context, call ToolCall, state *QueryState, onToken func(string)) ToolResult {
	docIDs := te.extractDocIDs(call.Parameters)
	promptStr, _ := call.Parameters["prompt"].(string)
	if promptStr == "" {
		promptStr, _ = call.Parameters["query"].(string)
	}
	if promptStr == "" {
		promptStr = "请根据文档内容生成一份综合报告"
	}

	var notes []models.NoteItem
	if len(docIDs) > 0 {
		global.DB.Where("id IN ? AND deleted_at IS NULL", docIDs).Find(&notes)
	}

	context := ""
	if len(notes) > 0 {
		context = BuildRAGContextFromNotes(notes)
	}

	systemPrompt := prompt.Get("tool_generate", "你是一个内容生成助手。请根据用户需求生成相关内容。\n")
	if context != "" {
		systemPrompt = prompt.Format("tool_generate_with_context", "你是一个内容生成助手。请根据用户需求生成相关内容。\n【参考内容】开始：\n%s\n【参考内容】结束\n", context)
	}

	generated, err := callStreamingToolLLM(ctx, state, onToken, string(ToolGenerate), []map[string]string{
		{"role": "user", "content": promptStr},
	}, systemPrompt, 8192)

	if err != nil {
		return ToolResult{Output: "生成失败: " + err.Error(), IsError: true}
	}

	results := make([]SearchResult, 0, len(notes))
	for _, note := range notes {
		results = append(results, SearchResult{NoteItem: note, Score: 0.7})
	}

	return ToolResult{
		Output:    generated,
		Documents: results,
		Metadata:  map[string]interface{}{"prompt": promptStr},
		Final:     true,
	}
}

// executeAnalyze 执行关系分析
func (te *ToolExecutor) executeAnalyze(call ToolCall) ToolResult {
	docID, _ := call.Parameters["doc_id"].(uint)
	if docID == 0 {
		// 尝试从 docIDs 获取第一个
		docIDs := te.extractDocIDs(call.Parameters)
		if len(docIDs) > 0 {
			docID = docIDs[0]
		}
	}

	if docID == 0 {
		return ToolResult{Output: "未指定要分析的文档", IsError: true}
	}

	// 获取关联笔记
	related, err := GetRelatedNotes(docID)
	if err != nil {
		return ToolResult{Output: "分析失败: " + err.Error(), IsError: true}
	}

	// 构建分析结果
	output := fmt.Sprintf("文档 #%d 的关联分析结果：\n", docID)
	for i, r := range related {
		output += fmt.Sprintf("%d. %s (关联度: %.2f)\n", i+1, r.OriginalName, 0.5)
	}

	results := make([]SearchResult, 0, len(related))
	for _, note := range related {
		results = append(results, SearchResult{NoteItem: note, Score: 0.5})
	}

	return ToolResult{
		Output:    output,
		Documents: results,
		Metadata:  map[string]interface{}{"source_doc": docID, "related_count": len(related)},
		Final:     true,
	}
}

// extractDocIDs 从参数中提取文档ID列表
func (te *ToolExecutor) extractDocIDs(params map[string]interface{}) []uint {
	// 尝试从多个参数源获取
	for _, key := range []string{"documents", "prev_documents"} {
		if ids := parseIDsFromInterface(params[key]); len(ids) > 0 {
			return ids
		}
	}
	return nil
}

// parseIDsFromInterface 从接口值解析 ID 列表
func parseIDsFromInterface(v interface{}) []uint {
	if v == nil {
		return nil
	}

	switch val := v.(type) {
	case []uint:
		return val
	case []interface{}:
		result := make([]uint, 0, len(val))
		for _, id := range val {
			switch idVal := id.(type) {
			case uint:
				result = append(result, idVal)
			case int:
				result = append(result, uint(idVal))
			case float64:
				result = append(result, uint(idVal))
			}
		}
		return result
	case string:
		var ids []uint
		if json.Unmarshal([]byte(val), &ids) == nil {
			return ids
		}
	}
	return nil
}

// BuildToolCallInfo 构建前端展示的工具调用信息
func (te *ToolExecutor) BuildToolCallInfo(step int, call ToolCall, result ToolResult, duration int64) ToolCallInfo {
	// 截断输出
	output := result.Output
	if len(output) > 200 {
		output = output[:200] + "..."
	}

	// 提取文档ID
	docIDs := make([]uint, 0)
	for _, doc := range result.Documents {
		docIDs = append(docIDs, doc.ID)
	}

	return ToolCallInfo{
		Step:      step,
		Tool:      string(call.Tool),
		Input:     call.Parameters,
		Output:    output,
		Documents: docIDs,
		Duration:  duration,
		Timestamp: time.Now().Format("2006-01-02 15:04:05"),
	}
}

// BuildRAGContextFromNotes 从笔记列表构建上下文
func BuildRAGContextFromNotes(notes []models.NoteItem) string {
	if len(notes) == 0 {
		return ""
	}

	var sb strings.Builder
	for i, note := range notes {
		sb.WriteString(fmt.Sprintf("[%d] 标题: %s\n摘要: %s\n内容: %s\n\n",
			i+1, note.OriginalName, note.AiSummary, note.OcrText))
		if sb.Len() > 15000 {
			sb.WriteString("... (内容过长，已截断)")
			break
		}
	}
	return sb.String()
}

// ExecuteWithTiming 执行工具调用并记录耗时
func (te *ToolExecutor) ExecuteWithTiming(ctx context.Context, step int, call *ToolCall, confirmedTools []Tool, previousResults []ToolResult, state *QueryState, onToken func(string)) (ToolResult, ToolCallInfo) {
	start := time.Now()
	result := te.Execute(ctx, call, confirmedTools, previousResults, state, onToken)
	duration := time.Since(start).Milliseconds()

	info := te.BuildToolCallInfo(step, *call, result, duration)
	return result, info
}

// executeSaveNote 执行保存笔记
func (te *ToolExecutor) executeSaveNote(call ToolCall) ToolResult {
	title, _ := call.Parameters["title"].(string)
	content, _ := call.Parameters["content"].(string)
	tags, _ := call.Parameters["tags"].(string)

	log.Printf("[ToolExecutor] executeSaveNote: title=%q, contentLen=%d", title, len(content))

	if content == "" {
		return ToolResult{Output: "保存失败：内容不能为空", IsError: true}
	}

	if title == "" {
		title = "Agent 生成笔记 " + time.Now().Format("2006-01-02 15:04:05")
	}

	note, err := CreateNoteFromText(content, title)
	if err != nil {
		return ToolResult{Output: "保存失败: " + err.Error(), IsError: true}
	}

	// 如果有标签，额外同步一下（虽然 CreateNoteFromText 也会触发 AI 提炼标签，但这里可以手动覆盖）
	if tags != "" {
		syncTags(note.ID, tags)
	}

	return ToolResult{
		Output:    fmt.Sprintf("笔记已成功保存。标题: %s, ID: %d", note.OriginalName, note.ID),
		Documents: []SearchResult{{NoteItem: *note, Score: 1.0}},
		Metadata:  map[string]interface{}{"note_id": note.ID},
		Final:     true,
	}
}
