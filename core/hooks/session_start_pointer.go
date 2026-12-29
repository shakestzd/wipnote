package hooks

import (
	"github.com/shakestzd/wipnote/core/agent"
	"github.com/shakestzd/wipnote/core/sessionledger"
)

// sessionTranscriptPath reports the transcript path and whether the payload named it.
func sessionTranscriptPath(harness string, event *CloudEvent) (string, bool) {
	if event.TranscriptPath != "" {
		return event.TranscriptPath, true
	}
	return sessionledger.DeriveTranscriptPath(harness, agent.NormaliseSessionID(event.SessionID)), false
}
