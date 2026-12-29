package main

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
)

// A release moves the cloud installer's pin in the release commit, and keeps
// the rest of the script.
func TestDeployMovesTheCloudInstallerPin(t *testing.T) {
	d := newDeployRepo(t)
	if out, err := d.deploy("9.9.9", "--no-confirm"); err != nil {
		t.Fatalf("deploy failed: %v\n%s", err, out)
	}
	want := "#!/bin/sh\nWIPNOTE_PIN=\"9.9.9\"\n# WIPNOTE_PIN=\"x\" stays"
	if got := d.git("show", "v9.9.9:scripts/cloud-env-setup.sh"); got != want {
		t.Errorf("released script = %q, want %q", got, want)
	}
	if got := d.git("status", "--porcelain"); got != "" {
		t.Errorf("left behind: %q", got)
	}
}

// A run that stopped after the version bump still moves the pin on its rerun.
func TestDeployMovesThePinWhenTheVersionIsBumpedAlready(t *testing.T) {
	d := newDeployRepo(t)
	d.write("plugin/.claude-plugin/plugin.json", "{\n  \"version\": \"9.9.9\"\n}\n")
	if out, err := d.deploy("9.9.9", "--no-confirm"); err != nil {
		t.Fatalf("deploy failed: %v\n%s", err, out)
	}
	if got := d.git("show", "v9.9.9:scripts/cloud-env-setup.sh"); !strings.Contains(got, `WIPNOTE_PIN="9.9.9"`) {
		t.Errorf("released script = %q", got)
	}
}

func TestDeployStopsWhenThePinIsMissing(t *testing.T) {
	d := newDeployRepo(t)
	d.write("scripts/cloud-env-setup.sh", "#!/bin/sh\n")
	refs := d.remoteRefs()
	out, err := d.deploy("9.9.9", "--no-confirm")
	if err == nil || !strings.Contains(out, "has no WIPNOTE_PIN line") {
		t.Errorf("want a refusal, err=%v\n%s", err, out)
	}
	if got := d.remoteRefs(); got != refs {
		t.Errorf("remote refs = %q, want unchanged %q", got, refs)
	}
}

func TestDeployDryRunLeavesThePin(t *testing.T) {
	d := newDeployRepo(t)
	out, err := d.deploy("9.9.9", "--dry-run")
	if err != nil || !strings.Contains(out, "Would move the cloud installer's pin to 9.9.9") {
		t.Errorf("err=%v\n%s", err, out)
	}
	if got := d.git("status", "--porcelain"); got != "" {
		t.Errorf("the dry run changed %q", got)
	}
}

// The repository's own pin is the version of its plugin.
func TestCloudInstallerPinIsTheCurrentRelease(t *testing.T) {
	var plugin struct{ Version string }
	data, err := os.ReadFile("../../plugin/.claude-plugin/plugin.json")
	if err == nil {
		err = json.Unmarshal(data, &plugin)
	}
	if err != nil {
		t.Fatal(err)
	}
	script, err := os.ReadFile(cloudSetupScript)
	if err != nil {
		t.Fatal(err)
	}
	pin := regexp.MustCompile(`(?m)^WIPNOTE_PIN="(.*)"$`).FindSubmatch(script)
	if pin == nil || string(pin[1]) != plugin.Version {
		t.Errorf("WIPNOTE_PIN = %q, want %q", pin, plugin.Version)
	}
}
