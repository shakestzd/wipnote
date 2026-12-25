package filelock

import (
	"path/filepath"
	"testing"
)

func TestTryGuardStrictDoesNotWait(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file")
	release, ok, err := TryGuardStrict(path)
	if err != nil || !ok {
		t.Fatalf("free lock: ok=%v err=%v", ok, err)
	}
	if _, ok, err := TryGuardStrict(path); ok || err != nil {
		t.Fatalf("held lock: ok=%v err=%v", ok, err)
	}
	release()
	again, ok, err := TryGuardStrict(path)
	if err != nil || !ok {
		t.Fatalf("released lock: ok=%v err=%v", ok, err)
	}
	again()
}
