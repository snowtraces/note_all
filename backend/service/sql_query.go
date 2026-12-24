package service

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"regexp"
	"strings"
	"time"
	"unicode"

	"note_all_backend/global"
	"note_all_backend/models"
	"note_all_backend/pkg"
	"note_all_backend/pkg/prompt"
)

const maxSQLRows = 200

const noteDatabaseDDL = `-- SQLite 数据库
CREATE TABLE note_items (
  id INTEGER PRIMARY KEY,
  created_at DATETIME NOT NULL,        -- 创建时间（本地时间文本，如 '2026-12-23 17:36:47.1+08:00'）
  updated_at DATETIME NOT NULL,
  deleted_at DATETIME NULL,           -- 软删除标记；查询必须过滤 deleted_at IS NULL
  original_name TEXT NOT NULL,        -- 原始标题/文件名
  storage_id TEXT NOT NULL,
  file_type TEXT,                     -- 例如 text/plain、image/png、application/pdf
  file_size INTEGER,                  -- 字节数
  ocr_text TEXT,                      -- 正文/OCR 文本
  ai_title TEXT,                      -- AI 生成标题
  ai_summary TEXT,                    -- AI 摘要
  ai_tags TEXT,                       -- AI 标签，逗号分隔冗余字段
  original_url TEXT,
  status TEXT,                        -- pending/ocred/analyzed/done/error
  is_archived BOOLEAN NOT NULL DEFAULT 0, -- 1 表示已归档
  user_comment TEXT,
  is_wiki BOOLEAN NOT NULL DEFAULT 0  -- 1 表示 WIKI 合成笔记
);
CREATE TABLE note_tags (
  id INTEGER PRIMARY KEY,
  note_id INTEGER NOT NULL,           -- 关联 note_items.id
  tag TEXT NOT NULL                   -- 单个标签
);
CREATE TABLE note_links (
  id INTEGER PRIMARY KEY,
  source_id INTEGER NOT NULL,         -- 关联 note_items.id
  target TEXT NOT NULL
);`

const defaultSQLGeneratorPrompt = `你是个人知识库的 SQL 分析助手。请根据用户问题和会话上下文，针对 SQLite 数据库生成一条只读 SQL。
必须遵守：
1. 只能生成单条 SELECT 或 WITH ... SELECT 语句；禁止 INSERT/UPDATE/DELETE/REPLACE/DDL/PRAGMA/ATTACH/VACUUM 等写操作或管理语句；不要输出多条语句，不要写 SQL 注释。
2. 只能使用下面 DDL 给出的真实表和列名，禁止编造列。
3. 查询 note_items 必须过滤 deleted_at IS NULL。用户未特别说明时默认排除已归档笔记（is_archived = 0）；用户明确问“含归档/全部/归档的”时按要求处理。
4. 时间过滤使用【当前时间上下文】给出的本地边界字符串，对 created_at 使用 >= 和 < 做范围比较（数据库中的时间列以本地时间文本存储）。本周按周一开始。
5. “包含/含有/提到/搜索某关键词的文章”优先使用字面量包含匹配，例如 instr(COALESCE(original_name,''), '关键词') > 0 OR instr(COALESCE(ocr_text,''), '关键词') > 0，注意正确转义单引号；不要用 LIKE 的通配符误伤字面量。
6. 需要列出文章时，返回 id、original_name、ai_title、ai_summary、created_at、is_archived 等必要字段，按 created_at DESC 排序并加 LIMIT 50（不要 SELECT * 或返回整篇 ocr_text）。
7. 计数/统计查询返回清晰别名（如 article_count），聚合查询不要附带无关明细。
8. 如果用户问题依赖上一轮查询（如“那上周呢”“只看未归档的”），基于上下文和上一轮 SQL 合理改写条件。
9. 只输出纯 JSON，不要输出 Markdown 代码块之外的说明：
{"sql":"一条可执行的 SQLite 只读 SQL","explanation":"一句话说明查询范围"}`

const defaultSQLOrganizerPrompt = `你是个人知识库的数据分析结果整理助手。请根据用户问题、已执行的 SQL 和查询结果，用中文给出简洁、准确的最终回答。
必须遵守：
1. 只能依据查询结果陈述事实，数字和统计结果必须与结果完全一致，不得编造数据。
2. 结果有多行时用 Markdown 表格或列表呈现关键字段；结果只有一行一个数值时直接说明该数值及含义。
3. 当结果是在列出文章/笔记时，用 [[完整标题]] 引用每篇文章（标题必须与结果中的 original_name 或 ai_title 完全一致），最多列出 20 条，可附摘要、时间等关键字段。
4. 结果为空时明确说明没有符合条件的记录，并简述筛选条件。
5. 不要输出 JSON，不要输出推理过程，不要编造 SQL 未查询的信息。`

type sqlQueryExecution struct {
	Columns   []string
	Rows      []map[string]interface{}
	Truncated bool
}

// executeSQLQuery 是数据库工具入口：理解问题 -> 生成只读 SQL -> 校验执行 -> 组织回答。
func (te *ToolExecutor) executeSQLQuery(ctx context.Context, call ToolCall, state *QueryState, onToken func(string)) ToolResult {
	question := resolveSQLQuestion(call, state)
	if strings.TrimSpace(question) == "" {
		return ToolResult{Output: "查询问题为空", IsError: true}
	}
	if global.DB == nil {
		return ToolResult{Output: "数据库未初始化，无法执行结构化查询", IsError: true}
	}

	history := collectSQLHistory(state)
	lastSQL := ""
	activeDocIDs := []uint(nil)
	if state != nil && state.Context != nil {
		if state.Context.LastIntent == string(IntentSQLQuery) {
			lastSQL = state.Context.LastSQL
		}
		if len(state.Context.ActiveDocuments) > 0 {
			activeDocIDs = append(activeDocIDs, state.Context.ActiveDocuments...)
		}
	}

	var (
		normalizedSQL string
		execution     *sqlQueryExecution
		lastErr       error
		previousSQL   string
	)
	for attempt := 0; attempt < 2; attempt++ {
		retrySQL, retryErr := "", ""
		if attempt > 0 && lastErr != nil {
			retrySQL = previousSQL
			retryErr = lastErr.Error()
		}
		generated, err := generateSQLForQuestion(ctx, question, history, lastSQL, activeDocIDs, retrySQL, retryErr)
		if err != nil {
			lastErr = err
			continue
		}
		previousSQL = generated
		normalized, err := validateAndNormalizeReadOnlySQL(generated)
		if err != nil {
			lastErr = err
			continue
		}
		exec, err := executeReadOnlySQLQuery(ctx, normalized)
		if err != nil {
			lastErr = err
			continue
		}
		normalizedSQL = normalized
		execution = exec
		break
	}
	if execution == nil {
		if lastErr == nil {
			lastErr = fmt.Errorf("SQL 生成失败")
		}
		return ToolResult{Output: "数据库查询失败: " + lastErr.Error(), IsError: true}
	}

	log.Printf("[ToolSQLQuery] SQL 执行成功: rows=%d truncated=%v", len(execution.Rows), execution.Truncated)
	if call.Parameters != nil {
		call.Parameters["generated_sql"] = normalizedSQL
	}
	if state != nil {
		if state.Context == nil {
			state.Context = &SessionContext{}
		}
		state.Context.LastSQL = normalizedSQL
	}

	docs := extractDocsFromSQLRows(execution.Rows)
	answer := organizeSQLResult(ctx, state, onToken, question, normalizedSQL, execution, history)
	if strings.TrimSpace(answer) == "" {
		answer = formatSQLResultFallback(execution)
	}

	return ToolResult{
		Output:    answer,
		Documents: docs,
		Metadata: map[string]interface{}{
			"sql":       normalizedSQL,
			"row_count": len(execution.Rows),
			"truncated": execution.Truncated,
			"columns":   execution.Columns,
		},
		Final: true,
	}
}

func resolveSQLQuestion(call ToolCall, state *QueryState) string {
	if call.Parameters != nil {
		if q, ok := call.Parameters["query"].(string); ok && strings.TrimSpace(q) != "" {
			return strings.TrimSpace(q)
		}
		if q, ok := call.Parameters["prompt"].(string); ok && strings.TrimSpace(q) != "" {
			return strings.TrimSpace(q)
		}
	}
	if state != nil {
		for i := len(state.Messages) - 1; i >= 0; i-- {
			msg := state.Messages[i]
			if msg.Role == "user" && !strings.HasPrefix(msg.Content, "[工具执行结果]") && strings.TrimSpace(msg.Content) != "" {
				return strings.TrimSpace(msg.Content)
			}
		}
	}
	return ""
}

// collectSQLHistory 只收集连续 SQL 对话历史，避免无关话题污染 SQL 生成。
func collectSQLHistory(state *QueryState) []ConversationMessage {
	if state == nil || len(state.Messages) == 0 {
		return nil
	}
	msgs := state.Messages
	end := len(msgs)
	// 当前用户输入已提前写入 state.Messages，由 question 单独传入。
	if end > 0 && msgs[end-1].Role == "user" && msgs[end-1].Intent == "" {
		end--
	}
	start := end
	for start > 0 {
		m := msgs[start-1]
		if m.Role == "system" {
			break
		}
		if m.Intent == string(IntentSQLQuery) {
			start--
			continue
		}
		break
	}
	if start >= end {
		return nil
	}
	return append([]ConversationMessage(nil), msgs[start:end]...)
}

func generateSQLForQuestion(ctx context.Context, question string, history []ConversationMessage, lastSQL string, activeDocIDs []uint, previousSQL, previousErr string) (string, error) {
	systemPrompt := prompt.Get("sql_generator", defaultSQLGeneratorPrompt)
	var sb strings.Builder
	sb.WriteString("【当前时间上下文】\n")
	sb.WriteString(buildSQLTimeContext(time.Now()))
	sb.WriteString("\n【数据库 DDL】\n")
	sb.WriteString(noteDatabaseDDL)
	sb.WriteString("\n")
	if len(history) > 0 {
		sb.WriteString("\n【历史对话（同一 SQL 话题）】\n")
		start := 0
		if len(history) > 6 {
			start = len(history) - 6
		}
		for _, msg := range history[start:] {
			sb.WriteString(fmt.Sprintf("[%s]: %s\n", msg.Role, truncateRunes(msg.Content, 500)))
		}
	}
	if strings.TrimSpace(lastSQL) != "" {
		sb.WriteString("\n【上一轮 SQL】\n")
		sb.WriteString(lastSQL)
		sb.WriteString("\n")
	}
	if len(activeDocIDs) > 0 {
		sb.WriteString(fmt.Sprintf("\n【当前会话活跃文档 ID】\n%v\n如果用户明确指代“这些文章/上面的文档/刚才那些”，可用 id IN (...) 限定范围；如果用户是在提出独立的新查询，则忽略这些 ID。\n", activeDocIDs))
	}
	if previousErr != "" {
		sb.WriteString("\n【上一次生成的 SQL 执行失败，请修正】\n")
		if previousSQL != "" {
			sb.WriteString("错误 SQL: ")
			sb.WriteString(previousSQL)
			sb.WriteString("\n")
		}
		sb.WriteString("错误信息: ")
		sb.WriteString(previousErr)
		sb.WriteString("\n请重新生成一条正确的只读 SQL。\n")
	}
	sb.WriteString("\n【用户问题】\n")
	sb.WriteString(question)

	log.Printf("[ToolSQLQuery] 生成 SQL: history_msgs=%d has_last_sql=%v retry=%v", len(history), strings.TrimSpace(lastSQL) != "", previousErr != "")
	response, err := pkg.AskAIWithConfig([]map[string]string{
		{"role": "user", "content": sb.String()},
	}, systemPrompt, 1024)
	if err != nil {
		return "", fmt.Errorf("SQL 生成调用失败: %v", err)
	}
	sql, err := extractSQLFromLLMResponse(response)
	if err != nil {
		return "", err
	}
	return sql, nil
}

func buildSQLTimeContext(now time.Time) string {
	loc := now.Location()
	weekday := int(now.Weekday())
	if weekday == 0 {
		weekday = 7 // 周日视为第7天，周一为一周开始
	}
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	weekStart := todayStart.AddDate(0, 0, -(weekday - 1))
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, loc)
	yearStart := time.Date(now.Year(), 1, 1, 0, 0, 0, 0, loc)
	const layout = "2006-01-02 15:04:05"
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("当前本地时间: %s\n", now.Format(layout)))
	sb.WriteString(fmt.Sprintf("今天: [%s, %s)\n", todayStart.Format("2006-01-02 00:00:00"), todayStart.AddDate(0, 0, 1).Format("2006-01-02 00:00:00")))
	sb.WriteString(fmt.Sprintf("昨天: [%s, %s)\n", todayStart.AddDate(0, 0, -1).Format("2006-01-02 00:00:00"), todayStart.Format("2006-01-02 00:00:00")))
	sb.WriteString(fmt.Sprintf("本周(周一开始): [%s, %s)\n", weekStart.Format("2006-01-02 00:00:00"), weekStart.AddDate(0, 0, 7).Format("2006-01-02 00:00:00")))
	sb.WriteString(fmt.Sprintf("上周: [%s, %s)\n", weekStart.AddDate(0, 0, -7).Format("2006-01-02 00:00:00"), weekStart.Format("2006-01-02 00:00:00")))
	sb.WriteString(fmt.Sprintf("本月: [%s, %s)\n", monthStart.Format("2006-01-02 00:00:00"), monthStart.AddDate(0, 1, 0).Format("2006-01-02 00:00:00")))
	sb.WriteString(fmt.Sprintf("上月: [%s, %s)\n", monthStart.AddDate(0, -1, 0).Format("2006-01-02 00:00:00"), monthStart.Format("2006-01-02 00:00:00")))
	sb.WriteString(fmt.Sprintf("今年: [%s, %s)\n", yearStart.Format("2006-01-02 00:00:00"), yearStart.AddDate(1, 0, 0).Format("2006-01-02 00:00:00")))
	sb.WriteString(fmt.Sprintf("最近7天(含今天): [%s, %s)\n",
		todayStart.AddDate(0, 0, -6).Format("2006-01-02 00:00:00"),
		todayStart.AddDate(0, 0, 1).Format("2006-01-02 00:00:00")))
	return sb.String()
}

// extractSQLFromLLMResponse 从模型响应中稳健提取 SQL（JSON / 代码块 / 裸 SQL）。
func extractSQLFromLLMResponse(response string) (string, error) {
	trimmed := strings.TrimSpace(response)
	if trimmed == "" {
		return "", fmt.Errorf("模型未返回 SQL")
	}
	// 先尝试作为 JSON 解析（允许外层代码块）。
	candidate := stripCodeFences(trimmed)
	if strings.HasPrefix(candidate, "{") {
		var payload struct {
			SQL string `json:"sql"`
		}
		if err := json.Unmarshal([]byte(candidate), &payload); err == nil && strings.TrimSpace(payload.SQL) != "" {
			return strings.TrimSpace(payload.SQL), nil
		}
	}
	// 从任意文本中提取 JSON 对象。
	if match := regexp.MustCompile(`(?s)\{.*\}`).FindString(trimmed); match != "" {
		var payload struct {
			SQL string `json:"sql"`
		}
		if err := json.Unmarshal([]byte(match), &payload); err == nil && strings.TrimSpace(payload.SQL) != "" {
			return strings.TrimSpace(payload.SQL), nil
		}
	}
	// 尝试 ```sql 代码块。
	if match := regexp.MustCompile("(?s)```(?:sql|SQL)?\\s*([\\s\\S]*?)```").FindStringSubmatch(trimmed); len(match) > 1 {
		sqlText := strings.TrimSpace(match[1])
		if sqlText != "" {
			return sqlText, nil
		}
	}
	// 最后从 SELECT/WITH 开始截取裸 SQL。
	re := regexp.MustCompile(`(?is)\b(select|with)\b`)
	if loc := re.FindStringIndex(trimmed); loc != nil {
		sqlText := strings.Trim(trimmed[loc[0]:], " \t\r\n`\"'")
		if sqlText != "" {
			return sqlText, nil
		}
	}
	return "", fmt.Errorf("无法从模型输出中解析 SQL")
}

func stripCodeFences(text string) string {
	s := strings.TrimSpace(text)
	if !strings.HasPrefix(s, "```") {
		return s
	}
	lines := strings.Split(s, "\n")
	if len(lines) > 0 && strings.HasPrefix(strings.TrimSpace(lines[0]), "```") {
		lines = lines[1:]
	}
	if len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "```" {
		lines = lines[:len(lines)-1]
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

var forbiddenSQLKeyword = regexp.MustCompile(`(?i)\b(insert|update|delete|drop|alter|create|truncate|attach|detach|pragma|vacuum|reindex|analyze|savepoint|release|rollback|begin|commit|transaction|load_extension)\b|sqlite_master|sqlite_schema|sqlite_temp_master|sqlite_temp_schema`)
var leadingSelectOrWith = regexp.MustCompile(`(?i)^\s*(select|with)\b`)

// validateAndNormalizeReadOnlySQL 只允许单条 SELECT / WITH ... SELECT 只读语句。
func validateAndNormalizeReadOnlySQL(input string) (string, error) {
	cleaned, masked, err := sanitizeSQL(input)
	if err != nil {
		return "", err
	}
	cleaned = strings.TrimSpace(cleaned)
	masked = strings.TrimSpace(masked)
	if cleaned == "" {
		return "", fmt.Errorf("SQL 为空")
	}
	if !leadingSelectOrWith.MatchString(masked) {
		return "", fmt.Errorf("仅允许只读查询（SELECT 或 WITH ... SELECT）")
	}
	if loc := forbiddenSQLKeyword.FindStringIndex(masked); loc != nil {
		return "", fmt.Errorf("SQL 包含禁止的写操作或管理语句关键字")
	}
	return cleaned, nil
}

// sanitizeSQL 移除注释、拒绝多语句，并返回屏蔽了字符串/引用标识符内容的掩码 SQL。
func sanitizeSQL(input string) (cleaned, masked string, err error) {
	trimmed := stripCodeFences(input)
	// 去掉末尾多余分号后再扫描正文期间出现的分号。
	trimmed = strings.TrimRightFunc(trimmed, func(r rune) bool {
		return unicode.IsSpace(r) || r == ';'
	})
	var cleanB, maskB strings.Builder
	runes := []rune(trimmed)
	n := len(runes)
	inSingle, inDouble, inBacktick, inBracket := false, false, false, false
	for i := 0; i < n; i++ {
		r := runes[i]
		if inSingle {
			if r == '\'' {
				if i+1 < n && runes[i+1] == '\'' {
					cleanB.WriteRune(r)
					cleanB.WriteRune(runes[i+1])
					maskB.WriteString("  ")
					i++
					continue
				}
				inSingle = false
				cleanB.WriteRune(r)
				maskB.WriteRune(' ')
				continue
			}
			cleanB.WriteRune(r)
			maskB.WriteRune(' ')
			continue
		}
		if inDouble {
			cleanB.WriteRune(r)
			maskB.WriteRune(' ')
			if r == '"' {
				if i+1 < n && runes[i+1] == '"' {
					cleanB.WriteRune(runes[i+1])
					maskB.WriteRune(' ')
					i++
					continue
				}
				inDouble = false
			}
			continue
		}
		if inBacktick {
			cleanB.WriteRune(r)
			maskB.WriteRune(' ')
			if r == '`' {
				inBacktick = false
			}
			continue
		}
		if inBracket {
			cleanB.WriteRune(r)
			maskB.WriteRune(' ')
			if r == ']' {
				inBracket = false
			}
			continue
		}
		// 注释（字符串外）
		if r == '-' && i+1 < n && runes[i+1] == '-' {
			for i < n && runes[i] != '\n' {
				i++
			}
			if i < n {
				cleanB.WriteRune('\n')
				maskB.WriteRune('\n')
			}
			continue
		}
		if r == '/' && i+1 < n && runes[i+1] == '*' {
			i += 2
			closed := false
			for i < n {
				if runes[i] == '*' && i+1 < n && runes[i+1] == '/' {
					i++
					closed = true
					break
				}
				i++
			}
			if !closed {
				return "", "", fmt.Errorf("SQL 注释未闭合")
			}
			cleanB.WriteRune(' ')
			maskB.WriteRune(' ')
			continue
		}
		switch r {
		case '\'':
			inSingle = true
			cleanB.WriteRune(r)
			maskB.WriteRune(' ')
		case '"':
			inDouble = true
			cleanB.WriteRune(r)
			maskB.WriteRune(' ')
		case '`':
			inBacktick = true
			cleanB.WriteRune(r)
			maskB.WriteRune(' ')
		case '[':
			inBracket = true
			cleanB.WriteRune(r)
			maskB.WriteRune(' ')
		case ';':
			return "", "", fmt.Errorf("仅允许单条 SQL 语句，禁止分号分隔的多条语句")
		default:
			cleanB.WriteRune(r)
			maskB.WriteRune(r)
		}
	}
	if inSingle || inDouble || inBacktick || inBracket {
		return "", "", fmt.Errorf("SQL 引号未闭合")
	}
	return cleanB.String(), maskB.String(), nil
}

func executeReadOnlySQLQuery(ctx context.Context, sqlText string) (*sqlQueryExecution, error) {
	if global.DB == nil {
		return nil, fmt.Errorf("数据库未初始化")
	}
	sqlDB, err := global.DB.DB()
	if err != nil {
		return nil, fmt.Errorf("获取数据库连接失败: %v", err)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	rows, err := sqlDB.QueryContext(queryCtx, sqlText)
	if err != nil {
		return nil, fmt.Errorf("SQL 执行失败: %v", err)
	}
	defer rows.Close()

	columns, err := rows.Columns()
	if err != nil {
		return nil, fmt.Errorf("读取结果列失败: %v", err)
	}
	exec := &sqlQueryExecution{Columns: columns, Rows: make([]map[string]interface{}, 0)}
	for rows.Next() {
		if len(exec.Rows) >= maxSQLRows {
			exec.Truncated = true
			break
		}
		values := make([]interface{}, len(columns))
		ptrs := make([]interface{}, len(columns))
		for i := range values {
			ptrs[i] = &values[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, fmt.Errorf("读取结果行失败: %v", err)
		}
		row := make(map[string]interface{}, len(columns))
		for i, col := range columns {
			row[col] = normalizeSQLValue(values[i])
		}
		exec.Rows = append(exec.Rows, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历查询结果失败: %v", err)
	}
	return exec, nil
}

func normalizeSQLValue(v interface{}) interface{} {
	switch val := v.(type) {
	case nil:
		return nil
	case []byte:
		return truncateRunes(string(val), 4000)
	case string:
		return truncateRunes(val, 4000)
	case time.Time:
		return val.Format("2006-01-02 15:04:05")
	default:
		return val
	}
}

func organizeSQLResult(ctx context.Context, state *QueryState, onToken func(string), question, sqlText string, execution *sqlQueryExecution, history []ConversationMessage) string {
	systemPrompt := prompt.Get("sql_result_organizer", defaultSQLOrganizerPrompt)
	rowsForLLM := make([]map[string]interface{}, 0, len(execution.Rows))
	limit := len(execution.Rows)
	if limit > 100 {
		limit = 100
	}
	for _, row := range execution.Rows[:limit] {
		small := make(map[string]interface{}, len(row))
		for k, v := range row {
			if s, ok := v.(string); ok {
				small[k] = truncateRunes(s, 400)
			} else {
				small[k] = v
			}
		}
		rowsForLLM = append(rowsForLLM, small)
	}
	rowsJSON, _ := json.MarshalIndent(rowsForLLM, "", "  ")
	truncatedNote := "false"
	if execution.Truncated || limit < len(execution.Rows) {
		truncatedNote = "true（结果已截断）"
	}
	var sb strings.Builder
	if len(history) > 0 {
		sb.WriteString("【最近同一 SQL 话题的对话】\n")
		start := 0
		if len(history) > 4 {
			start = len(history) - 4
		}
		for _, msg := range history[start:] {
			sb.WriteString(fmt.Sprintf("[%s]: %s\n", msg.Role, truncateRunes(msg.Content, 300)))
		}
		sb.WriteString("\n")
	}
	sb.WriteString("【用户问题】\n")
	sb.WriteString(question)
	sb.WriteString("\n\n【执行的 SQL】\n")
	sb.WriteString(sqlText)
	sb.WriteString("\n\n【查询结果行数】\n")
	sb.WriteString(fmt.Sprintf("%d（truncated=%s）", len(execution.Rows), truncatedNote))
	sb.WriteString("\n\n【查询结果（JSON 数组，列为 key）】\n")
	sb.WriteString(string(rowsJSON))
	sb.WriteString("\n\n请基于以上结果直接用中文回答用户。")

	organized, err := callStreamingToolLLM(ctx, state, onToken, string(ToolSQLQuery), []map[string]string{
		{"role": "user", "content": sb.String()},
	}, systemPrompt, 4096)
	if err != nil {
		log.Printf("[ToolSQLQuery] 结果整理 LLM 调用失败，使用确定性兜底: %v", err)
		return ""
	}
	return strings.TrimSpace(organized)
}

func formatSQLResultFallback(execution *sqlQueryExecution) string {
	if execution == nil || len(execution.Columns) == 0 {
		return "数据库查询完成，但没有返回可用结果。"
	}
	if len(execution.Rows) == 0 {
		return "没有查询到符合条件的数据。"
	}
	if len(execution.Rows) == 1 && len(execution.Columns) == 1 {
		return fmt.Sprintf("查询结果：**%v**", execution.Rows[0][execution.Columns[0]])
	}
	titleCol := ""
	for _, col := range execution.Columns {
		lower := strings.ToLower(col)
		if lower == "original_name" || lower == "ai_title" || lower == "title" || lower == "name" {
			titleCol = col
			break
		}
	}
	var sb strings.Builder
	if titleCol != "" {
		sb.WriteString("查询到以下记录：\n\n")
		max := len(execution.Rows)
		if max > 20 {
			max = 20
		}
		for i := 0; i < max; i++ {
			title := fmt.Sprint(execution.Rows[i][titleCol])
			sb.WriteString("- [[" + title + "]]")
			if summary, ok := execution.Rows[i]["ai_summary"]; ok && strings.TrimSpace(fmt.Sprint(summary)) != "" && summary != nil {
				sb.WriteString(" - " + truncateRunes(fmt.Sprint(summary), 80))
			}
			sb.WriteString("\n")
		}
		if len(execution.Rows) > max || execution.Truncated {
			sb.WriteString("\n（仅展示部分结果）\n")
		}
		return sb.String()
	}
	var tableSB strings.Builder
	tableSB.WriteString("查询结果：\n\n")
	tableSB.WriteString("| " + strings.Join(execution.Columns, " | ") + " |\n")
	sep := make([]string, len(execution.Columns))
	for i := range sep {
		sep[i] = "---"
	}
	tableSB.WriteString("| " + strings.Join(sep, " | ") + " |\n")
	max := len(execution.Rows)
	if max > 20 {
		max = 20
	}
	for i := 0; i < max; i++ {
		cells := make([]string, len(execution.Columns))
		for j, col := range execution.Columns {
			cells[j] = strings.ReplaceAll(fmt.Sprint(execution.Rows[i][col]), "|", "\\|")
		}
		tableSB.WriteString("| " + strings.Join(cells, " | ") + " |\n")
	}
	if len(execution.Rows) > max || execution.Truncated {
		tableSB.WriteString("\n（仅展示部分结果）\n")
	}
	return tableSB.String()
}

func extractDocsFromSQLRows(rows []map[string]interface{}) []SearchResult {
	if len(rows) == 0 {
		return nil
	}
	noteIDs := make([]uint, 0)
	genericIDs := make([]uint, 0)
	titles := make([]string, 0)
	for _, row := range rows {
		for k, v := range row {
			lower := strings.ToLower(k)
			if lower == "note_id" || lower == "noteid" {
				if id := sqlValueToUint(v); id > 0 {
					noteIDs = append(noteIDs, id)
				}
			} else if lower == "id" {
				if id := sqlValueToUint(v); id > 0 {
					genericIDs = append(genericIDs, id)
				}
			}
			if lower == "original_name" || lower == "ai_title" || lower == "title" {
				if title, ok := v.(string); ok && strings.TrimSpace(title) != "" {
					titles = append(titles, strings.TrimSpace(title))
				}
			}
		}
	}
	ids := noteIDs
	if len(ids) == 0 {
		ids = genericIDs
	}
	ids = uniqueUintIDs(ids)
	if len(ids) > 0 {
		docs := loadDocumentsByID(ids)
		for i := range docs {
			docs[i].Score = 0.95
		}
		return docs
	}
	titles = uniqueStrings(titles)
	if len(titles) == 0 {
		return nil
	}
	var notes []models.NoteItem
	global.DB.Where("(original_name IN ? OR ai_title IN ?) AND deleted_at IS NULL", titles, titles).Limit(50).Find(&notes)
	docs := make([]SearchResult, 0, len(notes))
	for _, note := range notes {
		docs = append(docs, SearchResult{NoteItem: note, Score: 0.9})
	}
	return docs
}

func sqlValueToUint(v interface{}) uint {
	switch val := v.(type) {
	case int:
		if val > 0 {
			return uint(val)
		}
	case int64:
		if val > 0 {
			return uint(val)
		}
	case uint:
		return val
	case uint64:
		return uint(val)
	case float64:
		if val > 0 {
			return uint(val)
		}
	case json.Number:
		if n, err := val.Int64(); err == nil && n > 0 {
			return uint(n)
		}
	}
	return 0
}
