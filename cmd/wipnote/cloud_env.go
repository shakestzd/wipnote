package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/shakestzd/wipnote/core/filelock"
	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/internal/cloudenv/definition"
	"github.com/shakestzd/wipnote/internal/cloudenv/needs"
	"github.com/shakestzd/wipnote/internal/cloudenv/target"
	"github.com/shakestzd/wipnote/internal/delegate/cloud"
)

// cloudEnvFile is the definition's name in the project's store.
const cloudEnvFile = cloud.EnvironmentFile

func cloudCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "cloud", Short: "Define the project's cloud environment (cloud env write, show, open, export)"}
	env := &cobra.Command{
		Use:   "env",
		Short: "Write, show, open or export the project's cloud environment",
		Long: `One definition of the project's cloud environment, for Claude, Codex and Antigravity.

The definition is ` + cloudEnvFile + ` in the project's wipnote store. It holds
the name, network level, extra hosts, variables, setup steps and checks.

  1. wipnote cloud env write             read the project, store the definition
  2. wipnote cloud env show              print the steps to create the environment
  3. wipnote cloud env open              show the setup instructions in a local page
  4. wipnote cloud env export <folder>   write the setup script and variables file

` + cloudOpenHelp + `

Create the environment yourself in the cloud app. Put no secrets in the definition. A value that looks like one is refused.`,
	}
	env.AddCommand(cloudEnvWriteCmd(), cloudEnvShowCmd(), cloudEnvOpenCmd(), cloudEnvExportCmd())
	cmd.AddCommand(env, cloudProbeCmd())
	return cmd
}

func cloudEnvWriteCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "write",
		Short: "Read what the project's checks need and store the definition",
		Long: `Read what the project's checks need and store it as one definition: go.mod in
every module, package.json with its lock file, the install steps and plain
variables of the CI workflows, and shellcheck directives in shell scripts.

Run it again when the project changes. It keeps what you edited, added or
deleted in the file, and prints what it changed.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			wipnoteDir, err := findWipnoteDir()
			if err != nil {
				return err
			}
			return runCloudEnvWrite(cmd.OutOrStdout(), wipnoteDir)
		},
	}
}

func cloudEnvShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show",
		Short: "Print the steps to create the environment in Claude, Codex and Antigravity",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			d, _, err := findCloudEnv(cmd.ErrOrStderr())
			if err != nil {
				return err
			}
			printCloudEnvSteps(cmd.OutOrStdout(), d)
			return nil
		},
	}
}

func cloudEnvExportCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "export <folder>",
		Short: "Write the setup script and the variables file to a folder",
		Long: `Write ` + target.SetupFile + ` and ` + target.VariablesFile + ` to a folder. It makes the
folder when needed and replaces files from an earlier export. A folder inside
the project's repository is refused.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			d, wipnoteDir, err := findCloudEnv(cmd.ErrOrStderr())
			if err != nil {
				return err
			}
			return runCloudEnvExport(cmd.OutOrStdout(), d, paths.CodeRoot(filepath.Dir(wipnoteDir)), args[0])
		},
	}
}

// loadCloudEnv reads and checks the stored definition. Its error wraps
// fs.ErrNotExist when there is none.
func loadCloudEnv(path string) (definition.File, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return definition.File{}, fmt.Errorf("read the cloud environment: %w", err)
	}
	f, err := definition.Parse(data)
	if err == nil {
		err = f.Validate()
	}
	if err != nil {
		return definition.File{}, fmt.Errorf("fix %s:\n%w", path, err)
	}
	return f, nil
}

// findCloudEnv loads the definition of the project the command runs in, and
// returns the store it is in.
func findCloudEnv(stderr io.Writer) (definition.Definition, string, error) {
	wipnoteDir, err := findExistingWipnoteDir()
	if err != nil {
		return definition.Definition{}, "", err
	}
	f, err := loadCloudEnv(filepath.Join(wipnoteDir, cloudEnvFile))
	if errors.Is(err, fs.ErrNotExist) {
		err = errors.New("this project has no cloud environment yet: run `wipnote cloud env write` first")
	}
	if err == nil {
		// A project read failure must not prevent using a valid stored file.
		if _, n, readErr := cloudNeeds(wipnoteDir); readErr == nil {
			derived, _ := definition.Derive(n)
			if f.NeedsSetupUpdate(derived) {
				fmt.Fprintln(stderr, "these settings are from an older wipnote, run `wipnote cloud env write` to update them")
			}
		}
	}
	return f.Definition, wipnoteDir, err
}

func cloudNeeds(store string) (string, needs.Needs, error) {
	root := paths.CodeRoot(filepath.Dir(store))
	n, err := needs.Read(os.DirFS(root), filepath.Base(root), paths.GetGitRemoteURL(root))
	return root, n, err
}

func runCloudEnvWrite(w io.Writer, wipnoteDir string) error {
	path := filepath.Join(wipnoteDir, cloudEnvFile)
	stored, err := loadCloudEnv(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	codeRoot, n, err := cloudNeeds(wipnoteDir)
	if err != nil {
		return fmt.Errorf("%s: %w", codeRoot, err)
	}
	derived, refused := definition.Derive(n)
	merged, changes := definition.Merge(stored, derived)
	if err := merged.Validate(); err != nil {
		return fmt.Errorf("the new definition is not valid, so nothing was written:\n%w", err)
	}
	if err := saveCloudEnv(wipnoteDir, stored, merged); err != nil {
		return err
	}
	printCloudEnvNeeds(w, codeRoot, n)
	printCloudEnvList(w, "Changes", changes)
	if len(changes) == 0 {
		fmt.Fprintln(w, "Changes: nothing changed.")
	}
	printCloudEnvList(w, "Not covered, add it to the definition if the checks need it", append(n.Uncovered, refused...))
	fmt.Fprintf(w, "Definition: %s\nNext: wipnote cloud env show\n", path)
	return nil
}

// saveCloudEnv writes the definition, unless the stored one says the same.
func saveCloudEnv(wipnoteDir string, stored, merged definition.File) error {
	before, err := stored.Marshal()
	if err != nil {
		return err
	}
	after, err := merged.Marshal()
	if err != nil {
		return err
	}
	if bytes.Equal(before, after) {
		return nil
	}
	if err := filelock.WriteFileAtomic(filepath.Join(wipnoteDir, cloudEnvFile), after, 0o644); err != nil {
		return fmt.Errorf("store the cloud environment: %w", err)
	}
	persistLedgerWrite(wipnoteDir, filepath.Join(".wipnote", cloudEnvFile), "wipnote: record cloud environment", "cloud-env", "cloud environment commit")
	return nil
}

// printCloudEnvNeeds says what was read, so a person can see what is missing.
func printCloudEnvNeeds(w io.Writer, codeRoot string, n needs.Needs) {
	fmt.Fprintf(w, "Read %s:\n", codeRoot)
	for _, m := range n.Go {
		version := m.Version
		if version == "" {
			version = "(no version)"
		}
		fmt.Fprintf(w, "  Go %s in %s\n", version, m.Dir)
	}
	for _, dir := range n.NPM {
		fmt.Fprintf(w, "  npm packages in %s\n", dir)
	}
	if len(n.Packages) > 0 {
		fmt.Fprintf(w, "  apt packages %s\n", strings.Join(n.Packages, ", "))
	}
}

func printCloudEnvList(w io.Writer, title string, lines []string) {
	if len(lines) == 0 {
		return
	}
	fmt.Fprintf(w, "%s:\n", title)
	for _, line := range lines {
		fmt.Fprintf(w, "  - %s\n", line)
	}
}

func printCloudEnvSteps(w io.Writer, d definition.Definition) {
	for i, kind := range target.Targets {
		if i > 0 {
			fmt.Fprintln(w)
		}
		fmt.Fprintf(w, "%s environment (%s)\n", kind.Name, kind.Source)
		for n, step := range kind.Steps(d) {
			fmt.Fprintf(w, "%3d. %s\n", n+1, step)
		}
	}
}

func runCloudEnvExport(w io.Writer, d definition.Definition, codeRoot, folder string) error {
	folder, err := filepath.Abs(folder)
	if err != nil {
		return fmt.Errorf("resolve the export folder: %w", err)
	}
	if inRepository(folder, codeRoot) {
		return fmt.Errorf("%s is in the project's repository, where these commands write nothing: choose a folder outside it", folder)
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return fmt.Errorf("make the export folder: %w", err)
	}
	for _, file := range []struct {
		name, body string
		mode       os.FileMode
	}{
		{target.SetupFile, target.SetupScript(d, target.WorkDir), 0o755},
		{target.VariablesFile, target.Variables(d), 0o644},
	} {
		path := filepath.Join(folder, file.name)
		if err := filelock.WriteFileAtomic(path, []byte(file.body), file.mode); err != nil {
			return fmt.Errorf("export the cloud environment: %w", err)
		}
		fmt.Fprintf(w, "Wrote %s\n", path)
	}
	return nil
}

// inRepository reports whether folder, which may not exist yet, is in the
// project at codeRoot or in another worktree of it.
func inRepository(folder, codeRoot string) bool {
	folder, codeRoot = paths.EvalSymlinksBestEffort(folder), paths.EvalSymlinksBestEffort(codeRoot)
	if rel, err := filepath.Rel(codeRoot, folder); err == nil && filepath.IsLocal(rel) {
		return true
	}
	for {
		if info, err := os.Stat(folder); err == nil && info.IsDir() {
			return paths.MainRepoRoot(folder) == codeRoot
		}
		if filepath.Dir(folder) == folder {
			return false
		}
		folder = filepath.Dir(folder)
	}
}
