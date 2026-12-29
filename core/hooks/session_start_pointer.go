package hooks

import "github.com/shakestzd/wipnote/core/sessionledger"

func sessionTranscriptPath(harness string, event *CloudEvent, projectDir string) (string, bool) {
	if event.TranscriptPath != "" {
		return event.TranscriptPath, true
	}
	return sessionledger.DeriveTranscriptPath(harness, event.SessionID, firstNonEmpty(event.CWD, projectDir)), false
}
