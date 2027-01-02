package hooks

import (
	"testing"
	"time"
)

func TestModelMayHold(t *testing.T) {
	now := time.Now()
	for name, c := range map[string]struct {
		d    delivery
		want bool
	}{
		"nothing happened":                  {delivery{}, false},
		"automatic start, without the text": {delivery{Automatic: true, Written: true}, false},
		"start response written":            {delivery{Attached: true, Written: true}, true},
		"start response lost":               {delivery{Attached: true}, true},
		"sent after a written start":        {delivery{Automatic: true, Written: true, Sent: now}, true},
		"sent":                              {delivery{Sent: now}, true},
	} {
		if got := c.d.modelMayHold(); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
		c.d.State, c.d.Destination = returned, "fresh"
		if got := c.d.needsRecall("fresh"); got != c.want {
			t.Errorf("%s, returned: %v", name, got)
		}
	}
}
