package target

import (
	"strings"
	"testing"
)

func TestCloudAntigravity(t *testing.T) {
	d := sample()
	got := stepsOf(t, "Antigravity", d)
	inOrder(t, got, "New Project > Remote", "https://antigravity.google.com", "Add Resource > GitHub", "app", "Settings > Environments", "every project", "Project Settings > Environment > Setup script", SetupFile, "Add variable > Paste .env", "MODE=test", "conversation", "(cd core && go version)")
	d.Variables = nil
	if strings.Contains(got, "Network") || strings.Contains(stepsOf(t, "Antigravity", d), "Add variable") {
		t.Fatal(got)
	}
}
