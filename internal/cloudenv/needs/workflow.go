package needs

import (
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// tempFolder is where a cloud environment keeps what CI puts in runner.temp.
const tempFolder = "/var/tmp"

// workflow is the part of a GitHub Actions workflow that says what the
// checks need.
type workflow struct {
	On       yaml.Node         `yaml:"on"`
	Env      map[string]string `yaml:"env"`
	Defaults runDefaults       `yaml:"defaults"`
	Jobs     map[string]job    `yaml:"jobs"`
}

type job struct {
	Env      map[string]string `yaml:"env"`
	Defaults runDefaults       `yaml:"defaults"`
	Steps    []step            `yaml:"steps"`
}

type step struct {
	Name string            `yaml:"name"`
	Run  string            `yaml:"run"`
	Dir  string            `yaml:"working-directory"`
	Env  map[string]string `yaml:"env"`
}

type runDefaults struct {
	Run struct {
		Dir string `yaml:"working-directory"`
	} `yaml:"run"`
}

// readWorkflows reads the workflows that check a change.
func (r *reader) readWorkflows() error {
	for _, pattern := range []string{"*.yml", "*.yaml"} {
		files, err := fs.Glob(r.root, ".github/workflows/"+pattern)
		if err != nil {
			return fmt.Errorf("list the CI workflows: %w", err)
		}
		for _, file := range files {
			body, err := fs.ReadFile(r.root, file)
			if err != nil {
				return fmt.Errorf("read the CI workflow: %w", err)
			}
			var w workflow
			if err := yaml.Unmarshal(body, &w); err != nil {
				return fmt.Errorf("%s: %w", file, err)
			}
			if w.checksChanges() {
				r.readWorkflow(path.Base(file), w)
			}
		}
	}
	return nil
}

// checksChanges reports whether the workflow runs for a pull request or for a
// push to a branch. A push limited to tags is a release.
func (w workflow) checksChanges() bool {
	var events map[string]yaml.Node
	if w.On.Kind != yaml.MappingNode {
		var names []string
		if w.On.Kind == yaml.ScalarNode {
			names = []string{w.On.Value}
		} else if w.On.Decode(&names) != nil {
			return false
		}
		return slices.Contains(names, "pull_request") || slices.Contains(names, "push")
	}
	if w.On.Decode(&events) != nil {
		return false
	}
	push, onPush := events["push"]
	var limits map[string]yaml.Node
	if onPush && push.Decode(&limits) == nil {
		_, tags := limits["tags"]
		_, branches := limits["branches"]
		onPush = branches || !tags
	}
	_, onPull := events["pull_request"]
	return onPull || onPush
}

func (r *reader) readWorkflow(file string, w workflow) {
	r.readEnv(file, w.Env)
	for _, name := range slices.Sorted(maps.Keys(w.Jobs)) {
		j := w.Jobs[name]
		r.readEnv(file, j.Env)
		for _, s := range j.Steps {
			dir := path.Clean(firstOf(s.Dir, j.Defaults.Run.Dir, w.Defaults.Run.Dir, "."))
			r.readRun(file, dir, s)
			r.readEnv(file, s.Env)
		}
	}
}

func firstOf(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// readEnv records the variables that CI sets to a plain value.
func (r *reader) readEnv(file string, env map[string]string) {
	for _, name := range slices.Sorted(maps.Keys(env)) {
		value := strings.ReplaceAll(env[name], "${{ runner.temp }}", tempFolder)
		if strings.Contains(value, "${{") {
			// GitHub's own token: each cloud environment has its GitHub access.
			if !strings.Contains(value, "secrets.GITHUB_TOKEN") && !strings.Contains(value, "github.token") {
				r.uncovered("%s: %s, which CI sets from an expression", file, name)
			}
			continue
		}
		v := Variable{Name: name, Value: value, Folder: value != env[name]}
		i := slices.IndexFunc(r.needs.Variables, func(have Variable) bool { return have.Name == name })
		switch {
		case i < 0:
			r.needs.Variables = append(r.needs.Variables, v)
		case r.needs.Variables[i] != v:
			r.uncovered("%s: a second value of %s", file, name)
		}
	}
}
