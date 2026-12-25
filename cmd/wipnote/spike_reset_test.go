package main

import (
	"path/filepath"
	"testing"

	"github.com/shakestzd/wipnote/core/htmlparse"
)

func TestSpikeReset_ErrorOnDone(t *testing.T) {
	if testing.Short() {
		t.Skip("drives full work-item reset lifecycle")
	}

	tmpDir, hgDir := setupResetTest(t)
	projectDirFlag = tmpDir
	defer func() { projectDirFlag = "" }()

	if err := testCreate("spike", "Done Spike", "", "medium", false, false); err != nil {
		t.Fatalf("create spike: %v", err)
	}
	spikeFiles, _ := filepath.Glob(filepath.Join(hgDir, "spikes", "spk-*.html"))
	node, _ := htmlparse.ParseFile(spikeFiles[0])
	spikeID := node.ID

	if err := runWiSetStatus("spike", spikeID, "in-progress"); err != nil {
		t.Fatalf("start: %v", err)
	}
	if err := runWiSetStatus("spike", spikeID, "done"); err != nil {
		t.Fatalf("complete: %v", err)
	}

	_, err := executeReset("spike", spikeID)
	if err == nil {
		t.Fatal("expected error when resetting done spike, got nil")
	}
	if !stringContains(err.Error(), "not in-progress") {
		t.Errorf("error should mention 'not in-progress': %v", err)
	}
}
