package pkg

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	_ "image/png" // 注册解码器
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"note_all_backend/global"

	"github.com/nfnt/resize"
)

// CompressImage 压缩图片尺寸以降低送往 VLM 的 Token 消耗，若图片较小则原样返回
func CompressImage(imageBytes []byte) ([]byte, error) {
	img, format, err := image.Decode(bytes.NewReader(imageBytes))
	if err != nil {
		return nil, fmt.Errorf("图片解码失败 (可能是非标准格式): %v", err)
	}

	bounds := img.Bounds()
	width := uint(bounds.Dx())
	height := uint(bounds.Dy())

	// 如果尺寸不大，不需要压缩，直接返回原图
	if width <= 512 && height <= 512 {
		return imageBytes, nil
	}

	// 等比例缩小到最大宽高为 512
	var newWidth, newHeight uint
	if width > height {
		newWidth = 512
		newHeight = uint(float64(height) * (512.0 / float64(width)))
	} else {
		newHeight = 512
		newWidth = uint(float64(width) * (512.0 / float64(height)))
	}

	// 选用 Lanczos3 或者 Bilinear 算法
	m := resize.Resize(newWidth, newHeight, img, resize.Bilinear)

	var buf bytes.Buffer
	// 统一压缩成 JPEG, 品质 60 (激进压缩以换取更小的体积)
	err = jpeg.Encode(&buf, m, &jpeg.Options{Quality: 60})
	if err != nil {
		return nil, fmt.Errorf("图片编码压缩失败: %v", err)
	}

	fmt.Printf("[激进压缩完成] 原格式: %s, 尺寸: %dx%d -> 新尺寸: %dx%d, 体积: %d -> %d\n",
		format, width, height, newWidth, newHeight, len(imageBytes), buf.Len())

	return buf.Bytes(), nil
}

// DescribeImageVlm 调用多模态大模型对图像进行深度语义描述，并同步完成摘要提炼和标签提取
func DescribeImageVlm(imageBytes []byte, mimeType string) (desc string, title string, summary string, tags string, err error) {
	if len(imageBytes) == 0 {
		return "", "", "", "", fmt.Errorf("图像内容为空")
	}

	// [优化] 送入 VLM 前进行适当尺寸的压缩，节约 Token 消耗
	compressedBytes, errCompress := CompressImage(imageBytes)
	if errCompress != nil {
		fmt.Printf("[VLM 压缩警告] 图片无法压缩，使用原图。原因: %v\n", errCompress)
		compressedBytes = imageBytes
	} else {
		// 如果成功压缩出了 JPEG，强制让 MIME 伪装为 image/jpeg 以便适配后续协议
		mimeType = "image/jpeg"
	}

	// 1. 将图片转为 Base64
	base64Image := base64.StdEncoding.EncodeToString(compressedBytes)
	imageUrl := fmt.Sprintf("data:%s;base64,%s", mimeType, base64Image)

	// 2. 构建符合 OpenAI 视觉规范的请求
	modelID := global.Config.VlmModelID
	if modelID == "" {
		modelID = global.Config.LlmModelID // 兜底使用普通 LLM ID，如果其本身支持多模态
	}

	payload := map[string]interface{}{
		"model": modelID,
		"messages": []map[string]interface{}{
			{
				"role": "user",
				"content": []map[string]interface{}{
					{
						"type": "text",
						"text": "你是一个专业的视觉理解分析助手。请对这张图片进行深度识别与分析：\n" +
							"1. 若图片内包含实质文本内容或排版信息，请将其尽可能完整地提取并梳理出来；\n" +
							"2. 若为自然场景、组件、图表或插画，描述尽可能详细；\n" +
							"3. 请将所有这些详细描述（包括且不限于提取到的正文文字）放入 desc 字段中；\n" +
							"4. 用不超过20个字概括一个简练标题放入 title 字段；\n" +
							"5. 另外提炼出不超过50字的概括结论放入 summary 字段；\n" +
							"6. 提取1到5个最能代表其分类及使用场景的词语放入 tags 字段，使用半角逗号分隔，要包括图片中主语的具体名称。\n\n" +
							"你必须严格只输出以下格式的纯JSON字符串。绝对不要带有任何Markdown的 ```json 包裹符号，不要有任何多余的解释、寒暄或回车：\n" +
							`{"title":"简练标题","desc":"图片完整的文本提取及视觉描述内容","summary":"简要图片概括(不超过50字)","tags":"标签1,标签2,标签3"}`,
					},
					{
						"type": "image_url",
						"image_url": map[string]string{
							"url": imageUrl,
						},
					},
				},
			},
		},
		"max_completion_tokens": 1500,
	}

	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return "", "", "", "", fmt.Errorf("构建 VLM JSON payload 失败: %v", err)
	}

	vlmUrl := global.Config.VlmApiUrl
	if vlmUrl == "" {
		vlmUrl = global.Config.LlmApiUrl
	}
	vlmToken := global.Config.VlmApiToken
	if vlmToken == "" {
		vlmToken = global.Config.LlmApiToken
	}

	req, err := http.NewRequest("POST", vlmUrl, bytes.NewBuffer(payloadBytes))
	if err != nil {
		return "", "", "", "", fmt.Errorf("构建 VLM POST 请求失败: %v", err)
	}

	req.Header.Set("Authorization", fmt.Sprintf("Bearer %s", vlmToken))
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 120 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", "", "", "", fmt.Errorf("请求 VLM API 报错: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return "", "", "", "", fmt.Errorf("VLM API HTTP 状态码异常: %d, Message: %s", resp.StatusCode, string(body))
	}

	var resData struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&resData); err != nil {
		return "", "", "", "", fmt.Errorf("反序列化 VLM 响应失败: %v", err)
	}

	if len(resData.Choices) == 0 {
		return "", "", "", "", fmt.Errorf("VLM 没有返回有效的描述结果")
	}

	content := resData.Choices[0].Message.Content
	var extract struct {
		Title   string `json:"title"`
		Desc    string `json:"desc"`
		Summary string `json:"summary"`
		Tags    string `json:"tags"`
	}

	if err := parseSmartJSON(content, &extract); err != nil {
		return content, "", "未提取到摘要", "ai-fail", err
	}

	return extract.Desc, extract.Title, extract.Summary, extract.Tags, nil
}

// ExtractSummaryAndTags 是一套专用于清洗和归纳 OCR 碎片文本（大模型提炼师）的功能
// 会强求大模型按标准 JSON 的格式返回以方便结构化持久落库
func ExtractSummaryAndTags(ocrContent string, customPrompt string) (title string, summary string, tags string, err error) {
	if len(ocrContent) == 0 {
		// 文本为空时不报错，返回空结果，由调用方决定是否进行 VLM 兜底
		return "", "", "", nil
	}

	// 1. 构建 System 级大模型提纯要求 (Prompt Engineering)
	systemPrompt := customPrompt
	if systemPrompt == "" {
		systemPrompt = "你是一个精干的知识库文本提炼助理。用户会给你一段从图片/截图中OCR扫描出来的杂乱文字。\n" +
			"请你做三件事：\n" +
			"1. 用不超过20个字概括一个简练标题（title），提炼核心主题；\n" +
			"2. 用不超过50个字的简练句子概括核心内容（summary）；\n" +
			"3. 提取最具有分类意义的1-5个词语作为标签（tags），使用中英半角逗号分隔。\n\n" +
			"你必须严格只输出以下格式的JSON内容，不允许有任何额外的Markdown包裹（譬如无需带有反引号的代码块标识）和闲聊句子：\n" +
			`{"title":"简练标题","summary":"你的概括结论","tags":"标签1,标签2,标签3"}`
	}

	// 2. 组装符合 OpenAI 规范的请求体
	payload := map[string]interface{}{
		"model": global.Config.LlmModelID,
		"messages": []map[string]string{
			{
				"role":    "system",
				"content": systemPrompt,
			},
			{
				"role":    "user",
				"content": ocrContent,
			},
		},
		"stream":                false, // 对于程序化的结构数据处理，关闭流式以直接拿结构化终态
		"temperature":           0.8,
		"top_p":                 0.8,
		"max_completion_tokens": 2048,
		"frequency_penalty":     0,
		"presence_penalty":      0,
		"penalty_score":         1,
	}

	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return "", "", "", fmt.Errorf("构建 LLM JSON payload 失败: %v", err)
	}

	req, err := http.NewRequest("POST", global.Config.LlmApiUrl, bytes.NewBuffer(payloadBytes))
	if err != nil {
		return "", "", "", fmt.Errorf("构建 LLM POST 请求失败: %v", err)
	}

	req.Header.Set("Authorization", fmt.Sprintf("Bearer %s", global.Config.LlmApiToken))
	req.Header.Set("Content-Type", "application/json")

	// 模型需要时间响应，预留 120 秒长超时以防偶尔的网络延迟与分析耗时
	client := &http.Client{Timeout: 120 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", "", "", fmt.Errorf("请求 ERNIE 模型 API 报错: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return "", "", "", fmt.Errorf("ERNIE API HTTP 状态码异常: %d, Message: %s", resp.StatusCode, string(body))
	}

	// 3. 解析 OpenAI 风格的结果体
	var resData struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", "", "", fmt.Errorf("读取响应失败: %v", err)
	}

	if err := json.Unmarshal(bodyBytes, &resData); err != nil {
		return "", "", "", fmt.Errorf("反序列化 LLM 响应 json 失败: %v", err)
	}

	if len(resData.Choices) == 0 {
		return "", "", "", fmt.Errorf("大模型没有返回有效的提炼结果")
	}

	content := resData.Choices[0].Message.Content

	// 4. 解析大模型返回的约束 JSON 进行解构
	var extract struct {
		Title   string `json:"title"`
		Summary string `json:"summary"`
		Tags    string `json:"tags"`
	}

	if err := parseSmartJSON(content, &extract); err != nil {
		return "", content, "ai-fail", err
	}

	return extract.Title, extract.Summary, extract.Tags, nil
}

// parseSmartJSON 是一个内部辅助函数，由于大模型有时会吐出带有 Markdown 包裹的内容，
// 甚至在 JSON 前后有寒暄，本函数通过正则强行提取 JSON 主体并反序列化。
func parseSmartJSON[T any](content string, v *T) error {
	// 尝试直接解析
	if err := json.Unmarshal([]byte(content), v); err == nil {
		return nil
	}

	// 如果直接解析失败，尝试使用正则提取
	re := regexp.MustCompile(`(?s)\{.*\}`)
	cleanJSON := re.FindString(content)
	if cleanJSON == "" {
		return fmt.Errorf("无法从模型输出中找到 JSON 结构")
	}

	if err := json.Unmarshal([]byte(cleanJSON), v); err != nil {
		return fmt.Errorf("正则提取的内容依然无法解析为 JSON: %v", err)
	}

	return nil
}

// AskAI 直接调用大模型，传入自定义的 system prompt 和对话消息
func AskAI(messages []map[string]string, systemPrompt string) (string, error) {
	return AskAIWithConfig(messages, systemPrompt, 0)
}

// AskAIWithConfig 带配置的 LLM 调用
func AskAIWithConfig(messages []map[string]string, systemPrompt string, maxTokensOverride int) (string, error) {
	finalMessages := []map[string]string{
		{
			"role":    "system",
			"content": systemPrompt,
		},
	}
	finalMessages = append(finalMessages, messages...)

	maxTokens := global.Config.LlmMaxOutputTokens
	if maxTokens <= 0 {
		maxTokens = 384000 // DeepSeek V4 默认输出上限
	}
	if maxTokensOverride > 0 {
		maxTokens = maxTokensOverride
	}

	payload := map[string]interface{}{
		"model":                 global.Config.LlmModelID,
		"messages":              finalMessages,
		"stream":                false,
		"temperature":           0.7,
		"top_p":                 0.8,
		"max_completion_tokens": maxTokens,
	}

	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("构建 LLM JSON payload 失败: %v", err)
	}

	req, err := http.NewRequest("POST", global.Config.LlmApiUrl, bytes.NewBuffer(payloadBytes))
	if err != nil {
		return "", fmt.Errorf("构建 LLM POST 请求失败: %v", err)
	}

	req.Header.Set("Authorization", fmt.Sprintf("Bearer %s", global.Config.LlmApiToken))
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 120 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("请求 ERNIE 模型 API 报错: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		errMsg := string(body)
		// 检测错误类型
		if strings.Contains(errMsg, "prompt too long") ||
			strings.Contains(errMsg, "context_length_exceeded") ||
			strings.Contains(errMsg, "too long") ||
			resp.StatusCode == 400 && strings.Contains(errMsg, "length") {
			return "", &LLMError{Type: ErrorPromptTooLong, Message: errMsg}
		}
		return "", fmt.Errorf("ERNIE API HTTP 状态码异常: %d, Message: %s", resp.StatusCode, errMsg)
	}

	var resData struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
			TotalTokens      int `json:"total_tokens"`
		} `json:"usage"`
	}

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("读取响应失败: %v", err)
	}

	if err := json.Unmarshal(bodyBytes, &resData); err != nil {
		return "", fmt.Errorf("反序列化 LLM 响应 json 失败: %v", err)
	}

	if len(resData.Choices) == 0 {
		return "", fmt.Errorf("大模型没有返回有效的提炼结果")
	}

	// 检测截断
	content := resData.Choices[0].Message.Content
	finishReason := resData.Choices[0].FinishReason

	if finishReason == "length" || finishReason == "max_tokens" {
		// 输出被截断，返回特殊错误
		return content, &LLMError{Type: ErrorMaxTokens, Message: "输出被截断", PartialContent: content}
	}

	return content, nil
}

// LLMUsage 大模型调用实际返回的 token 统计。
type LLMUsage struct {
	PromptTokens     int
	CompletionTokens int
	TotalTokens      int
	ReasoningTokens  int
}

// LLMStreamResult 流式调用结果与可观测指标。
type LLMStreamResult struct {
	Content      string
	FinishReason string
	Usage        LLMUsage
	TTFT         time.Duration
	Duration     time.Duration
}

// AskAIStreamWithConfig 以 OpenAI SSE 协议流式调用大模型，并在生成过程中回调增量文本。
// onDelta 只接收最终回答 content，不转发模型内部 reasoning_content。
func AskAIStreamWithConfig(
	ctx context.Context,
	messages []map[string]string,
	systemPrompt string,
	maxTokensOverride int,
	onDelta func(string),
) (result LLMStreamResult, err error) {
	startedAt := time.Now()
	defer func() { result.Duration = time.Since(startedAt) }()
	if ctx == nil {
		ctx = context.Background()
	}

	finalMessages := make([]map[string]string, 0, len(messages)+1)
	finalMessages = append(finalMessages, map[string]string{
		"role":    "system",
		"content": systemPrompt,
	})
	finalMessages = append(finalMessages, messages...)

	maxTokens := global.Config.LlmMaxOutputTokens
	if maxTokens <= 0 {
		maxTokens = 384000
	}
	if maxTokensOverride > 0 {
		maxTokens = maxTokensOverride
	}
	payload := map[string]interface{}{
		"model":                 global.Config.LlmModelID,
		"messages":              finalMessages,
		"stream":                true,
		"stream_options":        map[string]interface{}{"include_usage": true},
		"temperature":           0.7,
		"top_p":                 0.8,
		"max_completion_tokens": maxTokens,
	}
	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return result, fmt.Errorf("构建 LLM JSON payload 失败: %v", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, global.Config.LlmApiUrl, bytes.NewBuffer(payloadBytes))
	if err != nil {
		return result, fmt.Errorf("构建 LLM POST 请求失败: %v", err)
	}
	req.Header.Set("Authorization", fmt.Sprintf("Bearer %s", global.Config.LlmApiToken))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")

	client := &http.Client{Timeout: 120 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return result, fmt.Errorf("请求 LLM 流式 API 报错: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		errMsg := string(body)
		if strings.Contains(errMsg, "prompt too long") ||
			strings.Contains(errMsg, "context_length_exceeded") ||
			strings.Contains(errMsg, "too long") ||
			resp.StatusCode == 400 && strings.Contains(errMsg, "length") {
			return result, &LLMError{Type: ErrorPromptTooLong, Message: errMsg}
		}
		return result, fmt.Errorf("LLM API HTTP 状态码异常: %d, Message: %s", resp.StatusCode, errMsg)
	}

	// 少数兼容网关会忽略 stream=true，直接返回普通 JSON。
	if strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "application/json") {
		body, readErr := io.ReadAll(resp.Body)
		if readErr != nil {
			return result, fmt.Errorf("读取响应失败: %v", readErr)
		}
		var resData struct {
			Choices []struct {
				Message struct {
					Content string `json:"content"`
				} `json:"message"`
				FinishReason string `json:"finish_reason"`
			} `json:"choices"`
			Usage struct {
				PromptTokens     int `json:"prompt_tokens"`
				CompletionTokens int `json:"completion_tokens"`
				TotalTokens      int `json:"total_tokens"`
			} `json:"usage"`
		}
		if unmarshalErr := json.Unmarshal(body, &resData); unmarshalErr != nil {
			return result, fmt.Errorf("反序列化 LLM 响应 json 失败: %v", unmarshalErr)
		}
		if len(resData.Choices) == 0 {
			return result, fmt.Errorf("大模型没有返回有效的提炼结果")
		}
		result.Content = resData.Choices[0].Message.Content
		result.FinishReason = resData.Choices[0].FinishReason
		result.Usage = LLMUsage{
			PromptTokens:     resData.Usage.PromptTokens,
			CompletionTokens: resData.Usage.CompletionTokens,
			TotalTokens:      resData.Usage.TotalTokens,
		}
		if result.Content != "" {
			result.TTFT = time.Since(startedAt)
			if onDelta != nil {
				onDelta(result.Content)
			}
		}
		if isLengthFinishReason(result.FinishReason) {
			return result, &LLMError{Type: ErrorMaxTokens, Message: "输出被截断", PartialContent: result.Content}
		}
		return result, nil
	}

	type usagePayload struct {
		PromptTokens            int `json:"prompt_tokens"`
		CompletionTokens        int `json:"completion_tokens"`
		TotalTokens             int `json:"total_tokens"`
		ReasoningTokens         int `json:"reasoning_tokens"`
		CompletionTokensDetails *struct {
			ReasoningTokens int `json:"reasoning_tokens"`
		} `json:"completion_tokens_details"`
	}
	type streamChunk struct {
		Choices []struct {
			Delta struct {
				Content          string `json:"content"`
				ReasoningContent string `json:"reasoning_content"`
			} `json:"delta"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Usage *usagePayload `json:"usage"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}

	var content strings.Builder
	sawDone := false
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 64*1024), 2*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, ":") || strings.HasPrefix(line, "event:") {
			continue
		}
		data := ""
		if strings.HasPrefix(line, "data:") {
			data = strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		} else if strings.HasPrefix(line, "{") {
			data = line
		} else {
			continue
		}
		if data == "" {
			continue
		}
		if data == "[DONE]" {
			sawDone = true
			break
		}
		var chunk streamChunk
		if unmarshalErr := json.Unmarshal([]byte(data), &chunk); unmarshalErr != nil {
			// 单条不完整/非协议心跳不终止整个流，继续读取后续数据。
			continue
		}
		if chunk.Error != nil && chunk.Error.Message != "" {
			result.Content = content.String()
			return result, fmt.Errorf("LLM stream error: %s", chunk.Error.Message)
		}
		if chunk.Usage != nil {
			result.Usage.PromptTokens = chunk.Usage.PromptTokens
			result.Usage.CompletionTokens = chunk.Usage.CompletionTokens
			result.Usage.TotalTokens = chunk.Usage.TotalTokens
			result.Usage.ReasoningTokens = chunk.Usage.ReasoningTokens
			if chunk.Usage.CompletionTokensDetails != nil {
				result.Usage.ReasoningTokens = chunk.Usage.CompletionTokensDetails.ReasoningTokens
			}
		}
		for _, choice := range chunk.Choices {
			if choice.FinishReason != "" {
				result.FinishReason = choice.FinishReason
			}
			if choice.Delta.Content == "" {
				continue
			}
			if result.TTFT == 0 {
				result.TTFT = time.Since(startedAt)
			}
			content.WriteString(choice.Delta.Content)
			if onDelta != nil {
				onDelta(choice.Delta.Content)
			}
		}
	}
	result.Content = content.String()
	if scanErr := scanner.Err(); scanErr != nil {
		return result, fmt.Errorf("读取 LLM 流失败: %v", scanErr)
	}
	if !sawDone && result.FinishReason == "" {
		return result, fmt.Errorf("LLM 流式响应提前结束，未收到完成标记")
	}
	if isLengthFinishReason(result.FinishReason) {
		return result, &LLMError{Type: ErrorMaxTokens, Message: "输出被截断", PartialContent: result.Content}
	}
	return result, nil
}

func isLengthFinishReason(reason string) bool {
	return reason == "length" || reason == "max_tokens"
}

// LLMError 大模型错误类型
type LLMError struct {
	Type           LLMErrorType
	Message        string
	PartialContent string // 截断时的部分内容
}

// Error 实现 error 接口
func (e *LLMError) Error() string {
	return fmt.Sprintf("LLM错误[%s]: %s", e.Type, e.Message)
}

// LLMErrorType 错误类型枚举
type LLMErrorType string

const (
	ErrorPromptTooLong LLMErrorType = "prompt_too_long" // 上下文过长
	ErrorMaxTokens     LLMErrorType = "max_tokens"      // 输出截断
	ErrorAPI           LLMErrorType = "api_error"       // API 错误
)

// IsLLMError 判断是否为特定类型的 LLM 错误
func IsLLMError(err error, errorType LLMErrorType) bool {
	if err == nil {
		return false
	}
	llmErr, ok := err.(*LLMError)
	if !ok {
		return false
	}
	return llmErr.Type == errorType
}

// GetPartialContent 获取截断时的部分内容
func GetPartialContent(err error) string {
	if err == nil {
		return ""
	}
	llmErr, ok := err.(*LLMError)
	if !ok {
		return ""
	}
	return llmErr.PartialContent
}

// GetEmbedding 调用大模型 Embedding 接口获取文本向量
func GetEmbedding(text string) ([]float32, error) {
	if text == "" {
		return nil, fmt.Errorf("embedding text is empty")
	}

	apiUrl := global.Config.EmbeddingApiUrl
	if apiUrl == "" {
		apiUrl = global.Config.LlmApiUrl // 默认使用同一套后端
	}

	// 适配 OpenAI Embedding 标准格式
	payload := map[string]interface{}{
		"model": global.Config.EmbeddingModelID,
		"input": text,
	}

	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequest("POST", apiUrl, bytes.NewBuffer(payloadBytes))
	if err != nil {
		return nil, err
	}

	req.Header.Set("Authorization", fmt.Sprintf("Bearer %s", global.Config.LlmApiToken))
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("Embedding API error: %d, body: %s", resp.StatusCode, string(body))
	}

	var resData struct {
		Data []struct {
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&resData); err != nil {
		return nil, err
	}

	if len(resData.Data) == 0 {
		return nil, fmt.Errorf("no embedding data returned")
	}

	return resData.Data[0].Embedding, nil
}

// ParseSmartJSON 解析大模型返回的智能JSON文本 (去除可能存在的 ```json 标记)
func ParseSmartJSON(jsonText string, v interface{}) error {
	jsonText = strings.TrimSpace(jsonText)
	if strings.HasPrefix(jsonText, "```json") {
		jsonText = strings.TrimPrefix(jsonText, "```json")
		jsonText = strings.TrimSuffix(jsonText, "```")
	} else if strings.HasPrefix(jsonText, "```") {
		jsonText = strings.TrimPrefix(jsonText, "```")
		jsonText = strings.TrimSuffix(jsonText, "```")
	}
	jsonText = strings.TrimSpace(jsonText)
	return json.Unmarshal([]byte(jsonText), v)
}
