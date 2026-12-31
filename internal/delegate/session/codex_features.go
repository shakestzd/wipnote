package session

import (
	"fmt"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// Codex gives the canonical hooks key precedence over its legacy alias.
func disabledWorkerFeature(features map[string]any) string {
	for _, key := range []string{"hooks", "codex_hooks", "plugins"} {
		if key == "codex_hooks" && features["hooks"] != nil {
			continue
		}
		if enabled, ok := features[key].(bool); ok && !enabled {
			return key
		}
	}
	return ""
}

func workerFeatureFlags(flags []string) (codexInventory, error) {
	var result codexInventory
	for _, u := range flagUnits(HarnessCodex, flags) {
		var config struct {
			Features map[string]any `toml:"features"`
		}
		switch {
		case u.name == "disable" || u.name == "enable":
			config.Features = map[string]any{u.value(): u.name == "enable"}
		case u.name == "c:features" || strings.HasPrefix(u.name, "c:features."):
			_, value := flagParts(HarnessCodex, u.words)
			if err := toml.Unmarshal([]byte(value), &config); err != nil {
				return result, fmt.Errorf("%w: invalid Codex feature override", ErrBadFlag)
			}
		default:
			continue
		}
		result.overlay(codexInventory{Features: config.Features})
	}
	return result, nil
}
