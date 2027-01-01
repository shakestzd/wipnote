// Package definition holds the one definition of a project's cloud
// environment: its data, its checks, how it follows from the project's needs,
// and how a second run keeps a person's edits.
package definition

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"

	"gopkg.in/yaml.v3"
)

// Command is a named shell command. Dir is a folder of the project's checkout
// ("." for its root); without one the command needs no checkout.
type Command struct {
	Name string `yaml:"name"`
	Dir  string `yaml:"dir,omitempty"`
	Run  string `yaml:"run"`
}

// Definition is a cloud environment, for any target.
type Definition struct {
	Name      string            `yaml:"name"`
	Network   string            `yaml:"network"`
	Hosts     []string          `yaml:"hosts"` // allowed besides the package registries, when limited
	Variables map[string]string `yaml:"variables"`
	Steps     []Command         `yaml:"steps"`  // the setup script runs them in order
	Checks    []Command         `yaml:"checks"` // each succeeds in an environment that works
}

// Network levels.
const (
	NetworkNone    = "none"
	NetworkLimited = "limited" // the package registries and Hosts
	NetworkFull    = "full"
)

// File is the stored definition: the one in use, which a person may edit, and
// the one the project's files last called for. The second tells Merge which
// parts of the first are a person's.
type File struct {
	CodexEnvironment  string `yaml:"codex_environment,omitempty"`
	ClaudeEnvironment string `yaml:"claude_environment,omitempty"`
	Definition        `yaml:",inline"`
	Generated         Definition `yaml:"generated"`
}

const fileHeader = `# The project's cloud environment, written by "wipnote cloud env write".
# Edit anything above "generated": the next write keeps your edits, but not
# your comments. Put no secrets here. Anyone who uses the environment can read it.
# network is none, limited (package registries and hosts) or full. A step or
# check with a dir runs in that folder of the project's checkout.
# "generated" is what the project's files last called for. Do not edit it.
`

// Marshal is the file's stored form.
func (f File) Marshal() ([]byte, error) {
	var out bytes.Buffer
	out.WriteString(fileHeader)
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	if err := enc.Encode(f); err != nil {
		return nil, fmt.Errorf("encode the cloud environment: %w", err)
	}
	return out.Bytes(), nil
}

// yamlExcerpt is the piece of a value that a YAML type error quotes.
var yamlExcerpt = regexp.MustCompile("(?s) `.*?`")

// Parse reads a stored file. Its errors name lines and fields, never values.
func Parse(data []byte) (File, error) {
	var f File
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&f); err != nil {
		return File{}, errors.New(yamlExcerpt.ReplaceAllString(err.Error(), ""))
	}
	return f, nil
}
