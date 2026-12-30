package paths

import (
	"path/filepath"
	"strings"
)

// WorkshopDir holds every project's drafts and small tools, one folder per
// project. It sits beside ProjectsDir and not inside a shadow root: ShadowRootFor
// reads a folder there without a project.json as another project's, and a
// shadow root is a git repo that would track the drafts.
func WorkshopDir() string { return filepath.Join(DataDir(), "workshop") }

// WorkshopProject is the project dir belongs to, as its folder name under
// WorkshopDir and its code root. dir may be a subfolder, a linked worktree or a
// shadow root; all give the main checkout.
//
// The name depends on the path alone, so it never changes with what else
// exists. A path that holds more than letters, digits and separators can encode
// like another one (/a-b, /a/b), so its name carries a suffix.
func WorkshopProject(dir string) (name, codeRoot string) {
	codeRoot = realDir(CodeRoot(dir))
	if main := MainRepoRoot(codeRoot); main != "" {
		codeRoot = main
	} else if owner := StoreOwnerFor(codeRoot); owner != "" {
		codeRoot = realDir(CodeRoot(owner))
	}
	name = encodeProjectPath(codeRoot)
	exact := strings.Count(name, "-") == strings.Count(codeRoot, string(filepath.Separator))
	if !exact || len(name) > maxShadowName {
		name = withSuffix(name, pathSuffix(codeRoot))
	}
	return name, codeRoot
}
