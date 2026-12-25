package adapter_test

import (
	"testing"

	"github.com/shakestzd/wipnote/core/harness"
	"github.com/shakestzd/wipnote/observe/otel"
	"github.com/shakestzd/wipnote/observe/otel/adapter"
)

// TestAdapterIdentify_Codex_FromRegistry verifies that CodexAdapter.Identify
// returns true for every service.name listed in the registry (both codex-cli
// and codex_cli_rs).
func TestAdapterIdentify_Codex_FromRegistry(t *testing.T) {
	cfg := harness.Get(string(otel.HarnessCodex))
	if cfg == nil {
		t.Fatal("harness.Get(HarnessCodex) returned nil; registry not initialized")
	}

	a := adapter.NewCodexAdapter()

	for _, svc := range cfg.ServiceNames {
		svc := svc
		t.Run("matches/"+svc, func(t *testing.T) {
			res := adapter.OTLPResource{Attrs: map[string]any{"service.name": svc}}
			if !a.Identify(res) {
				t.Errorf("CodexAdapter.Identify returned false for registry service name %q", svc)
			}
		})
	}

	t.Run("rejects unknown", func(t *testing.T) {
		res := adapter.OTLPResource{Attrs: map[string]any{"service.name": "not-a-real-service"}}
		if a.Identify(res) {
			t.Error("CodexAdapter.Identify returned true for unknown service name")
		}
	})
}
