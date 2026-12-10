package build

import (
	"strings"
	"testing"
)

func TestHeadTailKeepsTheEnd(t *testing.T) {
	h := newHeadTail(400)
	h.WriteString("start of build\n")
	for i := 0; i < 1000; i++ {
		h.WriteString("warning: noisy line\n")
	}
	h.WriteString("PHP Fatal error: the real cause\n")
	out := h.String()
	if !strings.HasPrefix(out, "start of build") || !strings.Contains(out, "PHP Fatal error: the real cause") {
		t.Fatalf("head or tail missing:\n%s", out)
	}
	if !strings.Contains(out, "... output truncated ...") || len(out) > 460 {
		t.Fatalf("output not bounded (%d bytes)", len(out))
	}
	small := newHeadTail(400)
	small.WriteString("short\n")
	if small.String() != "short\n" {
		t.Fatalf("short output changed: %q", small.String())
	}
}
