package sessionledger

// EndedIndex treats an absent session as live. Callers choose how to handle read errors.
func EndedIndex(records []Record) map[string]bool {
	ended := make(map[string]bool, len(records))
	for _, r := range records {
		ended[r.SessionID] = r.Ended()
	}
	return ended
}

// Ended reports whether the ledger records a session end.
func (r Record) Ended() bool { return !r.IsOpen() }
