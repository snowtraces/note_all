package global

// SSEEvent SSE 事件类型
type SSEEvent string

const (
	SSERefresh         SSEEvent = "refresh"
	SSEWeixinStatus    SSEEvent = "weixin_status"
	SSEWeixinMsg       SSEEvent = "weixin_msg"
	SSEWikiCompiled    SSEEvent = "wiki_compiled"
	SSEWikiSniffed     SSEEvent = "wiki_sniffed"
	SSEReviewReady     SSEEvent = "review_ready"
	SSEReviewEmpty     SSEEvent = "review_empty"
	SSEReviewFailed    SSEEvent = "review_failed"
	SSEImageGenRefresh SSEEvent = "image_gen_refresh"
)
