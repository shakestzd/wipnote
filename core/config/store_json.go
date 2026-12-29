package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

const SecretMarker = "<redacted>"

func checkStoreJSON(e StoreEntry) error {
	if !utf8.Valid(e.Content) || !json.Valid(e.Content) {
		if strings.HasSuffix(strings.ToLower(e.Path), ".json") {
			return fmt.Errorf("invalid JSON in %s", e.Path)
		}
		return nil
	}
	d := json.NewDecoder(bytes.NewReader(e.Content))
	d.UseNumber()
	return scanStoreValue(d, e.Path, "")
}

// Walk tokens so a duplicate key cannot hide an earlier unfiltered value.
func scanStoreValue(d *json.Decoder, name, parent string) error {
	token, err := d.Token()
	if err != nil {
		return err
	}
	if rule, ok := token.(string); ok && ruleList(parent) && displayRule(rule) != rule {
		return fmt.Errorf("%s: unfiltered permission rule", name)
	}
	if token != json.Delim('{') && token != json.Delim('[') {
		return nil
	}
	for d.More() {
		key := parent
		if token == json.Delim('{') {
			k, _ := d.Token()
			key = k.(string)
			if strings.EqualFold(parent, "env") || strings.EqualFold(parent, "headers") {
				v, _ := d.Token()
				if v != SecretMarker {
					return fmt.Errorf("%s: unfiltered %s key %q", name, parent, key)
				}
				continue
			}
		}
		if err := scanStoreValue(d, name, key); err != nil {
			return err
		}
	}
	_, err = d.Token()
	return err
}
