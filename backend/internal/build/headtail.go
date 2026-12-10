package build

import "strings"

// headTail keeps the first part and the last part of a long output. Build
// errors are almost always at the end, after possibly thousands of lines of
// progress or warnings, so keeping only the head hides the cause.
type headTail struct {
	max     int
	head    strings.Builder
	tail    []byte
	dropped bool
}

func newHeadTail(max int) *headTail { return &headTail{max: max} }

func (h *headTail) headMax() int { return h.max / 4 }

func (h *headTail) tailMax() int { return h.max - h.headMax() }

func (h *headTail) Write(p []byte) (int, error) {
	n := len(p)
	if room := h.headMax() - h.head.Len(); room > 0 {
		if len(p) <= room {
			h.head.Write(p)
			return n, nil
		}
		h.head.Write(p[:room])
		p = p[room:]
	}
	h.tail = append(h.tail, p...)
	if over := len(h.tail) - h.tailMax(); over > 0 {
		h.dropped = true
		// Shift instead of re-slicing so memory stays bounded.
		h.tail = append(h.tail[:0], h.tail[over:]...)
	}
	return n, nil
}

func (h *headTail) WriteString(s string) { _, _ = h.Write([]byte(s)) }

func (h *headTail) String() string {
	if !h.dropped {
		return h.head.String() + string(h.tail)
	}
	tail := string(h.tail)
	// Start the tail on a line boundary when possible.
	if i := strings.IndexByte(tail, '\n'); i >= 0 && i < len(tail)-1 {
		tail = tail[i+1:]
	}
	return h.head.String() + "\n... output truncated ...\n" + tail
}
