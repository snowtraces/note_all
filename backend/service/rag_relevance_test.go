package service

import (
	"strings"
	"testing"
	"time"

	"note_all_backend/global"
	"note_all_backend/models"
)

// TestLiteralFallbackUsesWholePhraseNotGenericSegment 复现
// “提示词写作技巧”被拆出通用二字词“提示”，导致图片提示词、公众号起号、
// A 股“风险提示”等弱相关文档被当成强命中的问题。
func TestLiteralFallbackUsesWholePhraseNotGenericSegment(t *testing.T) {
	db := setupTestDB(t)
	oldDB := global.DB
	global.DB = db
	defer func() { global.DB = oldDB }()

	now := time.Now()
	noiseImage := models.NoteItem{
		OriginalName: "AI图像生成提示词宝库：从精准控制到创意风格的全场景指南",
		StorageID:    "lit_noise_image",
		AiTitle:      "AI提示词结构化创作",
		AiTags:       "AI图像生成,提示词工程,结构化提示词",
		AiSummary:    "用分镜和硬锁控制图像生成",
		OcrText:      "这是一篇讲绘画构图和灯光控制的文章。",
		Status:       "analyzed",
		UpdatedAt:    now,
	}
	noiseWechat := models.NoteItem{
		OriginalName: "公众号新号从0到1起号保姆级全阶教程（附SOP、提示词与封面心法）",
		StorageID:    "lit_noise_wechat",
		AiTitle:      "公众号起号系统工程",
		AiTags:       "公众号起号,内容运营,提示词",
		AiSummary:    "一套账号运营方法论",
		OcrText:      "账号定位、对标和流量主运营。",
		Status:       "analyzed",
		UpdatedAt:    now,
	}
	noiseStock := models.NoteItem{
		OriginalName: "东财要闻_2026-05-19",
		StorageID:    "lit_noise_stock",
		AiTitle:      "A股投资策略报告",
		AiTags:       "A股,投资策略,风险提示",
		AiSummary:    "市场有风险，投资需谨慎",
		OcrText:      "风险提示：本文不构成投资建议。",
		Status:       "analyzed",
		UpdatedAt:    now,
	}
	target := models.NoteItem{
		OriginalName: "新增文档",
		StorageID:    "lit_target",
		AiTitle:      "提示词写作技巧：代入角色让AI说人话",
		AiTags:       "提示词,角色扮演,AI沟通",
		AiSummary:    "通过角色代入写出清晰提示词",
		OcrText:      "提示词写作技巧的核心是设定具体角色和解释目标。",
		Status:       "analyzed",
		UpdatedAt:    now.Add(-2 * time.Hour),
	}
	for i := range []*models.NoteItem{&noiseImage, &noiseWechat, &noiseStock, &target} {
		item := []*models.NoteItem{&noiseImage, &noiseWechat, &noiseStock, &target}[i]
		if err := db.Create(item).Error; err != nil {
			t.Fatalf("创建测试笔记失败: %v", err)
		}
	}

	scores := make(map[uint]float32)
	applyLiteralSearchFallback([]string{"提示词写作技巧"}, false, scores)

	if len(scores) != 1 {
		t.Fatalf("只应命中完整短语所在文档，实际命中 %d 篇: %v", len(scores), scores)
	}
	if _, ok := scores[target.ID]; !ok {
		t.Fatalf("应命中完整短语文档 %d，实际: %v", target.ID, scores)
	}
	for _, noise := range []models.NoteItem{noiseImage, noiseWechat, noiseStock} {
		if score, ok := scores[noise.ID]; ok {
			t.Fatalf("通用片段“提示”不应命中弱相关文档 %q，score=%v", noise.OriginalName, score)
		}
	}
}

func TestSelectRankedUniqueResultsDropsNearDuplicateDocuments(t *testing.T) {
	base := strings.Repeat("提示词写作技巧的核心是明确角色、目标、约束和输出格式。", 30)
	docs := []SearchResult{
		{NoteItem: models.NoteItem{ID: 1, OriginalName: "AI提示词万能公式", OcrText: base}, Score: 0.95},
		{NoteItem: models.NoteItem{ID: 2, OriginalName: "新增文档", OcrText: base + "。"}, Score: 0.90},
		{NoteItem: models.NoteItem{ID: 3, OriginalName: "公众号运营手册", OcrText: strings.Repeat("公众号账号定位、封面设计和流量主运营。", 30)}, Score: 0.85},
	}

	got := selectRankedUniqueResults(docs, 4)
	if len(got) != 2 {
		t.Fatalf("近重复文档应合并，期望 2 篇，实际 %d 篇: %v", len(got), extractResultIDs(got))
	}
	if got[0].ID != 1 || got[1].ID != 3 {
		t.Fatalf("应保留更高分的原文并跳过近重复文档，实际 IDs=%v", extractResultIDs(got))
	}
}

func TestBuildCitedReferencesOnlyReturnsInlineCitedDocuments(t *testing.T) {
	docs := []SearchResult{
		{NoteItem: models.NoteItem{ID: 1, OriginalName: "提示词角色代入法", AiTitle: "角色扮演降维解释", AiSummary: "摘要一"}, Score: 0.9},
		{NoteItem: models.NoteItem{ID: 2, OriginalName: "AI图像生成提示词宝库", AiTitle: "结构化绘图提示词", AiSummary: "摘要二"}, Score: 0.8},
		{NoteItem: models.NoteItem{ID: 3, OriginalName: "公众号起号教程", AiTitle: "公众号运营", AiSummary: "摘要三"}, Score: 0.7},
	}

	refs := buildCitedReferences("先看 [[提示词角色代入法]] 的说明，再看 [[结构化绘图提示词]]。", docs)
	if len(refs) != 2 {
		t.Fatalf("只应返回回答中实际引用的 2 篇文档，实际 %d 篇: %+v", len(refs), refs)
	}
	if refs[0].DocumentID != 1 || refs[1].DocumentID != 2 {
		t.Fatalf("引用文档 ID 不符: %+v", refs)
	}

	// 模型有时使用《标题简称》而非标准 [[完整标题]]，应能匹配到对应候选文档，
	// 同时不能把未被提及的第三篇文档也塞进引用列表。
	refs = buildCitedReferences("来自笔记《提示词角色代入法》和《结构化绘图提示》，第三篇没有用到。", docs)
	if len(refs) != 2 || refs[0].DocumentID != 1 || refs[1].DocumentID != 2 {
		t.Fatalf("《》简称引用应只映射到实际提及的候选文档，实际: %+v", refs)
	}

	empty := buildCitedReferences("这段回答没有使用任何知识库引用。", docs)
	if len(empty) != 0 {
		t.Fatalf("没有内联引用时不应伪造引用列表，实际: %+v", empty)
	}

	plain := []SearchResult{{
		NoteItem: models.NoteItem{ID: 9, OriginalName: "FFmpeg 实战技巧：视频截取与音轨选择"},
		Score:    0.9,
	}}
	plainRefs := buildCitedReferences("可以参考 FFmpeg 实战技巧：视频截取与音轨选择 里的音轨命令。", plain)
	if len(plainRefs) != 1 || plainRefs[0].DocumentID != 9 {
		t.Fatalf("回答直接写出完整标题时也应识别为引用，实际: %+v", plainRefs)
	}
}

func TestStreamingTokenGateHidesToolActionButStreamsNormalAnswer(t *testing.T) {
	var emitted strings.Builder
	normal := newStreamingTokenGate(func(delta string) { emitted.WriteString(delta) })
	for _, part := range []string{"# 标题", "\n正文", "继续"} {
		normal.Write(part)
	}
	normal.Flush()
	if emitted.String() != "# 标题\n正文继续" {
		t.Fatalf("正常回答应逐段原样输出，实际 %q", emitted.String())
	}

	var blockedOut strings.Builder
	blocked := newStreamingTokenGate(func(delta string) { blockedOut.WriteString(delta) })
	for _, part := range []string{"Action", ": search", "({\"query\":\"x\"})"} {
		blocked.Write(part)
	}
	blocked.Flush()
	if blockedOut.Len() != 0 {
		t.Fatalf("工具调用协议文本不应泄露给用户，实际 %q", blockedOut.String())
	}

	var preambleOut strings.Builder
	preamble := newStreamingTokenGate(func(delta string) { preambleOut.WriteString(delta) })
	for _, part := range []string{"好的，我先查一下。\n", "Act", "ion: search({\"query\":\"x\"})"} {
		preamble.Write(part)
	}
	preamble.Flush()
	if strings.Contains(strings.ToLower(preambleOut.String()), "action:") || strings.Contains(preambleOut.String(), "search(") {
		t.Fatalf("正文后出现的 ReAct 协议片段也必须被拦截，实际 %q", preambleOut.String())
	}
}

func TestVectorAcceptanceThresholdDoesNotRejectNaturalChineseTopic(t *testing.T) {
	if got := vectorAcceptanceThreshold("提示词写作技巧"); got != 0.78 {
		t.Fatalf("7 字自然语言主题词不应使用短实体严格阈值，got=%.2f", got)
	}
	if got := vectorAcceptanceThreshold("Go"); got != 0.84 {
		t.Fatalf("短英文实体 Go 应保持严格阈值，got=%.2f", got)
	}
	if got := vectorAcceptanceThreshold("图工程"); got != 0.84 {
		t.Fatalf("3 字短实体应保持严格阈值，got=%.2f", got)
	}
}
