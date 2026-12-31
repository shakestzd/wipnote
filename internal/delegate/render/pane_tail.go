package render

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

// The last group can absorb the next result. A plain writer cannot revise
// what it printed, so release complete entries immediately there.
func (v *viewer) settled(final bool) int {
	end := len(v.entries)
	if final {
		return end
	}
	// Only trailing calls can still change in place.
	for end > v.sent {
		last := v.entries[end-1]
		if !last.running && !(v.rows > 0 && last.groupable()) {
			break
		}
		end--
	}
	return end
}

// Count reflowed rows at the new width, including the current status line.
func (v *viewer) eraseTail() string {
	if v.tail == "" {
		return ""
	}
	if v.rows <= 1 || v.cols <= 0 {
		v.tail = ""
		return "\r\x1b[J"
	}
	up := -1
	for _, line := range strings.Split(v.tail, "\n") {
		up += max(1, (ansi.StringWidth(line)+v.cols-1)/v.cols)
	}
	v.tail = ""
	if up > 0 {
		return fmt.Sprintf("\r\x1b[%dA\x1b[J", min(up, v.rows-1))
	}
	return "\r\x1b[J"
}

func (v *viewer) clearTail() {
	if v.tail != "" {
		io.WriteString(v.w, v.eraseTail())
	}
}

func (v *viewer) drawTail(info runstore.RunInfo, now time.Time, body, pending string) error {
	// Render the tentative suffix without advancing the committed Markdown state.
	preview := *v
	suffix := preview.body(v.entries[v.sent:], now, "") + ansi.Wrap(pending, v.cols, "")
	status := v.mark("●", styles.ok, "running") + " · " + v.stepCount()
	if !info.Start.IsZero() {
		status += " · " + clock(int64(now.Sub(info.Start)/time.Second))
	}
	lines := strings.Split(suffix+fit(status+v.warningCount(), v.cols), "\n")
	tail := strings.Join(lines[max(0, len(lines)-v.rows):], "\n")
	if body == "" && v.tail == tail {
		return nil
	}
	update := v.eraseTail() + body + tail
	v.tail = tail
	_, err := io.WriteString(v.w, update)
	return err
}

func (v *viewer) cancelTail(now time.Time) {
	v.clearTail()
	var completed []paneEntry
	for _, entry := range v.entries[v.sent:] {
		if !entry.running {
			completed = append(completed, entry)
		}
	}
	io.WriteString(v.w, v.body(completed, now, ""))
}
