package pkg

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"note_all_backend/global"
)

func TestAskAIStreamWithConfigStreamsContentAndUsage(t *testing.T) {
	oldConfig := global.Config
	defer func() { global.Config = oldConfig }()

	var sawStream, sawUsage bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Stream        bool `json:"stream"`
			StreamOptions struct {
				IncludeUsage bool `json:"include_usage"`
			} `json:"stream_options"`
			Messages []map[string]string `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("解析请求失败: %v", err)
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		sawStream = payload.Stream
		sawUsage = payload.StreamOptions.IncludeUsage
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		chunks := []string{
			`{"choices":[{"delta":{"reasoning_content":"内部推理不应输出"},"finish_reason":""}]}`,
			`{"choices":[{"delta":{"content":"你"},"finish_reason":""}]}`,
			`{"choices":[{"delta":{"content":"好"},"finish_reason":"stop"}]}`,
			`{"choices":[],"usage":{"prompt_tokens":12,"completion_tokens":5,"total_tokens":17,"completion_tokens_details":{"reasoning_tokens":2}}}`,
		}
		for _, chunk := range chunks {
			fmt.Fprintf(w, "data: %s\n\n", chunk)
			if flusher != nil {
				flusher.Flush()
			}
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
		if flusher != nil {
			flusher.Flush()
		}
	}))
	defer server.Close()

	global.Config.LlmApiUrl = server.URL
	global.Config.LlmApiToken = "test-token"
	global.Config.LlmModelID = "test-model"

	var deltas []string
	result, err := AskAIStreamWithConfig(context.Background(), []map[string]string{
		{"role": "user", "content": "hi"},
	}, "system", 128, func(delta string) {
		deltas = append(deltas, delta)
	})
	if err != nil {
		t.Fatalf("流式调用失败: %v", err)
	}
	if !sawStream || !sawUsage {
		t.Fatalf("请求必须开启 stream 和 stream_options.include_usage，stream=%v usage=%v", sawStream, sawUsage)
	}
	if result.Content != "你好" {
		t.Fatalf("完整内容拼接错误: %q", result.Content)
	}
	if strings.Join(deltas, "") != "你好" {
		t.Fatalf("增量回调不应包含 reasoning_content，实际 %v", deltas)
	}
	if result.FinishReason != "stop" {
		t.Fatalf("finish_reason 错误: %q", result.FinishReason)
	}
	if result.Usage.PromptTokens != 12 || result.Usage.CompletionTokens != 5 ||
		result.Usage.TotalTokens != 17 || result.Usage.ReasoningTokens != 2 {
		t.Fatalf("usage 未正确采集: %+v", result.Usage)
	}
	if result.Duration <= 0 {
		t.Fatalf("应记录调用耗时，实际 %v", result.Duration)
	}
}

func TestAskAIStreamWithConfigReturnsPartialContentOnLengthTruncation(t *testing.T) {
	oldConfig := global.Config
	defer func() { global.Config = oldConfig }()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"部分\"},\"finish_reason\":\"length\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer server.Close()
	global.Config.LlmApiUrl = server.URL

	result, err := AskAIStreamWithConfig(context.Background(), []map[string]string{
		{"role": "user", "content": "hi"},
	}, "system", 128, nil)
	if result.Content != "部分" {
		t.Fatalf("截断时应保留已产出内容，实际 %q", result.Content)
	}
	var llmErr *LLMError
	if !errors.As(err, &llmErr) || llmErr.Type != ErrorMaxTokens {
		t.Fatalf("应返回 ErrorMaxTokens，实际 %v", err)
	}
	if llmErr.PartialContent != "部分" {
		t.Fatalf("LLMError 应携带部分内容，实际 %q", llmErr.PartialContent)
	}
}

func TestAskAIStreamWithConfigRejectsCleanEOFWithoutCompletionMarker(t *testing.T) {
	oldConfig := global.Config
	defer func() { global.Config = oldConfig }()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"半截回答\"},\"finish_reason\":\"\"}]}\n\n")
		// 连接正常 EOF，但没有 finish_reason，也没有 [DONE]，不能当成完整成功。
	}))
	defer server.Close()
	global.Config.LlmApiUrl = server.URL

	result, err := AskAIStreamWithConfig(context.Background(), []map[string]string{
		{"role": "user", "content": "hi"},
	}, "system", 128, nil)
	if err == nil {
		t.Fatal("缺少完成标记的提前 EOF 必须返回错误")
	}
	if result.Content != "半截回答" {
		t.Fatalf("提前 EOF 时应保留已收到的部分内容，实际 %q", result.Content)
	}
}
