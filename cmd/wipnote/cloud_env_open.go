package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/spf13/cobra"

	"github.com/shakestzd/wipnote/core/filelock"
	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/internal/cloudenv/page"
	"github.com/shakestzd/wipnote/internal/delegate/cloud"
)

const cloudOpenHelp = "Open starts a browser on macOS and Linux. It prints the path on every platform."

var openCloudPage = func(path string) error {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		return nil
	}
	opener := "xdg-open"
	if runtime.GOOS == "darwin" {
		opener = "open"
	}
	return exec.Command(opener, path).Run()
}

func cloudEnvOpenCmd() *cobra.Command {
	return &cobra.Command{
		Use: "open", Short: "Open the stored cloud environment in your browser", Long: cloudOpenHelp, Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			d, store, err := findCloudEnv(cmd.ErrOrStderr())
			if err != nil {
				return err
			}
			root := paths.CodeRoot(filepath.Dir(store))
			doc, err := page.Render(d, cloud.GitHubName(paths.GetGitRemoteURL(root)))
			if err != nil {
				return fmt.Errorf("render cloud environment: %w", err)
			}
			path, err := projectRuntimeCachePath(root, "cloud", "environment.html")
			if err != nil {
				return err
			}
			if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				return err
			}
			if err = filelock.WriteFileAtomic(path, doc, 0600); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), path)
			if err = openCloudPage(path); err != nil {
				return fmt.Errorf("could not open the browser: %w", err)
			}
			return nil
		},
	}
}
