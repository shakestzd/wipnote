package session

import (
	"reflect"
	"testing"

	"github.com/shakestzd/wipnote/internal/delegate/cloudgate"
)

// filledInfo is an Info with every text and every switch set, so that BootArgv
// writes each launcher flag it has, also one that is added later.
func filledInfo(harness, resume string) Info {
	var info Info
	v := reflect.ValueOf(&info).Elem()
	for i := range v.NumField() {
		switch f := v.Field(i); f.Kind() {
		case reflect.String:
			f.SetString("a value")
		case reflect.Bool:
			f.SetBool(true)
		}
	}
	info.Harness, info.ResumeSession = harness, resume
	info.Args, info.Flags = []string{"--model", "m"}, []string{"--effort", "low"}
	if harness == HarnessCodex {
		info.CodexOverrides = []string{"-c", "a=b"}
	}
	return info
}

// The gate refuses a launcher flag that it does not know. One that BootArgv gets
// without an entry in cloudgate's launcherFlags would stop every worker.
func TestBootArgv_PassesTheGate(t *testing.T) {
	for _, harness := range []string{HarnessClaude, HarnessCodex, HarnessAntigravity} {
		for _, resume := range []string{"", "8d3c0b1e-0000-4000-8000-000000000000"} {
			argv := BootArgv("/bin/wipnote", filledInfo(harness, resume), "Do the task")
			if err := cloudgate.Check(argv); err != nil {
				t.Errorf("%q: %v. Add the flag to launcherFlags in cloudgate/flags.go", argv, err)
			}
		}
	}
}
