package config

import (
	"fmt"
	"reflect"
	"strings"
)

func containsMarker(x any) bool {
	switch v := x.(type) {
	case string:
		return hasMarker(v)
	case []any:
		for _, item := range v {
			if containsMarker(item) {
				return true
			}
		}
	case map[string]any:
		for _, item := range v {
			if containsMarker(item) {
				return true
			}
		}
	}
	return false
}

func flagName(value any) string {
	s, _ := value.(string)
	if !strings.HasPrefix(s, "-") {
		return ""
	}
	name, _, inline := strings.Cut(s, "=")
	if inline {
		return name + "="
	}
	return name
}

func guardArgs(saved, live, raw any, path string) error {
	a, _ := saved.([]any)
	b, _ := live.([]any)
	values, _ := raw.([]any)
	if len(a) != len(b) {
		return fmt.Errorf("changed layout at %s[%d]", path, min(len(a), len(b)))
	}
	for i, x := range values {
		if flagName(a[i]) != flagName(x) {
			return fmt.Errorf("changed flag at %s[%d]", path, i)
		}
	}
	return nil
}

func guardLayout(saved, live, raw map[string]any, path string) error {
	protected := containsMarker(saved) || containsMarker(live)
	for _, fields := range []map[string]any{saved, live} {
		for key := range fields {
			if ruleList(key) && (containsMarker(saved[key]) || containsMarker(live[key])) && !reflect.DeepEqual(saved[key], live[key]) {
				return fmt.Errorf("changed masked permission rules at %s.%s", path, key)
			}
			if strings.EqualFold(key, "args") {
				if err := guardArgs(saved[key], live[key], raw[key], path+"."+key); err != nil {
					return err
				}
			} else if !strings.EqualFold(key, "command") && !strings.EqualFold(key, "url") {
				continue
			}
			if protected && !reflect.DeepEqual(saved[key], live[key]) {
				return fmt.Errorf("changed destination or layout at %s.%s", path, key)
			}
		}
	}
	return nil
}

// Compare filtered values so rotating a credential does not change its destination.
func guardSecrets(old, current, raw any, path string) error {
	switch live := current.(type) {
	case map[string]any:
		saved, _ := old.(map[string]any)
		original, _ := raw.(map[string]any)
		if err := guardLayout(saved, live, original, path); err != nil {
			return err
		}
		for k, x := range live {
			if err := guardSecrets(saved[k], x, original[k], path+"."+k); err != nil {
				return err
			}
		}
	case []any:
		saved, _ := old.([]any)
		original, _ := raw.([]any)
		for i, x := range live {
			var prior any
			if i < len(saved) {
				prior = saved[i]
			}
			if err := guardSecrets(prior, x, original[i], fmt.Sprintf("%s[%d]", path, i)); err != nil {
				return err
			}
		}
	case string:
		prior, _ := old.(string)
		if hasMarker(live) && !hasMarker(prior) {
			return fmt.Errorf("unmatched live secret at %s", path)
		}
	}
	return nil
}
