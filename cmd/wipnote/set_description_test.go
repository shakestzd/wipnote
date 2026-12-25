package main

import (
	"strings"
	"testing"
)

func TestBuildDescription_AllSections(t *testing.T) {
	result := buildDescription("desc", "accept", "strategy", "behavior")
	for _, section := range []string{"Acceptance Criteria", "Test Strategy", "Expected Behavior"} {
		if !strings.Contains(result, section) {
			t.Errorf("expected section: %s", section)
		}
	}
	if !strings.Contains(result, "desc") {
		t.Error("expected main description content")
	}
	if !strings.Contains(result, "accept") {
		t.Error("expected acceptance content")
	}
	if !strings.Contains(result, "strategy") {
		t.Error("expected strategy content")
	}
	if !strings.Contains(result, "behavior") {
		t.Error("expected behavior content")
	}
}
