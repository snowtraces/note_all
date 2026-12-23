package service

import (
	"testing"
	"time"

	"note_all_backend/global"
	"note_all_backend/models"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// TestGenerateDailyReviewNoNotesPublishesEmptyEvent 验证没有可回顾碎片时仍会推送 SSE 终止事件。
func TestGenerateDailyReviewNoNotesPublishesEmptyEvent(t *testing.T) {
	oldDB, oldBus := global.DB, global.SSEBus
	defer func() {
		global.DB, global.SSEBus = oldDB, oldBus
	}()

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("无法打开内存数据库: %v", err)
	}
	if err := db.AutoMigrate(&models.NoteItem{}, &models.DailyReview{}); err != nil {
		t.Fatalf("迁移失败: %v", err)
	}
	global.DB = db
	global.SSEBus = global.NewEventBus()

	ch := global.SSEBus.Subscribe()
	defer global.SSEBus.Unsubscribe(ch)

	GenerateDailyReview()

	select {
	case event := <-ch:
		if event != global.SSEReviewEmpty {
			t.Fatalf("期望事件 %q，实际收到 %q", global.SSEReviewEmpty, event)
		}
	case <-time.After(time.Second):
		t.Fatalf("未收到 %q 事件", global.SSEReviewEmpty)
	}
}
