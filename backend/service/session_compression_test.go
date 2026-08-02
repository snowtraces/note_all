package service

import "testing"

func TestShouldCompressMessageCount(t *testing.T) {
	threshold := CompressionTriggerTurns * 2
	tests := []struct {
		count int64
		want  bool
	}{
		{count: 8, want: false},
		{count: 16, want: false},
		{count: 17, want: true},
	}

	for _, test := range tests {
		if got := shouldCompressMessageCount(test.count, threshold); got != test.want {
			t.Errorf("count=%d, threshold=%d: want=%v, got=%v",
				test.count, threshold, test.want, got)
		}
	}
}
