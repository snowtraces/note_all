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
)

func TestValidateAndNormalizeReadOnlySQL(t *testing.T) {
	validCases := []string{
		"SELECT COUNT(*) FROM note_items;",
		"```sql\nSELECT id, original_name FROM note_items WHERE deleted_at IS NULL LIMIT 10\n```",
		"WITH recent AS (SELECT * FROM note_items WHERE deleted_at IS NULL) SELECT COUNT(*) FROM recent",
		"SELECT '-- 不是注释' AS text FROM note_items -- 末尾注释\n",
	}
	for _, sql := range validCases {
		got, err := validateAndNormalizeReadOnlySQL(sql)
		if err != nil {
			t.Fatalf("合法只读 SQL 被拒绝: sql=%q err=%v", sql, err)
		}
		if strings.Contains(got, "```") {
			t.Fatalf("代码块围栏应被去除: %q", got)
		}
	}

	invalidCases := []string{
		"DELETE FROM note_items",
		"UPDATE note_items SET is_archived = 1",
		"INSERT INTO note_items(storage_id) VALUES ('x')",
		"DROP TABLE note_items",
		"PRAGMA table_info(note_items)",
		"SELECT 1; DELETE FROM note_items",
		"WITH x AS (SELECT 1) DELETE FROM note_items",
		"SELECT * FROM sqlite_master",
		"SELECT load_extension('evil')",
		"SELECT * FROM note_items /* 未闭合",
		"",
	}
	for _, sql := range invalidCases {
		if _, err := validateAndNormalizeReadOnlySQL(sql); err == nil {
			t.Fatalf("危险或非法 SQL 未被拒绝: %q", sql)
		}
	}
}

func TestExtractSQLFromLLMResponse(t *testing.T) {
	cases := []struct {
		name string
		resp string
		want string
	}{
		{
			name: "json",
			resp: `{"sql":"SELECT COUNT(*) FROM note_items","explanation":"统计篇数"}`,
			want: "SELECT COUNT(*) FROM note_items",
		},
		{
			name: "fenced json",
			resp: "```json\n{\"sql\":\"SELECT id FROM note_items LIMIT 1\",\"explanation\":\"列出\"}\n```",
			want: "SELECT id FROM note_items LIMIT 1",
		},
		{
			name: "sql block",
			resp: "```sql\nSELECT original_name FROM note_items LIMIT 5\n```",
			want: "SELECT original_name FROM note_items LIMIT 5",
		},
		{
			name: "bare",
			resp: "SELECT COUNT(*) AS article_count FROM note_items",
			want: "SELECT COUNT(*) AS article_count FROM note_items",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := extractSQLFromLLMResponse(tc.resp)
			if err != nil {
				t.Fatalf("提取 SQL 失败: %v", err)
			}
			if got != tc.want {
				t.Fatalf("SQL 提取错误: got=%q want=%q", got, tc.want)
			}
		})
	}
}

func TestSQLQueryIntentComesFromLLMSemantics(t *testing.T) {
	oldConfig := global.Config
	defer func() { global.Config = oldConfig }()

	var captured []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&payload)
		if len(payload.Messages) > 0 {
			captured = append(captured, payload.Messages[len(payload.Messages)-1].Content)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"choices": []map[string]interface{}{{
				"message":       map[string]string{"content": `{"intent":"sql_query","confidence":0.97,"reason":"结构化统计/筛选"}`},
				"finish_reason": "stop",
			}},
		})
	}))
	defer server.Close()
	global.Config.LlmApiUrl = server.URL
	global.Config.LlmApiToken = "test-token"
	global.Config.LlmModelID = "test-model"
	global.Config.LlmMaxOutputTokens = 1024

	analyzer := NewIntentAnalyzer()
	for _, query := range []string{"本周新增了多少篇文章", "找一下包含RAG的文章"} {
		result := analyzer.Analyze(query, nil, &SessionContext{})
		if result.Type != IntentSQLQuery {
			t.Fatalf("query=%q 应由语义识别为 sql_query，实际=%s", query, result.Type)
		}
	}

	history := []ConversationMessage{
		{Role: "user", Content: "本周新增了多少篇文章", Intent: string(IntentSQLQuery)},
		{Role: "assistant", Content: "本周新增了 1 篇文章。", Intent: string(IntentSQLQuery)},
	}
	ctx := &SessionContext{
		LastIntent: string(IntentSQLQuery),
		LastSQL:    "SELECT COUNT(*) FROM note_items WHERE created_at >= '2026-12-21 00:00:00'",
	}
	result := analyzer.Analyze("那上周呢", history, ctx)
	if result.Type != IntentSQLQuery {
		t.Fatalf("多轮 SQL 跟进应由语义识别为 sql_query，实际=%s", result.Type)
	}
	if len(captured) == 0 {
		t.Fatal("未捕获到意图识别请求")
	}
	lastPrompt := captured[len(captured)-1]
	if !strings.Contains(lastPrompt, "上一轮已执行的 SQL") || !strings.Contains(lastPrompt, "本周新增了 1 篇文章") {
		t.Fatalf("意图识别应携带会话历史与上一轮 SQL，实际 prompt=%q", lastPrompt)
	}
}

func TestCollectSQLHistoryOnlyKeepsSQLThread(t *testing.T) {
	state := &QueryState{
		Messages: []ConversationMessage{
			{Role: "user", Content: "帮我找 Docker 资料", Intent: "search"},
			{Role: "assistant", Content: "已找到 Docker 资料", Intent: "search"},
			{Role: "user", Content: "本周新增了多少篇文章", Intent: string(IntentSQLQuery)},
			{Role: "assistant", Content: "本周新增了 1 篇文章。", Intent: string(IntentSQLQuery)},
			{Role: "user", Content: "那上周呢", Intent: ""},
		},
	}
	history := collectSQLHistory(state)
	if len(history) != 2 {
		t.Fatalf("只应收集连续 SQL 对话，实际 %d 条: %+v", len(history), history)
	}
	if history[0].Content != "本周新增了多少篇文章" || history[1].Role != "assistant" {
		t.Fatalf("SQL 历史收集错误: %+v", history)
	}
}

func TestSQLQueryToolCountsThisWeekAndOrganizesResult(t *testing.T) {
	oldDB, oldConfig := global.DB, global.Config
	defer func() {
		global.DB, global.Config = oldDB, oldConfig
	}()

	db := setupTestDB(t)
	global.DB = db

	now := time.Now()
	weekday := int(now.Weekday())
	if weekday == 0 {
		weekday = 7
	}
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	weekStart := todayStart.AddDate(0, 0, -(weekday - 1))
	weekStartStr := weekStart.Format("2006-01-02 00:00:00")
	weekEndStr := weekStart.AddDate(0, 0, 7).Format("2006-01-02 00:00:00")

	notes := []models.NoteItem{
		{
			OriginalName: "RAG 实践指南",
			StorageID:    "sql-week-1",
			OcrText:      "本文介绍 RAG 检索增强生成。",
			AiSummary:    "RAG 入门",
			CreatedAt:    now,
		},
		{
			OriginalName: "旧笔记",
			StorageID:    "sql-old-1",
			OcrText:      "旧内容",
			CreatedAt:    weekStart.AddDate(0, 0, -3),
		},
		{
			OriginalName: "RAG 归档笔记",
			StorageID:    "sql-archived-1",
			OcrText:      "归档的 RAG 内容",
			IsArchived:   true,
			CreatedAt:    now,
		},
	}
	for i := range notes {
		if err := db.Create(&notes[i]).Error; err != nil {
			t.Fatalf("创建测试笔记失败: %v", err)
		}
	}

	var sawGenerator, sawOrganizer bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Stream   bool `json:"stream"`
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if !payload.Stream {
			sawGenerator = true
			userMsg := ""
			if len(payload.Messages) > 0 {
				userMsg = payload.Messages[len(payload.Messages)-1].Content
			}
			if !strings.Contains(userMsg, "CREATE TABLE note_items") || !strings.Contains(userMsg, "本周新增了多少篇文章") {
				t.Errorf("SQL 生成 prompt 缺少 DDL 或用户问题: %s", userMsg)
			}
			sqlText := fmt.Sprintf("SELECT COUNT(*) AS article_count FROM note_items WHERE deleted_at IS NULL AND is_archived = 0 AND created_at >= '%s' AND created_at < '%s'", weekStartStr, weekEndStr)
			respJSON, _ := json.Marshal(map[string]interface{}{
				"choices": []map[string]interface{}{{
					"message":       map[string]string{"content": fmt.Sprintf(`{"sql":%q,"explanation":"统计本周新增"}`, sqlText)},
					"finish_reason": "stop",
				}},
			})
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(respJSON)
			return
		}
		sawOrganizer = true
		userMsg := ""
		if len(payload.Messages) > 0 {
			userMsg = payload.Messages[len(payload.Messages)-1].Content
		}
		if !strings.Contains(userMsg, "article_count") {
			t.Errorf("结果整理 prompt 缺少查询结果：%s", userMsg)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		chunks := []string{
			"本周新增了 ",
			"**1** 篇文章。",
		}
		for i, chunk := range chunks {
			finish := ""
			if i == len(chunks)-1 {
				finish = "stop"
			}
			line, _ := json.Marshal(map[string]interface{}{
				"choices": []map[string]interface{}{{
					"delta":         map[string]string{"content": chunk},
					"finish_reason": finish,
				}},
			})
			_, _ = fmt.Fprintf(w, "data: %s\n\n", line)
			if flusher != nil {
				flusher.Flush()
			}
		}
		_, _ = fmt.Fprintf(w, "data: %s\n\n", `{"choices":[],"usage":{"prompt_tokens":60,"completion_tokens":8,"total_tokens":68}}`)
		_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer server.Close()
	global.Config.LlmApiUrl = server.URL
	global.Config.LlmApiToken = "test-token"
	global.Config.LlmModelID = "test-model"
	global.Config.LlmMaxOutputTokens = 2048

	var deltas []string
	state := NewQueryState(1, nil, &SessionContext{})
	state.Messages = append(state.Messages, ConversationMessage{Role: "user", Content: "本周新增了多少篇文章"})
	state.OnToken = func(delta string) { deltas = append(deltas, delta) }
	call := ToolCall{
		Tool:       ToolSQLQuery,
		Parameters: map[string]interface{}{"query": "本周新增了多少篇文章"},
	}
	result, info := NewToolExecutor().ExecuteWithTiming(
		context.Background(), 1, &call, nil, nil, state, state.OnToken,
	)
	if result.IsError {
		t.Fatalf("SQL 工具执行失败: %s", result.Output)
	}
	if !sawGenerator || !sawOrganizer {
		t.Fatalf("应完成 SQL 生成与结果整理两次模型调用: generator=%v organizer=%v", sawGenerator, sawOrganizer)
	}
	if !result.Final {
		t.Fatal("SQL 工具应直接返回最终整理结果")
	}
	if result.Output != "本周新增了 **1** 篇文章。" {
		t.Fatalf("结果组织不正确: %q", result.Output)
	}
	if strings.Join(deltas, "") != result.Output {
		t.Fatalf("结果应流式输出: deltas=%q", strings.Join(deltas, ""))
	}
	if state.Context == nil || !strings.Contains(state.Context.LastSQL, "COUNT(*)") {
		t.Fatalf("应保存上一轮 SQL 供多轮改写: %+v", state.Context)
	}
	if !strings.Contains(info.Input["generated_sql"].(string), "article_count") {
		t.Fatalf("工具调用轨迹应包含生成 SQL: %+v", info.Input)
	}

	// 关键词包含筛选：只返回未归档且正文/标题包含 RAG 的文章，并生成引用文档。
	filterSQL, err := validateAndNormalizeReadOnlySQL(
		"SELECT id, original_name, ai_title, ai_summary FROM note_items WHERE deleted_at IS NULL AND is_archived = 0 AND (instr(COALESCE(original_name,''),'RAG') > 0 OR instr(COALESCE(ocr_text,''),'RAG') > 0) ORDER BY created_at DESC LIMIT 50",
	)
	if err != nil {
		t.Fatalf("筛选 SQL 校验失败: %v", err)
	}
	exec, err := executeReadOnlySQLQuery(context.Background(), filterSQL)
	if err != nil {
		t.Fatalf("筛选 SQL 执行失败: %v", err)
	}
	if len(exec.Rows) != 1 {
		t.Fatalf("应匹配 1 篇未归档 RAG 文章，实际 %d: %+v", len(exec.Rows), exec.Rows)
	}
	docs := extractDocsFromSQLRows(exec.Rows)
	if len(docs) != 1 || docs[0].OriginalName != "RAG 实践指南" {
		t.Fatalf("SQL 列表结果应回填引用文档: %+v", docs)
	}
	fallback := formatSQLResultFallback(exec)
	if !strings.Contains(fallback, "[[RAG 实践指南]]") {
		t.Fatalf("确定性兜底应引用命中的文章标题: %q", fallback)
	}
}

func TestSQLQueryPermissionIsReadOnlyLowRisk(t *testing.T) {
	pm := NewPermissionManager()
	if got := pm.CheckPermission(ToolSQLQuery, nil); got != PermissionAllow {
		t.Fatalf("sql_query 应默认放行，实际=%s", got)
	}
	info := pm.GetPermissionInfo(ToolSQLQuery)
	if info.RiskLevel != RiskLow {
		t.Fatalf("sql_query 应为低风险只读工具，实际=%s", info.RiskLevel)
	}
}
