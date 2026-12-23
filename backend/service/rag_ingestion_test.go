package service

import (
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

func TestFullAnalysisCreatesChunkEmbeddingsForNewNotes(t *testing.T) {
	oldDB, oldConfig, oldBus := global.DB, global.Config, global.SSEBus
	oldSniff := sniffWikiConceptsBackground
	defer func() {
		global.DB, global.Config, global.SSEBus = oldDB, oldConfig, oldBus
		sniffWikiConceptsBackground = oldSniff
	}()
	sniffWikiConceptsBackground = func(uint) {}

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("无法打开内存数据库: %v", err)
	}
	if err := db.AutoMigrate(
		&models.NoteItem{}, &models.NoteTag{}, &models.NoteLink{},
		&models.NoteChunk{}, &models.NoteChunkEmbedding{}, &models.PromptTemplate{},
	); err != nil {
		t.Fatalf("迁移失败: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("获取底层连接失败: %v", err)
	}
	// :memory: SQLite 每个连接是独立数据库；限制单连接确保后台索引 goroutine 与测试看到同一份表。
	sqlDB.SetMaxOpenConns(1)
	global.DB = db
	global.SSEBus = global.NewEventBus()

	apiServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]interface{}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if _, isEmbedding := payload["input"]; isEmbedding {
			fmt.Fprint(w, `{"data":[{"embedding":[0.1,0.2,0.3,0.4]}]}`)
			return
		}
		content := `{"title":"分片自动建库测试","summary":"验证全文分析成功后自动建立分片与向量","tags":"测试,RAG"}`
		fmt.Fprintf(w, `{"choices":[{"message":{"content":%q},"finish_reason":"stop"}]}`, content)
	}))
	defer apiServer.Close()
	global.Config.LlmApiUrl = apiServer.URL
	global.Config.EmbeddingApiUrl = apiServer.URL
	global.Config.LlmApiToken = "test-token"
	global.Config.LlmModelID = "test-llm"
	global.Config.EmbeddingModelID = "test-embedding"

	note := models.NoteItem{
		OriginalName: "新增文档",
		StorageID:    "analysis_creates_chunks",
		Status:       "pending",
		OcrText:      strings.Repeat("新入库的笔记在完成大模型提炼后也必须生成分片和向量。", 16),
	}
	if err := db.Create(&note).Error; err != nil {
		t.Fatalf("创建待分析笔记失败: %v", err)
	}

	performFullAnalysis(note.ID, 0)

	deadline := time.Now().Add(3 * time.Second)
	for {
		var chunkCount, embeddingCount int64
		db.Model(&models.NoteChunk{}).Where("note_id = ?", note.ID).Count(&chunkCount)
		db.Table("note_chunk_embeddings AS e").
			Joins("JOIN note_chunks AS c ON c.id = e.chunk_id").
			Where("c.note_id = ?", note.ID).
			Count(&embeddingCount)
		if chunkCount > 0 && embeddingCount == chunkCount {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("全文分析完成后未自动建立完整分片向量: chunks=%d embeddings=%d", chunkCount, embeddingCount)
		}
		time.Sleep(25 * time.Millisecond)
	}
}
