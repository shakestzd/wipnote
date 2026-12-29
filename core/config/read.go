// Package config discovers harness configuration and filters JSON before display.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"unicode/utf8"

	"path/filepath"
	"regexp"
	"strings"
)

var sensitive = regexp.MustCompile("(?i)token|secret|key|password|auth")

// Filter returns redacted JSON for display or version storage.
func Filter(data []byte) ([]byte, error) { return filter(data, false) }

func filter(data []byte, state bool) ([]byte, error) {
	if !utf8.Valid(data) || !json.Valid(data) {
		var raw json.RawMessage
		err := json.Unmarshal(data, &raw)
		var syntax *json.SyntaxError
		if errors.As(err, &syntax) {
			return nil, fmt.Errorf("invalid JSON at byte %d", syntax.Offset)
		}
		return nil, errors.New("invalid JSON")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var value any
	if err := dec.Decode(&value); err != nil {
		return nil, err
	}
	if state {
		obj, ok := value.(map[string]any)
		if !ok {
			return nil, errors.New("expected user state object")
		}
		value = map[string]any{}
		if servers, ok := obj["mcpServers"]; ok {
			value = map[string]any{"mcpServers": servers}
		}
	}
	value = redact(value)
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	err := enc.Encode(value)
	return out.Bytes(), err
}

func ruleList(key string) bool {
	return strings.EqualFold(key, "allow") || strings.EqualFold(key, "deny") || strings.EqualFold(key, "ask")
}

func displayRule(rule string) string {
	tool, args, ok := strings.Cut(rule, "(")
	if !ok {
		return filterText(rule)
	}
	if credentials.MatchString(args) || sensitive.MatchString(args) {
		return tool + "(" + SecretMarker + ")"
	}
	return rule
}

func redactRules(value any) any {
	rules, ok := value.([]any)
	if !ok {
		return redact(value)
	}
	for i, v := range rules {
		if rule, ok := v.(string); ok {
			rules[i] = displayRule(rule)
		} else {
			rules[i] = redact(v)
		}
	}
	return rules
}

func redact(value any) any {
	switch obj := value.(type) {
	case string:
		return filterURL(filterText(obj))
	case []any:
		for i, v := range obj {
			obj[i] = redact(v)
		}
	case map[string]any:
		for k, v := range obj {
			switch {
			case ruleList(k):
				obj[k] = redactRules(v)
			case strings.EqualFold(k, "command"), strings.EqualFold(k, "script"):
				if text, ok := v.(string); ok {
					obj[k] = filterCommand(text)
				} else {
					obj[k] = redact(v)
				}
			case strings.EqualFold(k, "env"), strings.EqualFold(k, "headers"):
				if fields, ok := v.(map[string]any); ok {
					for name := range fields {
						fields[name] = SecretMarker
					}
				} else {
					obj[k] = SecretMarker
				}
			case sensitive.MatchString(k) && !strings.EqualFold(k, "key"):
				obj[k] = SecretMarker
			case strings.EqualFold(k, "key"):
				switch v.(type) {
				case map[string]any, []any:
					obj[k] = redact(v)
				default:
					obj[k] = SecretMarker
				}
			default:
				if args, ok := v.([]any); ok && strings.EqualFold(k, "args") {
					filterArgs(args)
					continue
				}
				obj[k] = redact(v)
			}
		}
	}
	return value
}

func filterArgs(args []any) {
	for i := 0; i < len(args); i++ {
		arg, _ := args[i].(string)
		flag, val, inline := strings.Cut(arg, "=")
		if !strings.HasPrefix(flag, "-") || !sensitive.MatchString(flag) {
			if inline && strings.HasPrefix(flag, "-") {
				args[i] = flag + "=" + redact(val).(string)
			} else {
				args[i] = redact(args[i])
			}
			continue
		}
		if inline {
			args[i] = flag + "=" + SecretMarker
		} else if i+1 < len(args) {
			i++
			args[i] = SecretMarker
		}
	}
}

var assignment = regexp.MustCompile(`(?m)^[ \t]*(?:export[ \t]+)?([a-zA-Z_][a-zA-Z_0-9]*)=[^\r\n]*`)

var inlineAssignment = regexp.MustCompile(`\b([a-zA-Z_][a-zA-Z_0-9]*)=`)
var credentials = regexp.MustCompile(`(?i)\b(?:authorization\s*:|bearer\s+)|://[^/\s]*@`)

func filterText(text string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if credentials.MatchString(line) {
			if u, err := url.Parse(line); err == nil && u.Host != "" && u.User != nil && !strings.ContainsAny(line, " \t") {
				lines[i] = filterURL(line)
			} else {
				lines[i] = SecretMarker
			}
			continue
		}
		for _, m := range inlineAssignment.FindAllStringSubmatchIndex(line, -1) {
			if sensitive.MatchString(line[m[2]:m[3]]) {
				lines[i] = line[:m[3]+1] + SecretMarker
				break
			}
		}
	}
	return strings.Join(lines, "\n")
}

func filterCommand(text string) string {
	lines := strings.Split(filterText(text), "\n")
	for i, line := range lines {
		m := assignment.FindStringSubmatch(line)
		if sensitive.MatchString(line) && !(m != nil && sensitive.MatchString(m[1]) && strings.HasSuffix(line, "="+SecretMarker)) {
			lines[i] = SecretMarker
		}
	}
	return strings.Join(lines, "\n")
}

func filterURL(text string) string {
	u, err := url.Parse(text)
	if err != nil || u.Host == "" {
		return text
	}
	if u.User != nil {
		u.User = url.User(SecretMarker)
	}
	if u.RawQuery != "" {
		parts := strings.Split(u.RawQuery, "&")
		for i, p := range parts {
			name, _, ok := strings.Cut(p, "=")
			if ok {
				parts[i] = name + "=" + url.QueryEscape(SecretMarker)
			}
		}
		u.RawQuery = strings.Join(parts, "&")
	}
	return u.String()
}

func (e Entry) read() ([]byte, error) {
	b, err := e.raw()
	if err != nil {
		return nil, err
	}
	return e.filtered(b)
}

func (e Entry) filtered(b []byte) ([]byte, error) {
	if e.Format == "json" {
		return filter(b, e.Kind == "state")
	}
	if e.Format == "script" || e.Kind == "hook" {
		return []byte(filterCommand(string(b))), nil
	}
	return []byte(filterText(string(b))), nil
}

// Show only reads paths in the inventory.
func Show(home, project, path string) ([]byte, error) {
	if !filepath.IsAbs(path) {
		absolute, err := filepath.Abs(filepath.Join(project, path))
		if err != nil {
			return nil, err
		}
		path = absolute
	}
	entries, err := inventory(home, project)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if e.Path == filepath.Clean(path) {
			return e.read()
		}
	}
	return nil, errors.New("path outside configuration inventory")
}
