package procid

import (
	"os"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func TestSelf_NamesThisProcess(t *testing.T) {
	id, ok := Self()
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		if ok {
			t.Fatalf("no process table reader, but got %q", id)
		}
		return
	}
	if !ok || !strings.HasPrefix(id, strconv.Itoa(os.Getpid())+"@") || !Alive(id) {
		t.Fatalf("%q %v, want this process %d, alive", id, ok, os.Getpid())
	}
}
