package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"note_all_backend/global"
	"note_all_backend/models"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// TestGenerateToolStreamsFinalContentWithoutTreatingBusinessWordsAsError
// 复现用户日志：生成正文中出现“失败类型/失败案例”时，旧逻辑误判工具失败并记录警告。
func TestGenerateToolStreamsFinalContentWithoutTreatingBusinessWordsAsError(t *testing.T) {
	oldDB, oldConfig := global.DB, global.Config
	defer func() {
		global.DB, global.Config = oldDB, oldConfig
	}()

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("无法打开内存数据库: %v", err)
	}
	if err := db.AutoMigrate(&models.NoteItem{}); err != nil {
		t.Fatalf("迁移失败: %v", err)
	}
	global.DB = db

	note := models.NoteItem{
		OriginalName: "提示词资料",
		StorageID:    "tool_stream_note",
		Status:       "analyzed",
		OcrText:      "提示词应明确任务、上下文、约束与输出格式。",
	}
	if err := db.Create(&note).Error; err != nil {
		t.Fatalf("创建测试笔记失败: %v", err)
	}

	var sawStream bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Stream bool `json:"stream"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		sawStream = payload.Stream
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		chunks := []string{
			`{"choices":[{"delta":{"content":"## 常见反模式\n"},"finish_reason":""}]}`,
			`{"choices":[{"delta":{"content":"- 失败类型：缺少示例。"},"finish_reason":"stop"}]}`,
			`{"choices":[],"usage":{"prompt_tokens":88,"completion_tokens":12,"total_tokens":100}}`,
		}
		for _, chunk := range chunks {
			fmt.Fprintf(w, "data: %s\n\n", chunk)
			if flusher != nil {
				flusher.Flush()
			}
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer server.Close()
	global.Config.LlmApiUrl = server.URL
	global.Config.LlmApiToken = "test-token"
	global.Config.LlmModelID = "test-model"

	var deltas []string
	state := NewQueryState(1, nil, &SessionContext{})
	state.OnToken = func(delta string) { deltas = append(deltas, delta) }
	call := ToolCall{
		Tool: ToolGenerate,
		Parameters: map[string]interface{}{
			"query":     "如何写提示词",
			"documents": []uint{note.ID},
		},
	}
	start := time.Now()
	result, _ := NewToolExecutor().ExecuteWithTiming(
		context.Background(), 1, &call, []Tool{ToolGenerate}, nil, state, state.OnToken,
	)
	if !sawStream {
		t.Fatal("生成类工具必须请求上游流式输出")
	}
	if result.IsError {
		t.Fatalf("正文包含“失败类型”不应被判为执行错误: %+v", result)
	}
	if !result.Final {
		t.Fatal("生成结果应为可直接返回的最终回答")
	}
	want := "## 常见反模式\n- 失败类型：缺少示例。"
	if result.Output != want {
		t.Fatalf("生成正文不完整: got=%q want=%q", result.Output, want)
	}
	if strings.Join(deltas, "") != want || len(deltas) < 2 {
		t.Fatalf("正文应分多次增量推送，deltas=%q", deltas)
	}
	if state.TotalUsage.InputTokens != 88 || state.TotalUsage.OutputTokens != 12 || state.TotalUsage.TotalTokens != 100 {
		t.Fatalf("工具 LLM usage 未计入本轮统计: %+v", state.TotalUsage)
	}
	if time.Since(start) <= 0 {
		t.Fatal("工具执行耗时应可记录")
	}
}

func TestBuildDirectFinalResponseUsesFinalOutputsButKeepsAllReferenceCandidates(t *testing.T) {
	results := []ToolResult{
		{Output: "检索到 1 篇相关文档", Documents: []SearchResult{
			{NoteItem: models.NoteItem{ID: 1, OriginalName: "提示词写作指南"}, Score: 0.9},
		}},
		{Output: "## 最终回答\n参考 [[提示词写作指南]] 的结论。", Documents: []SearchResult{
			{NoteItem: models.NoteItem{ID: 1, OriginalName: "提示词写作指南"}, Score: 0.9},
		}, Final: true},
	}
	resp := buildDirectFinalResponse(results, nil, IntentResult{Type: IntentGenerate, Confidence: 0.9}, 7)
	if strings.Contains(resp.Content, "检索到 1 篇相关文档") {
		t.Fatalf("中间工具摘要不应混入最终正文: %q", resp.Content)
	}
	if resp.Content != "## 最终回答\n参考 [[提示词写作指南]] 的结论。" {
		t.Fatalf("最终正文错误: %q", resp.Content)
	}
	if len(resp.References) != 1 || resp.References[0].DocumentID != 1 {
		t.Fatalf("应保留生成结果中实际引用的文档: %+v", resp.References)
	}
}

func TestGeneratePermissionConfirmationIsNotAnExecutionError(t *testing.T) {
	call := ToolCall{
		Tool:       ToolGenerate,
		Parameters: map[string]interface{}{"query": "写一份提示词指南"},
	}
	result := NewToolExecutor().Execute(context.Background(), &call, nil, nil, nil, nil)
	if result.IsError {
		t.Fatalf("等待用户确认不应被标记为执行错误: %+v", result)
	}
	if !result.NeedsConfirmation {
		t.Fatalf("generate 首次调用应进入待确认状态: %+v", result)
	}
	if !strings.HasPrefix(result.Output, "需要确认：工具 generate") {
		t.Fatalf("确认提示格式不应变化: %q", result.Output)
	}
}
