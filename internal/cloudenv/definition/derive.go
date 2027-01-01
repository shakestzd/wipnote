package definition

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/shakestzd/wipnote/core/usage"
	"github.com/shakestzd/wipnote/internal/cloudenv/needs"
)

const (
	wipnoteRepo = "https://github.com/shakestzd/wipnote"
	asRoot      = "as_root "

	// The installer pins the release. The setup helper checks PATH.
	installWipnote = "install_wipnote "
	installerPath  = "scripts/cloud-env-setup.sh"
)

// Derive turns a project's needs into a definition. The second result names
// what it left out because the definition may not hold it.
func Derive(n needs.Needs) (Definition, []string) {
	b := builder{checkout: n.CloneURL != ""}
	b.d = Definition{
		Name:    slug(n.Name),
		Network: NetworkLimited,
		Hosts:   n.Hosts,
		// Claude Code stops a command after two minutes by default. A first
		// full test run takes longer.
		Variables: map[string]string{"BASH_DEFAULT_TIMEOUT_MS": "600000", "BASH_MAX_TIMEOUT_MS": "1800000"},
	}
	b.addVariables(n.Variables)
	b.addPackages(n.Packages)
	b.addCheckout(n)
	b.addWipnote(n)
	return b.d, b.refused
}

type builder struct {
	d        Definition
	checkout bool // the steps can clone the project
	refused  []string
}

func (b *builder) refuse(format string, args ...any) {
	b.refused = append(b.refused, fmt.Sprintf(format, args...))
}

func (b *builder) step(name, dir, run string) {
	b.d.Steps = append(b.d.Steps, Command{Name: name, Dir: dir, Run: run})
}

func (b *builder) check(name, dir, run string) {
	b.d.Checks = append(b.d.Checks, Command{Name: name, Dir: dir, Run: run})
}

func (b *builder) addVariables(variables []needs.Variable) {
	for _, v := range variables {
		if err := checkVariable(v.Name, v.Value); err != nil {
			b.refuse("%v", err)
			continue
		}
		b.d.Variables[v.Name] = v.Value
		if v.Folder {
			name := slug(strings.ToLower(v.Name))
			b.step(name, "", "mkdir -p "+ShellWord(v.Value))
			b.check(name, "", `test -d "$`+v.Name+`"`)
		}
	}
}

// NeedsSetupUpdate reports when write would switch a generated command
// to a setup helper. Merge preserves edits, including deleted steps.
func (f File) NeedsSetupUpdate(derived Definition) bool {
	next, _ := Merge(f, derived)
	steps := commandEntries(next.Steps)
	helpers := map[string]string{"apt": asRoot, "wipnote": installWipnote}
	for _, step := range f.Steps {
		helper, ok := helpers[step.Name]
		if !ok || strings.Contains(step.Run, helper) {
			continue
		}
		if i := find(steps, step.Name); i >= 0 && strings.Contains(steps[i].value.Run, helper) {
			return true
		}
	}
	return false
}

func (b *builder) addPackages(packages []string) {
	if len(packages) == 0 {
		return
	}
	list := strings.Join(packages, " ")
	b.step("apt", "", asRoot+"apt-get update -qq && "+asRoot+"apt-get install -y -qq "+list)
	b.check("apt", "", "dpkg -s "+list+" >/dev/null")
}

// addCheckout adds the steps that need the project's files. They fill the
// download caches, which a new session's own checkout then uses.
func (b *builder) addCheckout(n needs.Needs) {
	if !b.checkout {
		b.refuse("the steps that need the project's files: its git origin has no address to clone")
		return
	}
	b.step("clone", "", "git clone -q --depth 1 "+ShellWord(n.CloneURL)+` "$CHECKOUT"`)
	for _, m := range n.Go {
		// This also downloads the Go version that go.mod asks for.
		name := b.freeName("go-mod-" + dirSlug(m.Dir))
		b.step(name, m.Dir, "go mod download")
		b.check(name, m.Dir, "GOPROXY=off go mod download")
	}
	for _, dir := range n.NPM {
		name := b.freeName("npm-" + dirSlug(dir))
		b.step(name, dir, "npm ci --ignore-scripts")
		b.check(name, dir, "npm ci --offline --ignore-scripts")
	}
	for _, c := range n.Installs {
		if looksSecret(c.Run) {
			b.refuse("a %s command in CI, which looks like it holds a secret", strings.Join(strings.Fields(c.Run)[:2], " "))
			continue
		}
		b.addInstall(c)
	}
}

// addInstall copies an install command that CI runs, once for each folder.
func (b *builder) addInstall(c needs.Command) {
	if !slices.ContainsFunc(b.d.Steps, func(s Command) bool { return s.Dir == c.Dir && s.Run == c.Run }) {
		b.step(b.freeName(slug(c.Run)), c.Dir, c.Run)
	}
}

// freeName is name, or name with a number when a step has it already.
func (b *builder) freeName(name string) string {
	free := name
	for i := 2; find(commandEntries(b.d.Steps), free) >= 0; i++ {
		free = fmt.Sprintf("%s-%d", name, i)
	}
	return free
}

// addWipnote installs wipnote from the project's own checkout when that has
// the installer, and from a fresh copy of wipnote's repository otherwise.
func (b *builder) addWipnote(n needs.Needs) {
	if strings.TrimSuffix(n.CloneURL, ".git") == wipnoteRepo {
		b.step("wipnote", ".", installWipnote+installerPath)
	} else {
		b.step("wipnote", "", `src="$(mktemp -d)" && trap 'rm -rf "$src"' EXIT && git clone -q --depth 1 `+
			wipnoteRepo+` "$src" && `+installWipnote+`"$src/`+installerPath+`"`)
	}
	b.check("wipnote", "", "wipnote version")
}

var (
	notNameChar = regexp.MustCompile(`[^A-Za-z0-9._]+`)
	plainWord   = regexp.MustCompile(`^[A-Za-z0-9_./:@%+=,-]+$`)
)

// slug makes text fit for a command's name.
func slug(text string) string {
	if s := strings.Trim(notNameChar.ReplaceAllString(text, "-"), "-._"); s != "" {
		return s
	}
	return "x"
}

func dirSlug(dir string) string {
	if dir == "." {
		return "root"
	}
	return slug(dir)
}

// ShellWord is word as one shell word, quoted only when it needs it.
func ShellWord(word string) string {
	if plainWord.MatchString(word) {
		return word
	}
	return usage.ShellQuote(word)
}
