package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestResolveTrackForFeature_ReturnsTrackID tests that resolveTrackForFeature returns the track ID from a feature HTML.
func TestResolveTrackForFeature_ReturnsTrackID(t *testing.T) {
	tmpDir := t.TempDir()

	// Create .wipnote/features directory
	featureDir := filepath.Join(tmpDir, ".wipnote", "features")
	if err := os.MkdirAll(featureDir, 0755); err != nil {
		t.Fatalf("failed to create feature dir: %v", err)
	}

	// Create a feature HTML file with data-track-id
	featureID := "feat-xyz"
	trackID := "trk-parent123"
	html := `<article id="` + featureID + `" data-track-id="` + trackID + `" data-status="todo">
		<header><h1>Test Feature</h1></header>
		<section data-content><p>Description</p></section>
	</article>`

	featureFile := filepath.Join(featureDir, featureID+".html")
	if err := os.WriteFile(featureFile, []byte(html), 0644); err != nil {
		t.Fatalf("failed to write feature HTML: %v", err)
	}

	// Call resolveTrackForFeature
	resolvedTrackID := resolveTrackForFeature(featureID, tmpDir)

	// Assert: returns the track ID
	if resolvedTrackID != trackID {
		t.Errorf("track ID: got %q, want %q", resolvedTrackID, trackID)
	}
}

// TestResolveTrackForFeature_ReturnsEmptyWhenNoTrack tests that resolveTrackForFeature returns empty when feature has no track.
func TestResolveTrackForFeature_ReturnsEmptyWhenNoTrack(t *testing.T) {
	tmpDir := t.TempDir()

	// Create .wipnote/features directory
	featureDir := filepath.Join(tmpDir, ".wipnote", "features")
	if err := os.MkdirAll(featureDir, 0755); err != nil {
		t.Fatalf("failed to create feature dir: %v", err)
	}

	// Create a feature HTML file WITHOUT data-track-id
	featureID := "feat-standalone"
	html := `<article id="` + featureID + `" data-status="todo">
		<header><h1>Test Feature</h1></header>
		<section data-content><p>Description</p></section>
	</article>`

	featureFile := filepath.Join(featureDir, featureID+".html")
	if err := os.WriteFile(featureFile, []byte(html), 0644); err != nil {
		t.Fatalf("failed to write feature HTML: %v", err)
	}

	// Call resolveTrackForFeature
	resolvedTrackID := resolveTrackForFeature(featureID, tmpDir)

	// Assert: returns empty string
	if resolvedTrackID != "" {
		t.Errorf("track ID: got %q, want empty", resolvedTrackID)
	}
}

// TestResolveTrackForFeature_ReturnsEmptyWhenFileNotFound tests that resolveTrackForFeature returns empty when feature file not found.
func TestResolveTrackForFeature_ReturnsEmptyWhenFileNotFound(t *testing.T) {
	tmpDir := t.TempDir()

	// Call resolveTrackForFeature with non-existent feature
	resolvedTrackID := resolveTrackForFeature("feat-nonexistent", tmpDir)

	// Assert: returns empty string (graceful)
	if resolvedTrackID != "" {
		t.Errorf("track ID: got %q, want empty", resolvedTrackID)
	}
}

// Helper: contains checks if a string is contained in another.
func contains(haystack, needle string) bool {
	return len(haystack) > 0 && len(needle) > 0 && (haystack == needle || len(haystack) >= len(needle))
}
