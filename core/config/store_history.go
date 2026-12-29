package config

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
	"time"
)

type Version struct {
	ID      string
	Time    time.Time
	Message string
	Source  string
}

// Log returns newest first. A nonpositive limit returns all versions.
func (s *Store) Log(filter string, limit int) ([]Version, error) {
	args := []string{"log", "--all", "-z", "--format=%H%x00%ct%x00%B"}
	if limit > 0 {
		args = append(args, "-n", strconv.Itoa(limit))
	}
	if filter != "" {
		args = append(args, "--", filter)
	}
	out, err := s.git(nil, args...)
	if err != nil {
		return nil, err
	}
	fields := bytes.Split(out, []byte{0})
	var versions []Version
	for len(fields) >= 3 {
		sec, err := strconv.ParseInt(string(fields[1]), 10, 64)
		if err != nil {
			return nil, err
		}
		body := strings.TrimSpace(string(fields[2]))
		message, source := "", ""
		if i := strings.LastIndex(body, "Source: "); i >= 0 {
			message, source = strings.TrimSpace(body[:i]), body[i+8:]
		} else {
			message = body
		}
		versions = append(versions, Version{string(fields[0]), time.Unix(sec, 0), message, source})
		fields = fields[3:]
	}
	return versions, nil
}

// Diff compares a with b, or with the working tree when b is empty.
func (s *Store) Diff(a, b, filter string) (string, error) {
	if a == "" || strings.HasPrefix(a, "-") || strings.HasPrefix(b, "-") {
		return "", fmt.Errorf("invalid version")
	}
	args := []string{"diff", "--no-ext-diff", a}
	if b != "" {
		args = append(args, b)
	}
	args = append(args, "--")
	if filter != "" {
		args = append(args, filter)
	}
	out, err := s.git(nil, args...)
	return string(out), err
}

func (s *Store) Get(version, name string) ([]byte, error) {
	if _, err := storeScope(name); err != nil {
		return nil, err
	}
	if version == "" || strings.HasPrefix(version, "-") {
		return nil, fmt.Errorf("invalid version")
	}
	return s.git(nil, "cat-file", "blob", version+":"+name)
}
