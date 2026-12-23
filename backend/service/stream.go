package service

import "strings"

// streamingTokenGate 在整段流式输出中持续检测 ReAct 协议标记（Action/Thought/行动），
// 而不是只检查开头。它保留可能是标记前缀的最长尾部，确认安全后立即透传其余正文。
type streamingTokenGate struct {
	emitter func(string)
	buffer  []rune
	blocked bool
}

var streamBlockedMarkers = [][]rune{
	[]rune("action:"), []rune("action："), []rune("**action:"), []rune("**action："),
	[]rune("thought:"), []rune("thought："), []rune("**thought:"), []rune("**thought："),
	[]rune("行动:"), []rune("行动："),
}

func newStreamingTokenGate(emitter func(string)) *streamingTokenGate {
	return &streamingTokenGate{emitter: emitter}
}

func asciiLowerRunes(input []rune) []rune {
	lower := make([]rune, len(input))
	for i, r := range input {
		if r >= 'A' && r <= 'Z' {
			r += 'a' - 'A'
		}
		lower[i] = r
	}
	return lower
}

func (g *streamingTokenGate) Write(delta string) {
	if g == nil || g.emitter == nil || delta == "" || g.blocked {
		return
	}
	g.buffer = append(g.buffer, []rune(delta)...)
	lower := asciiLowerRunes(g.buffer)
	lowerText := string(lower)
	for _, marker := range streamBlockedMarkers {
		if strings.Contains(lowerText, string(marker)) {
			g.blocked = true
			g.buffer = nil
			return
		}
	}

	// 仅保留“可能是某个协议标记前缀”的最长后缀，避免把普通正文憋在缓冲区。
	hold := 0
	for _, marker := range streamBlockedMarkers {
		limit := len(marker)
		if len(lower) < limit {
			limit = len(lower)
		}
		for length := limit; length > hold; length-- {
			if string(lower[len(lower)-length:]) == string(marker[:length]) {
				hold = length
				break
			}
		}
	}
	emitCount := len(g.buffer) - hold
	if emitCount <= 0 {
		return
	}
	g.emitter(string(g.buffer[:emitCount]))
	g.buffer = append([]rune(nil), g.buffer[emitCount:]...)
}

func (g *streamingTokenGate) Flush() {
	if g == nil || g.emitter == nil || g.blocked || len(g.buffer) == 0 {
		return
	}
	g.emitter(string(g.buffer))
	g.buffer = nil
}
