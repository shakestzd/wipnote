// Package needs reads what a project's checks need from the project's own
// files: Go modules, npm packages, CI workflows and shell scripts. It only
// reads; package definition turns the result into an environment.
package needs

import (
	"fmt"
	"io/fs"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
)

// Command is a shell command and the project folder it runs in.
type Command struct {
	Dir string
	Run string
}

// GoModule is one Go module: its folder and the Go version it asks for.
type GoModule struct {
	Dir     string
	Version string
}

// Variable is an environment variable that CI sets to a plain value. Folder
// marks a value that names a folder, which must exist before the checks run.
type Variable struct {
	Name   string
	Value  string
	Folder bool
}

// Needs is what a project's checks need. Dirs are slash paths relative to the
// project root, "." for the root itself.
type Needs struct {
	Name      string // the project's name
	CloneURL  string // https address without credentials, "" when there is none
	Go        []GoModule
	NPM       []string // folders whose package-lock.json npm ci can install
	Packages  []string // apt packages
	Installs  []Command
	Variables []Variable
	Hosts     []string // hosts outside the usual package registries
	Uncovered []string // what was seen and not understood, for the person
}

// Read collects the needs of the project whose files are in root. folder is
// the project's folder name and remote its git origin, which may be "".
func Read(root fs.FS, folder, remote string) (Needs, error) {
	r := reader{root: root, needs: Needs{Name: folder}}
	r.readRemote(remote)
	if err := fs.WalkDir(root, ".", r.visit); err != nil {
		return Needs{}, fmt.Errorf("read the project's files: %w", err)
	}
	if err := r.readWorkflows(); err != nil {
		return Needs{}, err
	}
	n := r.needs
	slices.SortFunc(n.Go, func(a, b GoModule) int { return strings.Compare(a.Dir, b.Dir) })
	slices.SortFunc(n.Variables, func(a, b Variable) int { return strings.Compare(a.Name, b.Name) })
	for _, list := range []*[]string{&n.NPM, &n.Packages, &n.Hosts} {
		slices.Sort(*list)
		*list = slices.Compact(*list)
	}
	return n, nil
}

// reader carries the needs found so far through the walk.
type reader struct {
	root  fs.FS
	needs Needs
}

func (r *reader) uncovered(format string, args ...any) {
	if note := fmt.Sprintf(format, args...); !slices.Contains(r.needs.Uncovered, note) {
		r.needs.Uncovered = append(r.needs.Uncovered, note)
	}
}

// addHost records a host unless every cloud environment reaches it already.
func (r *reader) addHost(host string) {
	if host != "" && !slices.Contains(usualHosts, host) {
		r.needs.Hosts = append(r.needs.Hosts, host)
	}
}

// usualHosts are the hosts a clone URL or an npm lock file names that both
// Claude and Codex allow together with the package registries.
var usualHosts = []string{"github.com", "codeload.github.com", "registry.npmjs.org", "registry.yarnpkg.com"}

var scpRemote = regexp.MustCompile(`^(?:[^@/:]+@)?([^/:]+):([^/].*)$`)

// readRemote takes the project's name and clone address from its git origin.
// The address is https and carries no user or password.
func (r *reader) readRemote(remote string) {
	if m := scpRemote.FindStringSubmatch(remote); m != nil && !strings.Contains(remote, "://") {
		remote = "https://" + m[1] + "/" + m[2]
	}
	u, err := url.Parse(remote)
	if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "ssh") {
		return
	}
	clone := url.URL{Scheme: "https", Host: u.Host, Path: u.Path}
	if u.Scheme == "ssh" {
		clone.Host = u.Hostname() // the port is ssh's, not https's
	}
	r.needs.CloneURL = clone.String()
	r.needs.Name = strings.TrimSuffix(path.Base(u.Path), ".git")
	r.addHost(u.Hostname())
}
