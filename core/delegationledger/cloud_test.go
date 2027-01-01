package delegationledger

import "testing"

func TestCloudLedger(t *testing.T) {
	s := NewStore(t.TempDir())
	r, err := s.Open(Record{Mode: "cloud", Name: "remote", Harness: "codex"})
	if err != nil || r.Mode != "cloud" {
		t.Fatal(r, err)
	}
}
