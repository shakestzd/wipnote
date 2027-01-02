package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/shakestzd/wipnote/core/hooks"
	"github.com/shakestzd/wipnote/core/htmlparse"
	"github.com/shakestzd/wipnote/core/workitem"
	"github.com/shakestzd/wipnote/internal/delegate/cloud"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// The flags that a cloud worker and a cloud review use. Any other one is refused.
var (
	cloudSpawnFlags  = []string{"cloud", "harness", "work-item", "base", "brief", "brief-file"}
	cloudReviewFlags = []string{"work-item", "no-pane"} // a review never has a pane
)

// refuseOtherFlags refuses the command's own flags that were set and that call does
// not use, so that none is dropped in silence.
func refuseOtherFlags(cmd *cobra.Command, call string, used []string) error {
	var other []string
	cmd.LocalFlags().VisitAll(func(f *pflag.Flag) {
		if f.Changed && !slices.Contains(used, f.Name) {
			other = append(other, f.Name)
		}
	})
	if len(other) == 0 {
		return nil
	}
	return fmt.Errorf("delegate %s: --%s does not apply to %s. It accepts --%s", cmd.Name(), strings.Join(other, ", --"), call, strings.Join(used, ", --"))
}

// cloudBrief is the task alone: the item's own text, then the caller's. Package
// cloud adds the rules for the kind of run.
func cloudBrief(dir, item, text string) (string, error) {
	if text != "" {
		if err := cloud.CheckText(text); err != nil {
			return "", err
		}
	}
	var b strings.Builder
	if item != "" {
		n, err := htmlparse.ParseFile(workitem.NodePath(dir, item))
		if err != nil {
			return "", err
		}
		fmt.Fprintln(&b, n.Title)
		fmt.Fprintln(&b, n.Content)
		if files, ok := n.Properties["affected_files"].(string); ok {
			fmt.Fprintln(&b, "Files:", files)
		}
		for _, s := range n.Steps {
			if !s.Completed {
				fmt.Fprintln(&b, "- "+s.Description)
			}
		}
	}
	fmt.Fprintln(&b, text)
	brief := strings.TrimSpace(b.String())
	return brief, cloud.CheckText(brief)
}

// cloudRequest turns the flags into a request for the cloud service.
func cloudRequest(svc *cloud.Service, dir string, q cloud.WorkerRequest, text string) (cloud.WorkerRequest, error) {
	var err error
	if q.Harness, err = svc.Choose(q.Harness); err != nil {
		return q, err
	}
	q.CallerSession = hooks.EnvSessionID("")
	if q.WorkItem, err = svc.Deps.ResolveWorkItem(callerWorkItem(q.WorkItem, filepath.Dir(dir), q.CallerSession)); err != nil {
		return q, err
	}
	if q.Brief, err = cloudBrief(dir, q.WorkItem, text); err != nil {
		return q, err
	}
	q.ProjectDir, err = os.Getwd()
	return q, err
}

func startCloud(cmd *cobra.Command, q cloud.WorkerRequest, text string) error {
	svc, dir, err := openCloudService()
	if err != nil {
		return err
	}
	if q, err = cloudRequest(svc, dir, q, text); err != nil {
		return err
	}
	row, started, err := svc.Start(cmd.Context(), q)
	if err != nil {
		return err
	}
	return writeJSON(cmd.OutOrStdout(), map[string]any{"name": row.Name, "run": row.ID, "harness": row.Harness, "status": started.State, "url": started.URL, "branch": cloud.WorkBranch(row.ID)})
}

// reviewCloud runs a one-shot review and prints its answer.
func reviewCloud(cmd *cobra.Command, workItem, text string) error {
	svc, dir, err := openCloudService()
	if err != nil {
		return err
	}
	q, err := cloudRequest(svc, dir, cloud.WorkerRequest{Harness: "codex", WorkItem: workItem}, text)
	if err != nil {
		return err
	}
	ctx, stop := watchSignals(cmd.Context(), svc)
	defer stop()
	out, err := svc.Review(ctx, q)
	printLeftovers(cmd, "review", out)
	if out.Body != "" {
		fmt.Fprintln(cmd.OutOrStdout(), out.Body)
	}
	return err
}

// Resolve relative paths from the caller, then confine the open to the checkout.
func readWorkerBrief(cmd *cobra.Command, text, file string, remote bool) (string, error) {
	if !remote || file == "" || file == "-" || text != "" {
		return readBrief(text, file, cmd.InOrStdin())
	}
	root, err := cloud.CheckoutRoot(cmd.Context())
	if err != nil {
		return "", err
	}
	abs, err := filepath.Abs(file)
	if err != nil {
		return "", err
	}
	// Git names the checkout by its real path, so a link above the file must not
	// count as outside. OpenRoot follows a link of the file itself, and refuses one
	// that leaves.
	folder, err := filepath.EvalSymlinks(filepath.Dir(abs))
	if err != nil {
		return "", fmt.Errorf("cloud: use a readable file inside the repository: %w", err)
	}
	rel, err := filepath.Rel(root, filepath.Join(folder, filepath.Base(abs)))
	if err != nil {
		return "", err
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return "", err
	}
	defer dir.Close()
	data, err := dir.ReadFile(rel)
	if err != nil {
		return "", fmt.Errorf("cloud: use a readable file inside the repository: %w", err)
	}
	return string(data), nil
}
