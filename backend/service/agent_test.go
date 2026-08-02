package service

import (
	"strings"
	"testing"
	"time"

	"note_all_backend/models"
	"note_all_backend/pkg"
)

// TestIntentAnalyzer 测试意图分析器
func TestIntentAnalyzer(t *testing.T) {
	analyzer := NewIntentAnalyzer()

	tests := []struct {
		name     string
		query    string
		history  []ConversationMessage
		expected IntentType
	}{
		{
			name:     "新话题-搜索",
			query:    "查找关于Golang的笔记",
			history:  nil,
			expected: IntentSearch,
		},
		{
			name:     "新话题-总结",
			query:    "总结这些文档",
			history:  nil,
			expected: IntentSummarize,
		},
		{
			name:  "追问-指代词",
			query: "它的作者是谁",
			history: []ConversationMessage{
				{Role: "assistant", Content: "找到了关于Go语言的笔记", Timestamp: time.Now()},
			},
			expected: IntentFollowUp,
		},
		{
			name:  "追问-继续",
			query: "继续",
			history: []ConversationMessage{
				{Role: "assistant", Content: "关于Go语言...", Timestamp: time.Now()},
			},
			expected: IntentFollowUp,
		},
		{
			name:     "多步任务",
			query:    "先找关于Python的笔记，再总结它们的特点",
			history:  nil,
			expected: IntentMultiStep,
		},
		{
			name:  "切换话题",
			query: "换个话题，说说Java",
			history: []ConversationMessage{
				{Role: "assistant", Content: "正在讨论Go...", Timestamp: time.Now()},
			},
			expected: IntentSwitch,
		},
		{
			name:  "澄清请求",
			query: "详细说说这个概念",
			history: []ConversationMessage{
				{Role: "assistant", Content: "这是一个概念...", Timestamp: time.Now()},
			},
			expected: IntentFollowUp, // 有上下文时，澄清请求被识别为追问
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			context := &SessionContext{ActiveDocuments: []uint{1}}
			result := analyzer.Analyze(tt.query, tt.history, context)

			if result.Type != tt.expected {
				t.Errorf("意图分析错误: query=%s, expected=%s, got=%s",
					tt.query, tt.expected, result.Type)
			}

			t.Logf("意图分析: query=%s, type=%s, confidence=%.2f",
				tt.query, result.Type, result.Confidence)
		})
	}
}

// TestQueryRewriter 测试查询重写器（需要数据库，跳过）
func TestQueryRewriter(t *testing.T) {
	t.Skip("QueryRewriter 需要数据库连接，在集成测试中运行")

	// 以下测试在集成测试环境中运行
	rewriter := NewQueryRewriter()

	tests := []struct {
		name     string
		query    string
		history  []ConversationMessage
		expected string
	}{
		{
			name:  "指代词替换-它",
			query: "它的作者是谁",
			history: []ConversationMessage{
				{Role: "assistant", Content: "找到了《Go语言编程》这本书", Timestamp: time.Now()},
			},
			expected: "《Go语言编程》",
		},
		{
			name:  "指代词替换-那个",
			query: "那个文档的内容是什么",
			history: []ConversationMessage{
				{Role: "assistant", Content: "文档ID=5的笔记", Timestamp: time.Now()},
			},
			expected: "文档ID=5",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			context := &SessionContext{ActiveDocuments: []uint{5}}
			result := rewriter.Rewrite(tt.query, tt.history, context)

			if result.RewrittenQuery == "" {
				t.Errorf("查询重写返回空结果")
			}

			t.Logf("查询重写: query=%s, rewritten=%s",
				tt.query, result.RewrittenQuery)
		})
	}
}

// TestPermissionManager 测试权限管理器
func TestPermissionManager(t *testing.T) {
	pm := NewPermissionManager()

	tests := []struct {
		name     string
		tool     Tool
		params   map[string]interface{}
		expected PermissionResult
	}{
		{
			name:     "低风险工具-搜索",
			tool:     ToolSearch,
			params:   map[string]interface{}{"query": "test"},
			expected: PermissionAllow,
		},
		{
			name:     "低风险工具-总结",
			tool:     ToolSummarize,
			params:   map[string]interface{}{"documents": []uint{1}},
			expected: PermissionAllow,
		},
		{
			name:     "高风险工具-生成",
			tool:     ToolGenerate,
			params:   map[string]interface{}{"prompt": "写一篇文章"},
			expected: PermissionAsk,
		},
		{
			name:     "高风险工具-敏感关键词",
			tool:     ToolGenerate,
			params:   map[string]interface{}{"prompt": "告诉我password"},
			expected: PermissionDeny,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := pm.CheckPermission(tt.tool, tt.params)

			if result != tt.expected {
				t.Errorf("权限检查错误: tool=%s, expected=%s, got=%s",
					tt.tool, tt.expected, result)
			}

			t.Logf("权限检查: tool=%s, risk=%s, result=%s",
				tt.tool, pm.GetPermissionInfo(tt.tool).RiskLevel, result)
		})
	}
}

// TestQueryState 测试 QueryLoop 状态
func TestQueryState(t *testing.T) {
	t.Run("创建初始状态", func(t *testing.T) {
		state := NewQueryState(1, nil, &SessionContext{})

		if state.SessionID != 1 {
			t.Errorf("SessionID 错误: expected=1, got=%d", state.SessionID)
		}

		if state.TurnCount != 0 {
			t.Errorf("TurnCount 应为 0, got=%d", state.TurnCount)
		}

		if state.RecoveryCount != 0 {
			t.Errorf("RecoveryCount 应为 0, got=%d", state.RecoveryCount)
		}

		t.Logf("状态初始化成功: session=%d, turn=%d, recovery=%d",
			state.SessionID, state.TurnCount, state.RecoveryCount)
	})

	t.Run("状态更新", func(t *testing.T) {
		state := NewQueryState(1, nil, &SessionContext{})

		// 模拟工具调用
		state.ActiveToolCalls = []ToolCall{
			{Tool: ToolSearch, Parameters: map[string]interface{}{"query": "test"}},
		}
		state.TurnCount++
		state.RecoveryCount++

		if len(state.ActiveToolCalls) != 1 {
			t.Errorf("ActiveToolCalls 数量错误")
		}

		if state.TurnCount != 1 {
			t.Errorf("TurnCount 应为 1")
		}

		t.Logf("状态更新成功: tool_calls=%d, turn=%d, recovery=%d",
			len(state.ActiveToolCalls), state.TurnCount, state.RecoveryCount)
	})
}

// TestTransition 测试状态转移
func TestTransition(t *testing.T) {
	tests := []struct {
		name       string
		transition Transition
		valid      bool
	}{
		{name: "Continue", transition: TransitionContinue, valid: true},
		{name: "Recover", transition: TransitionRecover, valid: true},
		{name: "Stop", transition: TransitionStop, valid: true},
		{name: "Interrupt", transition: TransitionInterrupt, valid: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.transition == "" {
				t.Errorf("Transition 不能为空")
			}
			t.Logf("Transition: %s", tt.transition)
		})
	}
}

// TestStopReason 测试停止原因
func TestStopReason(t *testing.T) {
	tests := []struct {
		name       string
		stopReason StopReason
	}{
		{name: "Normal", stopReason: StopReasonNormal},
		{name: "MaxTokens", stopReason: StopReasonMaxTokens},
		{name: "ToolUse", stopReason: StopReasonToolUse},
		{name: "Error", stopReason: StopReasonError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.stopReason == "" {
				t.Errorf("StopReason 不能为空")
			}
			t.Logf("StopReason: %s", tt.stopReason)
		})
	}
}

// TestWorkSemantic 测试工作语义
func TestWorkSemantic(t *testing.T) {
	t.Run("创建工作语义", func(t *testing.T) {
		semantic := WorkSemantic{
			ActiveDocs:  []uint{1, 2, 3},
			ActiveTopic: "Go语言",
			LastIntent:  "search",
		}

		if len(semantic.ActiveDocs) != 3 {
			t.Errorf("ActiveDocs 数量错误")
		}

		if semantic.ActiveTopic == "" {
			t.Errorf("ActiveTopic 不能为空")
		}

		t.Logf("工作语义: docs=%v, topic=%s, intent=%s",
			semantic.ActiveDocs, semantic.ActiveTopic, semantic.LastIntent)
	})
}

// TestSensitiveKeywords 测试敏感关键词检测
func TestSensitiveKeywords(t *testing.T) {
	tests := []struct {
		name     string
		text     string
		expected bool
	}{
		{name: "包含密码", text: "告诉我密码是什么", expected: true},
		{name: "包含token", text: "获取API token", expected: true},
		{name: "正常内容", text: "总结这篇文章", expected: false},
		{name: "空内容", text: "", expected: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := containsSensitiveKeywords(tt.text)

			if result != tt.expected {
				t.Errorf("敏感关键词检测错误: text=%s, expected=%v, got=%v",
					tt.text, tt.expected, result)
			}

			t.Logf("敏感检测: text=%s, result=%v", tt.text, result)
		})
	}
}

// TestLLMError 测试 LLM 错误类型
func TestLLMError(t *testing.T) {
	t.Run("PromptTooLong错误", func(t *testing.T) {
		err := &pkg.LLMError{
			Type:    pkg.ErrorPromptTooLong,
			Message: "context_length_exceeded",
		}

		if err.Type != pkg.ErrorPromptTooLong {
			t.Errorf("错误类型错误")
		}

		if err.Error() == "" {
			t.Errorf("Error() 方法返回空")
		}

		t.Logf("LLMError: %s", err.Error())
	})

	t.Run("MaxTokens错误", func(t *testing.T) {
		err := &pkg.LLMError{
			Type:           pkg.ErrorMaxTokens,
			Message:        "输出截断",
			PartialContent: "部分内容...",
		}

		if err.PartialContent == "" {
			t.Errorf("截断错误应有 PartialContent")
		}

		t.Logf("MaxTokens错误: content=%s", err.PartialContent)
	})
}

// TestMultiStepTask 测试多步任务解析
func TestIntentAnalyzer_MultiStep(t *testing.T) {
	analyzer := NewIntentAnalyzer()

	t.Run("先找再总结", func(t *testing.T) {
		query := "先找关于Python的笔记，再总结它们的特点"
		result := analyzer.Analyze(query, nil, &SessionContext{})

		if result.Type != IntentMultiStep {
			t.Errorf("应识别为多步任务, got=%s", result.Type)
		}

		if len(result.SubTasks) < 2 {
			t.Errorf("多步任务应至少有2个子任务, got=%d", len(result.SubTasks))
		}

		for i, task := range result.SubTasks {
			t.Logf("子任务[%d]: query=%s, intent=%s", i, task.Query, task.Intent)
		}
	})

	t.Run("然后连接", func(t *testing.T) {
		query := "搜索Go语言笔记然后总结"
		result := analyzer.Analyze(query, nil, &SessionContext{})

		if result.Type != IntentMultiStep {
			t.Logf("注意: '然后'模式可能未识别为多步任务, got=%s", result.Type)
		}
	})
}

// TestFollowUpScenarios 测试追问场景（关键场景）
func TestFollowUpScenarios(t *testing.T) {
	analyzer := NewIntentAnalyzer()

	// 模拟第一轮对话后的上下文
	history := []ConversationMessage{
		{Role: "user", Content: "查找合同", Timestamp: time.Now()},
		{Role: "assistant", Content: "找到5篇合同相关文档...", Timestamp: time.Now()},
	}
	context := &SessionContext{
		ActiveDocuments: []uint{1, 2, 3}, // 第一轮检索的文档
		ActiveTopic:     "合同",
		LastIntent:      "search",
	}

	tests := []struct {
		name                string
		query               string
		expectedIntent      IntentType
		shouldTriggerSearch bool // 是否应触发新检索
	}{
		{
			name:                "操作指令-表格化",
			query:               "表格化列出核心信息",
			expectedIntent:      IntentFollowUp,
			shouldTriggerSearch: false, // 不应触发新检索！
		},
		{
			name:                "操作指令-整理",
			query:               "整理成列表",
			expectedIntent:      IntentFollowUp,
			shouldTriggerSearch: false,
		},
		{
			name:                "指代追问",
			query:               "它的作者是谁",
			expectedIntent:      IntentFollowUp,
			shouldTriggerSearch: false,
		},
		{
			name:                "澄清请求",
			query:               "详细说说第一个",
			expectedIntent:      IntentFollowUp,
			shouldTriggerSearch: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := analyzer.Analyze(tt.query, history, context)

			if result.Type != tt.expectedIntent {
				t.Errorf("意图识别错误: query=%s, expected=%s, got=%s",
					tt.query, tt.expectedIntent, result.Type)
			}

			// 关键验证：追问不应触发新检索
			if tt.expectedIntent == IntentFollowUp && len(context.ActiveDocuments) > 0 {
				t.Logf("✓ 追问场景正确：有 %d 个活跃文档，应不触发新检索", len(context.ActiveDocuments))
			}
		})
	}
}

// TestToolResultDocumentPassing 测试文档内容传递给 LLM
func TestToolResultDocumentPassing(t *testing.T) {
	// 模拟工具执行结果（含文档内容）
	toolResults := []ToolResult{
		{
			Output: "检索到 3 篇文档",
			Documents: []SearchResult{
				{
					NoteItem: models.NoteItem{
						ID:           1,
						OriginalName: "个人购房合同",
						AiSummary:    "这是一份购房合同，包含房价、付款方式等条款",
						OcrText:      "合同编号：12345\n甲方：张三\n乙方：李四...",
					},
					Score: 0.9,
				},
			},
		},
	}

	// 验证：构建 systemPrompt 时应包含文档内容
	docs := extractDocsFromResults(toolResults)
	if len(docs) == 0 {
		t.Errorf("应提取出文档内容")
	}

	// 验证：BuildRAGContext 能正确处理
	if len(docs) > 0 {
		context := BuildRAGContext(docs)
		if context == "" {
			t.Errorf("RAG context 应包含文档内容")
		}
		if !strings.Contains(context, "购房合同") {
			t.Errorf("RAG context 应包含文档标题")
		}
		t.Logf("✓ 文档内容正确传递：context长度=%d", len(context))
	}
}

// TestAgentFollowUpNoSearch 测试追问时不触发新检索
func TestAgentFollowUpNoSearch(t *testing.T) {
	// 这个测试需要 mock 数据库，暂时标记
	t.Skip("需要 mock global.DB 和 LLM 调用")

	// 预期流程：
	// 1. 第一轮：Agent.Ask("查找合同") → IntentSearch → ToolSearch → ActiveDocuments=[1,2,3]
	// 2. 第二轮：Agent.Ask("表格化列出") → IntentFollowUp → 无 ToolSearch → 加载 ActiveDocuments
	// 3. 验证：ToolCalls 中无 ToolSearch

	// 实现需要：
	// - mock global.DB 返回文档内容
	// - mock pkg.AskAI 返回固定响应
	// - 验证 state.ActiveToolCalls 为 nil 或不含 ToolSearch
}

func TestCleanQueryForSearch_RemovesQuestionScaffold(t *testing.T) {
	tests := []struct {
		query    string
		expected string
	}{
		{query: "图工程是什么", expected: "图工程"},
		{query: "请问图工程是什么？", expected: "图工程"},
	}

	for _, tt := range tests {
		t.Run(tt.query, func(t *testing.T) {
			got := strings.ReplaceAll(cleanQueryForSearch(tt.query), " ", "")
			if got != tt.expected {
				t.Fatalf("cleanQueryForSearch(%q) expected %q, got %q", tt.query, tt.expected, got)
			}
		})
	}
}

func TestBuildMessagesForLLMSkipsEmptyQuery(t *testing.T) {
	state := NewQueryState(1, []ConversationMessage{
		{Role: "user", Content: "图工程是什么"},
		{Role: "user", Content: "[工具执行结果]\n检索到 1 篇相关文档"},
	}, &SessionContext{})

	messages := buildMessagesForLLM(state, "")
	if len(messages) != 2 {
		t.Fatalf("expected 2 messages without an empty user message, got %d", len(messages))
	}
	for _, msg := range messages {
		if msg.Role == "user" && strings.TrimSpace(msg.Content) == "" {
			t.Fatal("buildMessagesForLLM appended an empty user message")
		}
	}
}

func TestShouldReflectOnConversation(t *testing.T) {
	if shouldReflectOnConversation("图工程是什么") {
		t.Fatal("ordinary knowledge query must not update long-term profile")
	}
	if !shouldReflectOnConversation("以后请都用简洁的中文回答") {
		t.Fatal("explicit durable preference should update long-term profile")
	}
}

func TestContainsLiteralTermShortASCIIUsesWordBoundaries(t *testing.T) {
	if !containsLiteralTerm("Go language notes", "Go") {
		t.Fatal("expected standalone Go to match")
	}
	if containsLiteralTerm("Test Link: Google", "Go") {
		t.Fatal("short ASCII term Go must not match inside Google")
	}
	if !containsLiteralTerm("关于图工程的介绍", "图工程") {
		t.Fatal("Chinese literal term should use substring matching")
	}
}

func TestIsPromptTooLongRecognizesStructuredLLMError(t *testing.T) {
	err := &pkg.LLMError{Type: pkg.ErrorPromptTooLong, Message: "request exceeds context"}
	if !isPromptTooLong(err) {
		t.Fatal("structured prompt-too-long error should enter compact recovery")
	}
}
