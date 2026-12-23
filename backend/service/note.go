package service

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"note_all_backend/global"
	"note_all_backend/models"
	"note_all_backend/pkg"
	"note_all_backend/pkg/processor"

	"gorm.io/gorm/clause"
)

// syncTags 将逗号分隔的标签字符串同步写入 note_tags 关联表（先清后写）
func syncTags(nID uint, tags string) {
	global.DB.Where("note_id = ?", nID).Delete(&models.NoteTag{})
	if tags == "" || tags == "ai-fail" {
		return
	}
	var tagRecords []models.NoteTag
	for _, t := range strings.Split(tags, ",") {
		t = strings.TrimSpace(t)
		if t != "" {
			tagRecords = append(tagRecords, models.NoteTag{NoteID: nID, Tag: t})
		}
	}
	if len(tagRecords) > 0 {
		global.DB.Clauses(clause.OnConflict{DoNothing: true}).Create(&tagRecords)
	}
}

var linkRegex = regexp.MustCompile(`\[\[([^\]|]+)(\|[^\]]+)?\]\]`)

// syncLinks 提取并同步 Markdown 内部双向链接 [[NoteName]]
func syncLinks(nID uint, text string) {
	global.DB.Where("source_id = ?", nID).Delete(&models.NoteLink{})
	if text == "" {
		return
	}
	matches := linkRegex.FindAllStringSubmatch(text, -1)

	targetSet := make(map[string]bool)
	var linkRecords []models.NoteLink
	for _, match := range matches {
		if len(match) > 1 {
			target := strings.TrimSpace(match[1])
			if target != "" && !targetSet[target] {
				linkRecords = append(linkRecords, models.NoteLink{
					SourceID: nID,
					Target:   target,
				})
				targetSet[target] = true
			}
		}
	}
	if len(linkRecords) > 0 {
		global.DB.Clauses(clause.OnConflict{DoNothing: true}).Create(&linkRecords)
	}
}

func isTemporaryFile(filename string, mimeType string) bool {
	ext := strings.ToLower(filepath.Ext(filename))
	isPdf := ext == ".pdf" || mimeType == "application/pdf"
	isDocx := ext == ".docx" || mimeType == "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	textExtensions := map[string]bool{".txt": true, ".ini": true, ".yml": true, ".yaml": true, ".md": true, ".json": true, ".xml": true, ".html": true, ".csv": true}
	isText := textExtensions[ext] || strings.HasPrefix(mimeType, "text/")
	return isPdf || isDocx || isText
}

// extractContentFromStorage 根据文件类型提取文本内容，必要时清理临时文件
func extractContentFromStorage(note *models.NoteItem) (markdownText, title, summary, tags string, err error) {
	ext := strings.ToLower(filepath.Ext(note.OriginalName))
	isImage := strings.HasPrefix(note.FileType, "image/")
	isPdf := ext == ".pdf" || note.FileType == "application/pdf"
	isDocx := ext == ".docx" || note.FileType == "application/vnd.openxmlformats-officedocument.wordprocessingml.document"

	textExtensions := map[string]bool{".txt": true, ".ini": true, ".yml": true, ".yaml": true, ".md": true, ".json": true, ".xml": true, ".html": true, ".csv": true}
	isText := textExtensions[ext] || strings.HasPrefix(note.FileType, "text/")

	if !isImage && !isPdf && !isDocx && !isText {
		return "", "", "", "", nil
	}

	var fileBlob []byte
	if strings.HasPrefix(note.StorageID, ".tmp/") || strings.HasPrefix(note.StorageID, ".tmp\\") {
		fileBlob, err = os.ReadFile(note.StorageID)
		if err != nil {
			return "", "", "", "", fmt.Errorf("读取本地临时文件失败: %v", err)
		}
	} else {
		fileReader, err := global.Storage.Open(note.StorageID)
		if err != nil {
			return "", "", "", "", fmt.Errorf("无法触达存储获取源文件: %v", err)
		}
		fileBlob, err = io.ReadAll(fileReader)
		fileReader.Close()
		if err != nil {
			return "", "", "", "", fmt.Errorf("文件读取异常: %v", err)
		}
	}

	if isText {
		markdownText = string(fileBlob)
		if ext != ".txt" && ext != ".md" {
			lang := strings.TrimPrefix(ext, ".")
			markdownText = fmt.Sprintf("```%s\n%s\n```", lang, markdownText)
		}
		log.Printf("[AI 作业] 纯文本读取成功, 记录ID %d", note.ID)
	} else if isDocx {
		docxText, err := pkg.ExtractTextFromDocx(fileBlob)
		if err == nil && strings.TrimSpace(docxText) != "" {
			markdownText = docxText
			log.Printf("[AI 作业] DOCX 文本提取成功, 记录ID %d", note.ID)
		} else {
			log.Printf("[AI 作业] DOCX 文本提取失败: %v, 记录ID %d", err, note.ID)
		}
	} else {
		ocrResult, err := pkg.ExtractTextFromImage(fileBlob, ext)
		if err == nil && strings.TrimSpace(ocrResult) != "" && len(strings.TrimSpace(ocrResult)) > 5 {
			markdownText = ocrResult
			log.Printf("[AI 作业] OCR/PDF 解析成功, 记录ID %d", note.ID)
		} else if isImage {
			log.Printf("[AI 作业] OCR 无文字或失败 (err: %v)，尝试 VLM 视觉兜底, 记录ID %d", err, note.ID)
			desc, titleStr, summaryStr, tagsStr, vlmErr := pkg.DescribeImageVlm(fileBlob, note.FileType)
			if vlmErr == nil && desc != "" {
				markdownText = desc
				title = titleStr
				summary = summaryStr
				tags = tagsStr
				log.Printf("[AI 作业] VLM 视觉感知成功, 记录ID %d (Summary: %s)", note.ID, summary)
			} else {
				log.Printf("[AI 作业] VLM 识别亦失败: %v", vlmErr)
			}
		} else {
			log.Printf("[AI 作业] PDF 解析失败: %v, 记录ID %d", err, note.ID)
		}
	}

	if (isPdf || isDocx || isText) && strings.TrimSpace(markdownText) != "" {
		if strings.HasPrefix(note.StorageID, ".tmp/") || strings.HasPrefix(note.StorageID, ".tmp\\") {
			if err := os.Remove(note.StorageID); err != nil {
				log.Printf("[存储清理] 临时原文档删除失败: %v", err)
			}
		} else {
			if err := global.Storage.Delete(note.StorageID); err != nil {
				log.Printf("[存储清理] 临时原文档删除失败: %v", err)
			}
			global.DB.Where("storage_id = ?", note.StorageID).Delete(&models.FileMetadata{})
		}

		note.StorageID = fmt.Sprintf("text_%d", time.Now().UnixNano())
		note.FileType = "text/plain"
		global.DB.Model(&models.NoteItem{}).Where("id = ?", note.ID).Updates(map[string]interface{}{
			"storage_id": note.StorageID,
			"file_type":  note.FileType,
		})
	}

	return markdownText, title, summary, tags, nil
}

var sniffWikiConceptsBackground = SniffWikiConceptsBackground

// performFullAnalysis 封装了 OCR -> VLM 兜底 -> LLM 提炼的全链路逻辑
func performFullAnalysis(nID uint, templateID uint) {
	log.Printf("[AI全链路作业] 开始为数据包 (ID:%d) 启动识别与提炼...\n", nID)

	var note models.NoteItem
	if err := global.DB.First(&note, nID).Error; err != nil {
		log.Printf("[AI 异常] 无法获取记录 %d: %v", nID, err)
		return
	}

	markdownText := note.OcrText
	title := ""
	summary := ""
	tags := ""

	// 1. 如果没有实质文本内容，尝试从原始文件提取（OCR -> VLM 或直接解析）
	if strings.TrimSpace(markdownText) == "" {
		mt, t, s, tg, err := extractContentFromStorage(&note)
		if err != nil {
			log.Printf("[AI 异常] %v", err)
			global.DB.Model(&models.NoteItem{}).Where("id = ?", nID).Update("status", "error")
			return
		}
		if mt != "" {
			markdownText = mt
		}
		if t != "" {
			title = t
		}
		if s != "" {
			summary = s
		}
		if tg != "" {
			tags = tg
		}
	}

	// 2. 如果 Summary 和 Tags 还没被 VLM 直接生成，则调用 LLM 进行提炼
	if summary == "" || tags == "" || tags == "ai-fail" {
		var targetTpl models.PromptTemplate
		if templateID > 0 {
			global.DB.First(&targetTpl, templateID)
		} else {
			targetTpl, _ = models.GetActiveTemplate(global.DB)
		}

		if strings.TrimSpace(markdownText) != "" {
			llmTitle, s, t, err := pkg.ExtractSummaryAndTags(markdownText, targetTpl.SystemPrompt)
			if err != nil {
				log.Printf("[AI 作业] LLM 提炼失败: %v", err)
				summary = markdownText // 原文兜底
				if len([]rune(summary)) > 60 {
					summary = string([]rune(summary)[:60]) + "..."
				}
				tags = "ai-fail"
			} else {
				title = llmTitle
				summary = s
				tags = t
			}
		} else {
			if summary == "" {
				summary = "暂无内容提取 (空文件或识别失败)"
			}
			if tags == "" {
				tags = "ai-fail"
			}
		}
	}

	if err := global.DB.Model(&models.NoteItem{}).Where("id = ?", nID).Updates(map[string]interface{}{
		"ocr_text":   markdownText,
		"ai_title":   title,
		"ai_summary": summary,
		"ai_tags":    tags,
		"status":     "analyzed",
	}).Error; err != nil {
		log.Printf("[AI 异常] 记录ID %d 分析结果写入失败: %v", nID, err)
		global.DB.Model(&models.NoteItem{}).Where("id = ?", nID).Update("status", "error")
		return
	}

	syncTags(nID, tags)
	syncLinks(nID, markdownText)

	// 全文分析是所有入库链路的统一出口：正文就绪后立即异步生成分片向量，
	// 确保后续 RAG 能参与向量召回，而不是只能靠全文兜底或字面匹配。
	go UpdateNoteChunks(nID)

	// 新增：触发知识编译嗅探器 (旁路架构，不阻塞主流程)
	sniffWikiConceptsBackground(nID)

	// SSE 通知前端数据变化
	global.SSEBus.Publish(global.SSERefresh)

	log.Printf("[AI全链路作业完成] 记录ID %d: 提取摘要 [%s]...", nID, summary)
}

// UploadAndCreateNote 处理复杂的文件落盘与 DB 生成主线逻辑
func UploadAndCreateNote(file *multipart.FileHeader) (*models.NoteItem, error) {
	f, err := file.Open()
	if err != nil {
		return nil, fmt.Errorf("无法读取原始文件流: %v", err)
	}
	defer f.Close()

	mimeType := file.Header.Get("Content-Type")
	return CreateNoteFromReader(file.Filename, mimeType, file.Size, f)
}

// CreateNoteFromReader 从任意 io.Reader 构造笔记并推入 AI 分析队列（供 MCP 推送等接口复用）
func CreateNoteFromReader(filename string, fileType string, size int64, r io.Reader) (*models.NoteItem, error) {
	isTemp := isTemporaryFile(filename, fileType)
	var storageID string
	var err error

	safeFilename := filepath.Base(filename)
	if safeFilename == "." || safeFilename == "/" || safeFilename == "\\" {
		safeFilename = "unnamed_file"
	}

	if isTemp {
		os.MkdirAll(".tmp", 0755)
		storageID = filepath.Join(".tmp", fmt.Sprintf("%d_%s", time.Now().UnixNano(), safeFilename))
		out, err := os.Create(storageID)
		if err != nil {
			return nil, fmt.Errorf("创建本地临时文件失败: %v", err)
		}
		_, err = io.Copy(out, r)
		out.Close()
		if err != nil {
			return nil, fmt.Errorf("写入本地临时文件失败: %v", err)
		}
	} else {
		// 1. 存入底层块系统 (snow_storage)
		secureName := fmt.Sprintf("%d_%s", time.Now().UnixNano(), safeFilename)
		storageID, err = global.Storage.Save(secureName, r)
		if err != nil {
			return nil, fmt.Errorf("底层存储失败: %v", err)
		}
	}

	// 2. 构建 DB 数据实体 (目前状态为 pending)
	note := models.NoteItem{
		OriginalName: filename,
		StorageID:    storageID,
		FileType:     fileType,
		FileSize:     size,
		Status:       "pending",
	}

	// 3. 落库
	if err := global.DB.Create(&note).Error; err != nil {
		return nil, fmt.Errorf("数据库元数据建立失败: %v", err)
	}

	// 4. 创建文件元数据记录（用于独立的文件查询）
	if !isTemp {
		fileMeta := models.FileMetadata{
			StorageID: storageID,
			MimeType:  fileType,
			FileSize:  size,
			FileName:  filename,
		}
		if err := global.DB.Create(&fileMeta).Error; err != nil {
			log.Printf("[CreateNoteFromReader] 创建文件元数据失败（不影响主流程）: %v", err)
		}
	}

	// 5. 将任务发送到后台队列进行阻塞排队处理
	nID := note.ID
	global.WorkerChan <- func() {
		performFullAnalysis(nID, 0)
	}

	return &note, nil
}

// CreateNoteFromText 直接以纯文本创建笔记，跳过 OCR，直接调用 LLM 提炼摘要与标签
// 如果传入的是单纯的可达 URL 链接，系统会自动尝试抓取正文并解析为 Markdown。
// providedName 为可选参数，来自浏览器插件提取的标题，优先使用。
func CreateNoteFromText(text string, providedName string) (*models.NoteItem, error) {
	text = strings.TrimSpace(text)

	// 长度校验：防止恶意或异常的超长标题（数据库字段限制 255 字符）
	originalName := providedName
	if len([]rune(originalName)) > 200 {
		originalName = string([]rune(originalName)[:200]) + "..."
	}

	isURLFetch := false
	originalUrl := ""
	pureContentLen := 0
	if processor.IsURL(text) {
		title, markdown, cLen, err := processor.FetchURLContent(text)
		if err == nil {
			if originalName == "" {
				originalName = title
			}
			originalUrl = text
			text = markdown
			pureContentLen = cLen
			isURLFetch = true
		} else {
			log.Printf("[URL解析告警] %s 提取失败，降级保存纯文本: %v", text, err)
		}
	}

	if originalName == "" {
		runes := []rune(text)
		switch {
		case len(runes) == 0:
			originalName = "新增文档"
		case len(runes) > 30:
			originalName = string(runes[:30]) + "..."
		default:
			originalName = string(runes)
		}
	}

	storageID := fmt.Sprintf("text_%d", time.Now().UnixNano())

	note := models.NoteItem{
		OriginalName: originalName,
		StorageID:    storageID,
		FileType:     "text/plain",
		FileSize:     int64(len(text)),
		OriginalUrl:  originalUrl,
		Status:       "pending",
	}

	if isURLFetch {
		note.FileType = "text/markdown"
	}

	if err := global.DB.Create(&note).Error; err != nil {
		return nil, fmt.Errorf("数据库元数据建立失败: %v", err)
	}

	nID := note.ID
	rawText := text
	isUrl := isURLFetch
	pureLen := pureContentLen
	rawUrl := originalUrl

	global.WorkerChan <- func() {
		prefix := "[新增文档作业]"
		if isUrl {
			prefix = "[URL剪藏作业]"
		}
		log.Printf("%s 开始为数据包 (ID:%d) 唤起 LLM 提炼...\n", prefix, nID)

		if isUrl && pureLen < 64 {
			log.Printf("%s 记录ID %d: 正文内容极少(%d)，跳过大模型，固定标签记录\n", prefix, nID, pureLen)

			u, err := url.Parse(rawUrl)
			domain := "未知域名"
			businessKey := "未知主键"
			if err == nil && u.Host != "" {
				domain = u.Host
				businessKey = u.Path
				if businessKey == "" {
					businessKey = "/"
				}
			}

			summary := "该网页提取到的核心正文过少，可能为图片/视频站点、单页应用或遭到了防火墙拦截。建议直接点击上方标题链接在浏览器中直达阅览。"
			tags := fmt.Sprintf("URL地址,%s,%s", domain, businessKey)

			if err := global.DB.Model(&models.NoteItem{}).Where("id = ?", nID).Updates(map[string]interface{}{
				"ocr_text":   rawText,
				"ai_title":   originalName,
				"ai_summary": summary,
				"ai_tags":    tags,
				"status":     "analyzed",
			}).Error; err != nil {
				log.Printf("[URL剪藏异常] 记录ID %d 短内容写入失败: %v", nID, err)
				global.DB.Model(&models.NoteItem{}).Where("id = ?", nID).Update("status", "error")
				return
			}
			syncTags(nID, tags)
			syncLinks(nID, rawText)

			go UpdateNoteChunks(nID)

			global.SSEBus.Publish(global.SSERefresh)
			return
		}

		// 为防止长网页超过大模型上限，截取前面部分给大模型看（只影响标签与摘要提炼）
		llmInput := rawText
		if isUrl && len([]rune(llmInput)) > 10000 {
			llmInput = string([]rune(llmInput)[:10000]) + "..."
		}

		activeTpl, _ := models.GetActiveTemplate(global.DB)
		title, summary, tags, err := pkg.ExtractSummaryAndTags(llmInput, activeTpl.SystemPrompt)
		if err != nil {
			log.Printf("[大模型提炼失败降级] 记录ID %d: %v", nID, err)
			title = ""
			summary = llmInput
			// 降级截断，避免 UI 把大长篇内容塞到列表 item 卡片上
			if len([]rune(summary)) > 60 {
				summary = string([]rune(summary)[:60]) + "..."
			}
			tags = "ai-fail"
		}

		if err := global.DB.Model(&models.NoteItem{}).Where("id = ?", nID).Updates(map[string]interface{}{
			"ai_title":   title,
			"ocr_text":   rawText, // DB 存入必须是原封不动的完整抓取全本与图片占位，便于 RAG
			"ai_summary": summary,
			"ai_tags":    tags,
			"status":     "analyzed",
		}).Error; err != nil {
			log.Printf("[URL剪藏异常] 记录ID %d 分析结果写入失败: %v", nID, err)
			global.DB.Model(&models.NoteItem{}).Where("id = ?", nID).Update("status", "error")
			return
		}

		syncTags(nID, tags)
		syncLinks(nID, rawText)

		// 新增：文本剪藏也需要触发知识编译嗅探器
		SniffWikiConceptsBackground(nID)

		// 更新分片向量索引
		go UpdateNoteChunks(nID)

		global.SSEBus.Publish(global.SSERefresh)

		log.Printf("%s 记录ID %d: 提取精简摘要 [%s]...", prefix, nID, summary)
	}

	return &note, nil
}

// UpdateNoteText 更新已有碎片的 OCR 文本，并触发后台重新提炼 LLM 摘要和标签任务
func UpdateNoteText(id string, text string, reanalyze bool) error {
	// 1. 先查询原笔记信息
	var note models.NoteItem
	if err := global.DB.First(&note, id).Error; err != nil {
		return fmt.Errorf("笔记不存在: %v", err)
	}

	// 2. 更新原文
	updates := map[string]interface{}{
		"ocr_text": text,
	}
	if reanalyze {
		updates["status"] = "pending"
	}
	if err := global.DB.Model(&models.NoteItem{}).Where("id = ?", id).Updates(updates).Error; err != nil {
		return fmt.Errorf("原文写入失败: %v", err)
	}

	// 不重新分析时直接返回
	if !reanalyze {
		return nil
	}

	// 3. 异步分析
	itemID := id
	rawText := text

	global.WorkerChan <- func() {
		// 如果是图片且文字被清空了，则触发全链路识别（含 VLM 兜底）
		if strings.HasPrefix(note.FileType, "image/") && strings.TrimSpace(rawText) == "" {
			log.Printf("[重新识别作业] 图片文本被清空，触发全链路重识别 (ID:%s)...\n", itemID)
			performFullAnalysis(note.ID, 0)
			return
		}

		log.Printf("[重新提炼作业] 开始为数据包 (ID:%s) 唤起 LLM 更新提炼...\n", itemID)

		activeTpl, _ := models.GetActiveTemplate(global.DB)
		title, summary, tags, err := pkg.ExtractSummaryAndTags(rawText, activeTpl.SystemPrompt)
		if err != nil {
			log.Printf("[重新提炼大模型失败降级] 记录ID %s: %v", itemID, err)
			title = ""
			summary = rawText
			tags = "ai-fail"
		}

		if err := global.DB.Model(&models.NoteItem{}).Where("id = ?", itemID).Updates(map[string]interface{}{
			"ai_title":   title,
			"ai_summary": summary,
			"ai_tags":    tags,
			"status":     "analyzed",
		}).Error; err != nil {
			log.Printf("[重新提炼异常] 记录ID %s 结果写入失败: %v", itemID, err)
			global.DB.Model(&models.NoteItem{}).Where("id = ?", itemID).Update("status", "error")
			return
		}

		// 需要先把 string 类型的 itemID 转换为 uint 用于 tag 同步
		var noteItem models.NoteItem
		if err := global.DB.Select("id").Where("id = ?", itemID).First(&noteItem).Error; err == nil {
			syncTags(noteItem.ID, tags)
			syncLinks(noteItem.ID, rawText)
			go UpdateNoteChunks(noteItem.ID)
			global.SSEBus.Publish(global.SSERefresh)
		}

		log.Printf("[重新提炼作业完成] 记录ID %s: 提取新精简摘要 [%s]...", itemID, summary)
	}

	return nil
}

// GetSerendipityReview 获取待处理的碎片笔记，用于首页提醒 (原灵感碰撞)
func GetSerendipityReview(page int) (string, int64, []models.NoteItem, error) {
	if page < 1 {
		page = 1
	}
	limit := 9
	offset := (page - 1) * limit

	var total int64
	dbBase := global.DB.Model(&models.NoteItem{}).Where("status = ? AND is_archived = ?", "analyzed", false)
	if err := dbBase.Count(&total).Error; err != nil {
		return "", 0, nil, err
	}

	var items []models.NoteItem
	// 获取指定页面的待检阅笔记
	err := global.DB.Where("status = ? AND is_archived = ?", "analyzed", false).
		Order("updated_at DESC").
		Limit(limit).
		Offset(offset).
		Find(&items).Error
	if err != nil {
		return "", 0, nil, err
	}

	if total == 0 {
		return "暂无待处理的碎片。太棒了！你的收件箱已经清空。", total, items, nil
	}

	msg := fmt.Sprintf("发现 %d 条待处理的灵感碎片，建议立即检阅并将其转化为常驻记忆：", total)
	return msg, total, items, nil
}

// GetRelatedNotes 根据当前笔记的标签，自动寻找相似的关联笔记
func GetRelatedNotes(id uint) ([]models.NoteItem, error) {
	var currentNote models.NoteItem
	if err := global.DB.Preload("Tags").First(&currentNote, id).Error; err != nil {
		return nil, err
	}

	if len(currentNote.Tags) == 0 {
		return []models.NoteItem{}, nil
	}

	// 提取当前笔记的所有标签
	tagNames := make([]string, len(currentNote.Tags))
	for i, t := range currentNote.Tags {
		tagNames[i] = t.Tag
	}

	var relatedItems []models.NoteItem
	// 查询拥有相同标签的其他笔记（去重并在数据库层完成）
	err := global.DB.Table("note_items").
		Joins("JOIN note_tags ON note_tags.note_id = note_items.id").
		Where("note_tags.tag IN ? AND note_items.id <> ? AND note_items.is_archived = ?", tagNames, id, false).
		Where("note_items.deleted_at IS NULL").
		Group("note_items.id").
		Order("COUNT(note_tags.tag) DESC, note_items.id DESC").
		Limit(5).
		Find(&relatedItems).Error

	if err != nil {
		return nil, err
	}

	return relatedItems, nil
}

// ReprocessNoteWithTemplate 强制重新对给定的笔记ID执行AI处理（使用当前指定模板，如果如果未指定则使用激活模板）
func ReprocessNoteWithTemplate(id string, templateId uint) error {
	var note models.NoteItem
	if err := global.DB.First(&note, id).Error; err != nil {
		return err
	}

	// 先将状态标记为分析中
	if err := global.DB.Model(&models.NoteItem{}).Where("id = ?", id).Update("status", "pending").Error; err != nil {
		return err
	}

	global.WorkerChan <- func() {
		performFullAnalysis(note.ID, templateId)
	}

	return nil
}

// GetKnowledgeGraph 吐出用于 react-force-graph-2d 渲染所需的 nodes 和 links，包含双链能力
func GetKnowledgeGraph() (map[string]interface{}, error) {
	// 1. 获取所有存在的 tags
	type tagCount struct {
		Tag   string
		Count int
	}
	var tags []tagCount
	if err := global.DB.Table("note_tags").
		Select("note_tags.tag, COUNT(note_tags.tag) as count").
		Joins("JOIN note_items ON note_items.id = note_tags.note_id").
		Where("note_items.deleted_at IS NULL AND note_items.status IN ? AND note_items.is_archived = ?", []string{"analyzed", "done"}, false).
		Group("note_tags.tag").
		Having("count > 0").
		Scan(&tags).Error; err != nil {
		return nil, err
	}

	// 2. 查出所有有效笔记 (未被逻辑删除，分析过的)
	var notes []models.NoteItem
	if err := global.DB.
		Where("status IN ? AND is_archived = ?", []string{"analyzed", "done"}, false).
		Where("deleted_at IS NULL").
		Find(&notes).Error; err != nil {
		return nil, err
	}

	// 3. 查出这些笔记内的所有有效双链
	var links []models.NoteLink
	if err := global.DB.Joins("JOIN note_items ON note_items.id = note_links.source_id").
		Where("note_items.deleted_at IS NULL AND note_items.status IN ? AND note_items.is_archived = ?", []string{"analyzed", "done"}, false).
		Find(&links).Error; err != nil {
		return nil, err
	}

	// 4. 构建图
	nodeList := make([]map[string]interface{}, 0)
	linkList := make([]map[string]interface{}, 0)

	// 用于快速将标题映射到内部实体节点 ID
	noteNameToId := make(map[string]string)
	noteIdExists := make(map[string]bool)

	// (a) 将已存在的 Note 实体写入 Nodes
	for _, note := range notes {
		nID := fmt.Sprintf("note_%d", note.ID)
		nodeList = append(nodeList, map[string]interface{}{
			"id":      nID,
			"name":    note.OriginalName, // 在 Obsidian 中，文件名为笔记绝对名
			"type":    "note",
			"note_id": note.ID,
			"summary": note.AiSummary,
			"file_id": note.StorageID,
			"mime":    note.FileType,
		})
		noteNameToId[note.OriginalName] = nID
		noteIdExists[nID] = true
	}

	// (b) Tag 节点处理（并且给他们拉一条 link）
	tagMap := make(map[string]bool)
	for _, t := range tags {
		tID := "tag_" + t.Tag
		if !tagMap[t.Tag] {
			nodeList = append(nodeList, map[string]interface{}{
				"id":    tID,
				"name":  t.Tag,
				"type":  "tag",
				"count": t.Count,
			})
			tagMap[t.Tag] = true
		}
	}

	for _, note := range notes {
		nID := fmt.Sprintf("note_%d", note.ID)
		noteKeys := strings.Split(note.AiTags, ",")
		for _, tk := range noteKeys {
			tk = strings.TrimSpace(tk)
			if tk != "" && tagMap[tk] {
				linkList = append(linkList, map[string]interface{}{
					"source": nID,
					"target": "tag_" + tk,
					"type":   "tag",
					"value":  1,
				})
			}
		}
	}

	// (c) 双链边计算和 Ghost Nodes 拓展
	ghostMap := make(map[string]bool)
	for _, link := range links {
		sourceID := fmt.Sprintf("note_%d", link.SourceID)
		targetID := noteNameToId[link.Target]

		// 目标没在现有 Note 中找见，只能建立为幽灵节点
		if targetID == "" {
			targetID = "ghost_" + link.Target
			if !ghostMap[link.Target] {
				nodeList = append(nodeList, map[string]interface{}{
					"id":    targetID,
					"name":  link.Target, // 未建立的笔记名
					"type":  "ghost",
					"count": 0,
				})
				ghostMap[link.Target] = true
			}
		}

		linkList = append(linkList, map[string]interface{}{
			"source": sourceID,
			"target": targetID,
			"type":   "link",
			"value":  2, // Note 之间的引用比 Note->Tag 耦合更深
		})
	}

	return map[string]interface{}{
		"nodes": nodeList,
		"links": linkList,
	}, nil
}

// SynthesizeNotes 仅生成预览内容，不落库
func SynthesizeNotes(ids []uint, customPrompt string) (string, string, error) {
	// 1. 获取所有源素材
	var items []models.NoteItem
	if err := global.DB.Where("id IN ?", ids).Find(&items).Error; err != nil {
		return "", "", err
	}
	if len(items) == 0 {
		return "", "", fmt.Errorf("没有找到有效的素材碎片")
	}

	// 2. 构造 Context 文字背景
	var context strings.Builder
	for i, item := range items {
		text := item.OcrText
		if len([]rune(text)) > 20480 {
			text = string([]rune(text)[:20480]) + "..."
		}
		context.WriteString(fmt.Sprintf("素材 %d (标题:%s):\n%s\n\n", i+1, item.OriginalName, text))
	}

	// 3. 构建深度聚合 Prompt
	systemPromptTemplate := `你的任务是将用户提供的多个笔记碎片素材，整合成一篇新笔记。

严格的格式要求：
1. 必须为一个包含精炼【标题】和详实【正文】的笔记。
2. 正文必须使用 Markdown 格式。
3. 必须严格以 JSON 格式输出，格式如下：
{"title": "生成的笔记标题", "content": "生成的 Markdown 格式正文，换成要用\n"}

%s`

	if customPrompt == "" {
		customPrompt = "附加要求：请帮我整合这些碎片，提炼出它们的本质联系并形成一篇完整的深度笔记。"
	} else {
		customPrompt = "附加要求：" + customPrompt
	}

	systemPrompt := fmt.Sprintf(systemPromptTemplate, customPrompt)

	userMsg := fmt.Sprintf("这是需要整合的素材内容：\n\n%s", context.String())

	// 4. 调用大模型
	answer, err := pkg.AskAI([]map[string]string{
		{"role": "user", "content": userMsg},
	}, systemPrompt)
	if err != nil {
		return "", "", fmt.Errorf("AI 合成失败: %v", err)
	}

	// 5. 解析结果
	var result struct {
		Title   string `json:"title"`
		Content string `json:"content"`
	}
	re := regexp.MustCompile(`(?s)\{.*\}`)
	jsonStr := re.FindString(answer)
	if jsonStr == "" {
		jsonStr = answer
	}
	if err := json.Unmarshal([]byte(jsonStr), &result); err != nil {
		result.Title = "聚合生成笔记 " + time.Now().Format("2006-01-02 15:04")
		result.Content = answer
	}

	return result.Title, result.Content, nil
}

// CreateSynthesizedNote 接受用户的确认，正式执行落库
func CreateSynthesizedNote(ids []uint, title, content string) (*models.NoteItem, error) {
	var items []models.NoteItem
	if err := global.DB.Where("id IN ?", ids).Find(&items).Error; err != nil {
		return nil, err
	}

	storageID := fmt.Sprintf("syn_%d", time.Now().UnixNano())
	note := models.NoteItem{
		OriginalName: title,
		StorageID:    storageID,
		FileType:     "text/markdown",
		FileSize:     int64(len(content)),
		OcrText:      content,
		Status:       "pending",
		IsWiki:       true, // 自动标记为 WIKI
		Parents:      items,
	}

	if err := global.DB.Create(&note).Error; err != nil {
		return nil, fmt.Errorf("数据库保存失败: %v", err)
	}

	// 发送异步任务完善摘要和标签
	nID := note.ID
	global.WorkerChan <- func() {
		performFullAnalysis(nID, 0)
	}

	return &note, nil
}

// AppendSynthesizedNote 将新生成的合成内容追加更新到已有的 WIKI 笔记中
func AppendSynthesizedNote(wikiID string, fragmentIDs []uint, newContent string) error {
	// 1. 查询原 WIKI
	var wiki models.NoteItem
	if err := global.DB.First(&wiki, wikiID).Error; err != nil {
		return fmt.Errorf("WIKI记录不存在: %v", err)
	}

	// 2. 查询新的碎片
	var items []models.NoteItem
	if err := global.DB.Where("id IN ?", fragmentIDs).Find(&items).Error; err != nil {
		return err
	}

	// 3. 追加碎片到 WIKI 的 Parents 关联中
	if err := global.DB.Model(&wiki).Association("Parents").Append(items); err != nil {
		return fmt.Errorf("关联新碎片失败: %v", err)
	}

	// 4. 更新正文、状态（等待重新提炼）、文件大小
	updates := map[string]interface{}{
		"ocr_text":  newContent,
		"status":    "pending",
		"file_size": int64(len(newContent)),
	}
	if err := global.DB.Model(&models.NoteItem{}).Where("id = ?", wiki.ID).Updates(updates).Error; err != nil {
		return fmt.Errorf("正文写入失败: %v", err)
	}

	// 5. 触发后台提炼更新 (确保 WIKI 标签会保留)
	nID := wiki.ID
	global.WorkerChan <- func() {
		performFullAnalysis(nID, 0)
	}

	return nil
}

// SyncTags is an exported wrapper for syncTags
func SyncTags(nID uint, tags string) {
	syncTags(nID, tags)
}

// SyncLinks is an exported wrapper for syncLinks
func SyncLinks(nID uint, text string) {
	syncLinks(nID, text)
}

// PerformFullAnalysis is an exported wrapper for performFullAnalysis
func PerformFullAnalysis(nID uint, templateID uint) {
	performFullAnalysis(nID, templateID)
}
