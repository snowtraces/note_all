package service

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"note_all_backend/global"
	"note_all_backend/models"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestBackfillNoteChunksRepairsMissingChunksAndMissingEmbeddings(t *testing.T) {
	oldDB, oldConfig := global.DB, global.Config
	defer func() {
		global.DB = oldDB
		global.Config = oldConfig
	}()

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("无法打开内存数据库: %v", err)
	}
	if err := db.AutoMigrate(&models.NoteItem{}, &models.NoteChunk{}, &models.NoteChunkEmbedding{}); err != nil {
		t.Fatalf("迁移失败: %v", err)
	}
	global.DB = db

	var calls atomic.Int32
	embedServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"data":[{"embedding":[0.1,0.2,0.3,0.4]}]}`)
	}))
	defer embedServer.Close()
	global.Config.EmbeddingApiUrl = embedServer.URL
	global.Config.EmbeddingModelID = "test-embedding"
	global.Config.LlmApiToken = "test-token"

	noChunksNote := models.NoteItem{
		OriginalName: "需要补全分片的笔记",
		StorageID:    "backfill_no_chunks",
		Status:       "analyzed",
		OcrText:      strings.Repeat("知识库分片应当覆盖文档正文并保存对应向量。", 18),
	}
	if err := db.Create(&noChunksNote).Error; err != nil {
		t.Fatalf("创建无分片笔记失败: %v", err)
	}
	missingEmbeddingNote := models.NoteItem{
		OriginalName: "已有分片但缺向量的笔记",
		StorageID:    "backfill_missing_embedding",
		Status:       "analyzed",
		OcrText:      "旧分片正文",
	}
	if err := db.Create(&missingEmbeddingNote).Error; err != nil {
		t.Fatalf("创建缺向量笔记失败: %v", err)
	}
	orphanChunk := models.NoteChunk{
		NoteID: missingEmbeddingNote.ID, ChunkIndex: 0, Content: "这是一条已有但缺少向量记录的分片正文。",
		StartPos: 0, EndPos: 20, Heading: "旧分片", ChunkType: "section",
	}
	if err := db.Create(&orphanChunk).Error; err != nil {
		t.Fatalf("创建缺向量分片失败: %v", err)
	}

	if err := BackfillNoteChunks(); err != nil {
		t.Fatalf("补全分片索引失败: %v", err)
	}

	var noteChunks []models.NoteChunk
	if err := db.Where("note_id = ?", noChunksNote.ID).Find(&noteChunks).Error; err != nil {
		t.Fatalf("查询补建分片失败: %v", err)
	}
	if len(noteChunks) == 0 {
		t.Fatal("无分片笔记应被补建分片")
	}
	for _, chunk := range noteChunks {
		var embedding models.NoteChunkEmbedding
		if err := db.Where("chunk_id = ?", chunk.ID).First(&embedding).Error; err != nil {
			t.Fatalf("分片 %d 缺少向量: %v", chunk.ID, err)
		}
		if len(embedding.Embedding) != 16 {
			t.Fatalf("4 维 float32 向量应为 16 字节，实际 %d", len(embedding.Embedding))
		}
	}
	var orphanEmbedding models.NoteChunkEmbedding
	if err := db.Where("chunk_id = ?", orphanChunk.ID).First(&orphanEmbedding).Error; err != nil {
		t.Fatalf("已有分片的缺失向量应被补建: %v", err)
	}
	firstRunCalls := calls.Load()
	if firstRunCalls == 0 {
		t.Fatal("应实际调用 embedding 服务")
	}

	// 再运行一次必须幂等，不为已完成分片重复请求 embedding。
	if err := BackfillNoteChunks(); err != nil {
		t.Fatalf("重复补全失败: %v", err)
	}
	if calls.Load() != firstRunCalls {
		t.Fatalf("幂等补全不应重复请求 embedding: before=%d after=%d", firstRunCalls, calls.Load())
	}
}

func TestRebuildNoteChunkIndexSerializesWithBackfillAndRepopulatesIndex(t *testing.T) {
	oldDB, oldConfig := global.DB, global.Config
	defer func() {
		global.DB = oldDB
		global.Config = oldConfig
	}()

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("无法打开内存数据库: %v", err)
	}
	if err := db.AutoMigrate(&models.NoteItem{}, &models.NoteChunk{}, &models.NoteChunkEmbedding{}); err != nil {
		t.Fatalf("迁移失败: %v", err)
	}
	global.DB = db

	embedServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"data":[{"embedding":[0.1,0.2,0.3,0.4]}]}`)
	}))
	defer embedServer.Close()
	global.Config.EmbeddingApiUrl = embedServer.URL
	global.Config.EmbeddingModelID = "test-embedding"
	global.Config.LlmApiToken = "test-token"

	note := models.NoteItem{
		OriginalName: "重建索引笔记",
		StorageID:    "rebuild_index_note",
		Status:       "analyzed",
		OcrText:      strings.Repeat("全量重建必须等待正在运行的补全任务，并且重建后仍有完整向量。", 12),
	}
	if err := db.Create(&note).Error; err != nil {
		t.Fatalf("创建测试笔记失败: %v", err)
	}
	if err := BackfillNoteChunks(); err != nil {
		t.Fatalf("初始化分片失败: %v", err)
	}

	// 模拟启动补全正在运行：重建必须排队等待，不能跳过补全后返回成功。
	chunkBackfillMu.Lock()
	done := make(chan error, 1)
	go func() { done <- RebuildNoteChunkIndex() }()
	returnedEarly := false
	select {
	case <-done:
		returnedEarly = true
	case <-time.After(60 * time.Millisecond):
	}
	chunkBackfillMu.Unlock()

	if returnedEarly {
		t.Fatalf("清空重建不应在补全持锁时提前返回: %v", <-done)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("清空重建失败: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("清空重建等待持锁任务超时")
	}

	var chunkCount, embeddingCount int64
	db.Model(&models.NoteChunk{}).Where("note_id = ?", note.ID).Count(&chunkCount)
	db.Table("note_chunk_embeddings AS e").
		Joins("JOIN note_chunks AS c ON c.id = e.chunk_id").
		Where("c.note_id = ?", note.ID).
		Count(&embeddingCount)
	if chunkCount == 0 || embeddingCount != chunkCount {
		t.Fatalf("重建后索引不完整: chunks=%d embeddings=%d", chunkCount, embeddingCount)
	}
}
