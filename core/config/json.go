package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"unicode/utf8"
)

// decodeJSON is the only reader of JSON files in this package. It refuses a
// repeated key: decoders keep one of the values, and the other would be lost
// or would escape the check for secrets.
func decodeJSON(data []byte) (any, error) {
	if !utf8.Valid(data) {
		return nil, errors.New("invalid JSON: not UTF-8 text")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	value, err := decodeValue(dec)
	if err == nil {
		if _, err = dec.Token(); err == io.EOF {
			return value, nil
		}
		err = errors.New("more than one value")
	}
	// The decoder's own message can quote the content.
	var repeated repeatedKey
	if errors.As(err, &repeated) {
		return nil, err
	}
	return nil, fmt.Errorf("invalid JSON on line %d", 1+bytes.Count(data[:dec.InputOffset()], []byte("\n")))
}

type repeatedKey struct{}

func (e repeatedKey) Error() string { return "invalid JSON: an object repeats a key" }

func decodeValue(dec *json.Decoder) (any, error) {
	token, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch token {
	case json.Delim('{'):
		object := map[string]any{}
		for dec.More() {
			key, err := dec.Token()
			if err != nil {
				return nil, err
			}
			name, _ := key.(string)
			if _, seen := object[name]; seen {
				return nil, repeatedKey{}
			}
			if object[name], err = decodeValue(dec); err != nil {
				return nil, err
			}
		}
		_, err = dec.Token()
		return object, err
	case json.Delim('['):
		items := []any{}
		for dec.More() {
			item, err := decodeValue(dec)
			if err != nil {
				return nil, err
			}
			items = append(items, item)
		}
		_, err = dec.Token()
		return items, err
	}
	return token, nil
}

func encodeJSON(value any) ([]byte, error) {
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	err := enc.Encode(value)
	return out.Bytes(), err
}
