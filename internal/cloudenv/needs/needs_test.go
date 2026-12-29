package needs

import (
	"os"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
)

// project builds an in-memory project from path and content pairs.
func project(files map[string]string) fstest.MapFS {
	root := fstest.MapFS{}
	for path, body := range files {
		root[path] = &fstest.MapFile{Data: []byte(body)}
	}
	return root
}

func read(t *testing.T, files map[string]string) Needs {
	t.Helper()
	n, err := Read(project(files), "app", "https://github.com/acme/app")
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func equal(t *testing.T, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s = %#v, want %#v", what, got, want)
	}
}

func TestReadFindsEveryGoModuleButNoFixture(t *testing.T) {
	n := read(t, map[string]string{
		"go.mod":                      "module a\n\ngo 1.25.0\n",
		"core/go.mod":                 "module b\n\ngo 1.24\n\ntoolchain go1.25.3\n",
		"api/v2/go.mod":               "module c\n",
		"evals/fixture/go.mod":        "module d\ngo 1.1\n",
		"x/testdata/go.mod":           "module e\ngo 1.1\n",
		"vendor/y/go.mod":             "module f\ngo 1.1\n",
		".claude/worktrees/wt/go.mod": "module g\ngo 1.1\n",
		"_build/go.mod":               "module h\ngo 1.1\n",
		"sub/.git":                    "gitdir: elsewhere\n",
		"sub/go.mod":                  "module i\ngo 1.1\n",
	})
	equal(t, "Go", n.Go, []GoModule{{".", "1.25.0"}, {"api/v2", ""}, {"core", "1.25.3"}})
}

func TestReadFindsNPMPackages(t *testing.T) {
	deps := `{"devDependencies": {"x": "1"}}`
	n := read(t, map[string]string{
		"web/package.json":             deps,
		"web/package-lock.json":        `{"packages": {"a": {"resolved": "https://registry.npmjs.org/a"}, "b": {"resolved": "https://npm.acme.dev/b"}}}`,
		"web/packages/ui/package.json": deps,
		"site/package.json":            deps,
		"site/yarn.lock":               "",
		"marker/package.json":          `{"type": "module"}`,
	})
	equal(t, "NPM", n.NPM, []string{"web"})
	equal(t, "Hosts", n.Hosts, []string{"npm.acme.dev"})
	equal(t, "Uncovered", n.Uncovered, []string{"site/package.json has no package-lock.json beside it"})
}

func TestReadNamesTheBrokenPackageJSON(t *testing.T) {
	_, err := Read(project(map[string]string{"web/package.json": "{"}), "app", "")
	if err == nil || !strings.Contains(err.Error(), "web/package.json") {
		t.Fatalf("err = %v, want one that names web/package.json", err)
	}
}

const checksWorkflow = `
on: [pull_request]
env:
  MODE: test
defaults:
  run: {working-directory: api}
jobs:
  b:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v6
      - run: |
          # sudo apt-get install -y commented
          sudo DEBIAN_FRONTEND=noninteractive apt-get update && sudo apt-get -y install \
            ripgrep --no-install-recommends jq
          go install example.com/lint@v1
      - name: Install protoc
        run: curl -fsSL https://example.com/protoc | sh
      - run: npm ci
      - run: pip install "ruff>=1"
      - working-directory: core
        run: pip install ruff
        env:
          GOTMPDIR: ${{ runner.temp }}/app-test
          RETRIES: 3
          API_TOKEN: ${{ secrets.API_TOKEN }}
          GH_TOKEN: ${{ secrets.GITHUB_TOKEN }}
          MODE: other
`

func TestReadTakesInstallStepsAndVariablesFromCI(t *testing.T) {
	n := read(t, map[string]string{".github/workflows/ci.yml": checksWorkflow})
	equal(t, "Packages", n.Packages, []string{"jq", "ripgrep"})
	equal(t, "Installs", n.Installs, []Command{{"api", "go install example.com/lint@v1"}, {"core", "pip install ruff"}})
	equal(t, "Variables", n.Variables, []Variable{
		{Name: "GOTMPDIR", Value: "/var/tmp/app-test", Folder: true},
		{Name: "MODE", Value: "test"},
		{Name: "RETRIES", Value: "3"},
	})
	equal(t, "Uncovered", n.Uncovered, []string{
		`ci.yml: the install step "Install protoc"`,
		"ci.yml: a pip install command",
		"ci.yml: API_TOKEN, which CI sets from an expression",
		"ci.yml: a second value of MODE",
	})
}

func TestReadSkipsWorkflowsThatCheckNothing(t *testing.T) {
	step := "\njobs: {a: {steps: [{run: apt-get install -y jq}]}}\n"
	for on, want := range map[string]bool{
		"on: pull_request":                       true,
		"on: {pull_request: {branches: [main]}}": true,
		"on: {push: {branches: [main]}}":         true,
		"on: push":                               true,
		"on: {push: {tags: ['v*']}}":             false,
		"on: {schedule: [{cron: '0 0 * * *'}]}":  false,
		"on: [workflow_dispatch]":                false,
	} {
		n := read(t, map[string]string{".github/workflows/x.yaml": on + step})
		if got := len(n.Packages) == 1; got != want {
			t.Errorf("%s: read = %v, want %v", on, got, want)
		}
	}
}

func TestReadNamesTheBrokenWorkflow(t *testing.T) {
	_, err := Read(project(map[string]string{".github/workflows/ci.yml": "jobs: ["}), "app", "")
	if err == nil || !strings.Contains(err.Error(), ".github/workflows/ci.yml") {
		t.Fatalf("err = %v, want one that names the workflow", err)
	}
}

// GitHub's runners have shellcheck and a cloud image does not, so no CI step
// names it. A directive in a script shows that the project uses it.
func TestReadNeedsShellcheckForItsDirectives(t *testing.T) {
	n := read(t, map[string]string{"scripts/a.sh": "#!/bin/sh\n  # shellcheck disable=SC2034\nx=1\n"})
	equal(t, "Packages", n.Packages, []string{"shellcheck"})
	n = read(t, map[string]string{"scripts/a.sh": "echo shellcheck\n"})
	equal(t, "Packages", n.Packages, []string(nil))
}

func TestReadTurnsTheRemoteIntoAPlainAddress(t *testing.T) {
	for _, tc := range []struct {
		remote, url, name string
		hosts             []string
	}{
		{"https://github.com/acme/tool.git", "https://github.com/acme/tool.git", "tool", nil},
		{"https://me:pass@github.com/acme/tool", "https://github.com/acme/tool", "tool", nil},
		{"git@github.com:acme/tool.git", "https://github.com/acme/tool.git", "tool", nil},
		{"ssh://git@git.acme.dev:22/acme/tool", "https://git.acme.dev/acme/tool", "tool", []string{"git.acme.dev"}},
		{"/srv/git/tool", "", "app", nil},
		{"", "", "app", nil},
	} {
		n, err := Read(project(nil), "app", tc.remote)
		if err != nil {
			t.Fatal(err)
		}
		if n.CloneURL != tc.url || n.Name != tc.name || !reflect.DeepEqual(n.Hosts, tc.hosts) {
			t.Errorf("%s: got %q %q %q, want %q %q %q", tc.remote, n.CloneURL, n.Name, n.Hosts, tc.url, tc.name, tc.hosts)
		}
	}
}

// The first fixture is this repository.
func TestReadThisRepository(t *testing.T) {
	n, err := Read(os.DirFS("../../.."), "wipnote", "https://github.com/shakestzd/wipnote")
	if err != nil {
		t.Fatal(err)
	}
	var dirs []string
	for _, m := range n.Go {
		dirs = append(dirs, m.Dir)
	}
	equal(t, "Go", dirs, []string{".", "core", "observe", "plan", "port"})
	equal(t, "NPM", n.NPM, []string{"mods"})
	equal(t, "Packages", n.Packages, []string{"ripgrep", "shellcheck"})
	equal(t, "Variables", n.Variables, []Variable{{Name: "GOTMPDIR", Value: "/var/tmp/wipnote-test", Folder: true}})
}

// A copied command runs in the step's folder. After a cd, or in a folder only
// CI knows, that folder is unknown.
func TestReadCopiesNoInstallFromAnUnknownFolder(t *testing.T) {
	n := read(t, map[string]string{".github/workflows/ci.yml": `
on: push
jobs:
  a:
    steps:
      - run: cd web && pip install -r requirements.txt && sudo apt-get install jq
      - {run: go install ./cmd/x, working-directory: "${{ matrix.dir }}"}
      - {run: cargo install y, working-directory: ../other}
`})
	equal(t, "Installs", n.Installs, []Command(nil))
	equal(t, "Packages", n.Packages, []string{"jq"})
	equal(t, "Uncovered", n.Uncovered, []string{"ci.yml: a pip install command", "ci.yml: a go install command", "ci.yml: a cargo install command"})
}

// A workspace root often has no dependency of its own. Its lock file installs
// the packages of every member.
func TestReadFindsAWorkspaceRootWithoutDependencies(t *testing.T) {
	member := `{"dependencies": {"x": "1"}}`
	n := read(t, map[string]string{
		"a/package.json":              `{"workspaces": ["packages/*"]}`,
		"a/package-lock.json":         `{}`,
		"a/packages/ui/package.json":  member,
		"b/package.json":              `{"workspaces": {"packages": ["packages/*"]}}`,
		"b/packages/api/package.json": member,
	})
	equal(t, "NPM", n.NPM, []string{"a"})
	equal(t, "Uncovered", n.Uncovered, []string{"b/package.json has no package-lock.json beside it"})
}

// An option such as --legacy-peer-deps can decide whether npm ci accepts the
// lock file, and the environment runs npm ci without it.
func TestReadNamesNPMInstallsWithArguments(t *testing.T) {
	for command, covered := range map[string]bool{
		"npm ci":                                true,
		"npm ci --ignore-scripts --no-audit":    true,
		"npm install --no-fund":                 true,
		"npm ci --legacy-peer-deps":             false,
		"npm ci --no-audit --install-links":     false,
		"npm install left-pad":                  false,
		`npm ci --registry="https://u:p@r.dev"`: false,
	} {
		n := read(t, map[string]string{".github/workflows/ci.yml": "on: push\njobs: {a: {steps: [{run: '" + command + "'}]}}\n"})
		var want []string
		if !covered {
			want = []string{"ci.yml: the arguments of an " + strings.Join(strings.Fields(command)[:2], " ") + " command"}
		}
		equal(t, command, n.Uncovered, want)
	}
}
