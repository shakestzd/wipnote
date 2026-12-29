package definition

import (
	"reflect"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/internal/cloudenv/needs"
)

// ownNeeds are what package needs reads from this repository.
func ownNeeds() needs.Needs {
	return needs.Needs{
		Name:      "wipnote",
		CloneURL:  "https://github.com/shakestzd/wipnote",
		Go:        []needs.GoModule{{Dir: ".", Version: "1.25.0"}, {Dir: "core", Version: "1.25.0"}},
		NPM:       []string{"mods"},
		Packages:  []string{"ripgrep", "shellcheck"},
		Variables: []needs.Variable{{Name: "GOTMPDIR", Value: "/var/tmp/wipnote-test", Folder: true}},
	}
}

// The steps do the work of the hand-written script, in its order: the folder
// GOTMPDIR names comes first, because Go fails without it.
func TestDeriveThisRepository(t *testing.T) {
	d, refused := Derive(ownNeeds())
	if len(refused) > 0 {
		t.Errorf("refused %q", refused)
	}
	want := Definition{
		Name:    "wipnote",
		Network: NetworkLimited,
		Variables: map[string]string{
			"GOTMPDIR":                "/var/tmp/wipnote-test",
			"BASH_DEFAULT_TIMEOUT_MS": "600000",
			"BASH_MAX_TIMEOUT_MS":     "1800000",
		},
		Steps: []Command{
			{Name: "gotmpdir", Run: "mkdir -p /var/tmp/wipnote-test"},
			{Name: "apt", Run: "apt-get update -qq && apt-get install -y -qq ripgrep shellcheck"},
			{Name: "clone", Run: `git clone -q --depth 1 https://github.com/shakestzd/wipnote "$CHECKOUT"`},
			{Name: "go-mod-root", Dir: ".", Run: "go mod download"},
			{Name: "go-mod-core", Dir: "core", Run: "go mod download"},
			{Name: "npm-mods", Dir: "mods", Run: "npm ci --ignore-scripts"},
			{Name: "wipnote", Dir: ".", Run: "WIPNOTE_BIN_DIR=/usr/local/bin WIPNOTE_SETUP_STRICT=1 bash scripts/cloud-env-setup.sh"},
		},
		Checks: []Command{
			{Name: "gotmpdir", Run: `test -d "$GOTMPDIR"`},
			{Name: "apt", Run: "dpkg -s ripgrep shellcheck >/dev/null"},
			{Name: "go-mod-root", Dir: ".", Run: "GOPROXY=off go mod download"},
			{Name: "go-mod-core", Dir: "core", Run: "GOPROXY=off go mod download"},
			{Name: "npm-mods", Dir: "mods", Run: "npm ci --offline --ignore-scripts"},
			{Name: "wipnote", Run: "wipnote version"},
		},
	}
	if !reflect.DeepEqual(d, want) {
		t.Errorf("got  %+v\nwant %+v", d, want)
	}
	if err := d.Validate(); err != nil {
		t.Error(err)
	}
}

func runs(commands []Command) map[string]string {
	out := map[string]string{}
	for _, c := range commands {
		out[c.Name] = c.Run
	}
	return out
}

// Any other project has no copy of the installer, so its step fetches it.
func TestDeriveFetchesTheInstallerForAnotherProject(t *testing.T) {
	d, _ := Derive(needs.Needs{Name: "app", CloneURL: "https://github.com/acme/app", Go: []needs.GoModule{{Dir: "a/b c"}},
		Installs: []needs.Command{{Dir: "a", Run: "go install example.com/lint@v1"}}, Hosts: []string{"npm.acme.dev"}})
	steps := runs(d.Steps)
	if got := steps["wipnote"]; !strings.Contains(got, `git clone -q --depth 1 https://github.com/shakestzd/wipnote "$src"`) ||
		!strings.Contains(got, `bash "$src/scripts/cloud-env-setup.sh"`) {
		t.Errorf("wipnote step = %q", got)
	}
	if got := steps["go-install-example.com-lint-v1"]; got != "go install example.com/lint@v1" {
		t.Errorf("steps = %v", steps)
	}
	if steps["go-mod-a-b-c"] == "" || steps["apt"] != "" || !reflect.DeepEqual(d.Hosts, []string{"npm.acme.dev"}) {
		t.Errorf("got %+v", d)
	}
	if err := d.Validate(); err != nil {
		t.Error(err)
	}
}

func TestDeriveWithoutACloneAddressLeavesOutCheckoutSteps(t *testing.T) {
	n := ownNeeds()
	n.Name, n.CloneURL = "my app!", ""
	d, refused := Derive(n)
	for _, s := range d.Steps {
		if s.Dir != "" || s.Name == "clone" {
			t.Errorf("step %+v needs a checkout", s)
		}
	}
	if len(refused) != 1 || !strings.Contains(refused[0], "origin") {
		t.Errorf("refused = %q, want one note about the origin", refused)
	}
	if err := d.Validate(); err != nil {
		t.Error(err)
	}
}

func TestDeriveLeavesOutSecretsAndNamesThem(t *testing.T) {
	n := ownNeeds()
	n.Variables = append(n.Variables, needs.Variable{Name: "POSTGRES_PASSWORD", Value: "hunter2"}, needs.Variable{Name: "ODD", Value: "a\nb"})
	n.Installs = []needs.Command{{Dir: ".", Run: "pip install --index-url https://me:hunter2@pypi.acme.dev x"}}
	d, refused := Derive(n)
	notes := strings.Join(refused, "\n")
	if !strings.Contains(notes, "POSTGRES_PASSWORD") || !strings.Contains(notes, "ODD") || !strings.Contains(notes, "pip install") || strings.Contains(notes, "hunter2") {
		t.Errorf("refused = %q", refused)
	}
	if err := d.Validate(); err != nil {
		t.Error(err)
	}
}

func TestDeriveGivesEveryStepItsOwnName(t *testing.T) {
	n := ownNeeds()
	n.Go = []needs.GoModule{{Dir: "a-b"}, {Dir: "a/b"}}
	n.Installs = []needs.Command{{Dir: "x", Run: "pip install y"}, {Dir: "z", Run: "pip install y"}, {Dir: "z", Run: "pip install y"}}
	d, _ := Derive(n)
	if err := d.Validate(); err != nil {
		t.Error(err)
	}
	steps := names(d.Steps)
	if !strings.Contains(steps, "go-mod-a-b go-mod-a-b-2 ") || !strings.Contains(steps, "pip-install-y pip-install-y-2 wipnote") {
		t.Errorf("steps = %s", steps)
	}
}
