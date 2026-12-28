package main

import (
	"encoding/json"
	"io"
	"os"
	"strings"

	"github.com/shakestzd/wipnote/core/agent"
	"github.com/shakestzd/wipnote/core/hooks"
	"github.com/spf13/cobra"
)

// maxDraft is the longest draft carried to a new session. A longer one stays
// in the old prompt box.
const maxDraft = 1 << 20

// readDraft reads the prompt box's text from r, or "" when it cannot be read
// whole: half a draft must never replace the whole one.
func readDraft(r io.Reader) string {
	data, err := io.ReadAll(io.LimitReader(r, maxDraft+1))
	if err != nil || len(data) > maxDraft {
		return ""
	}
	return string(data)
}

// saveDraft stores draft for the launch to come and reports whether its session
// gets the text. A draft that is the held prompt needs no file: that session
// sends the held prompt first.
func saveDraft(projectDir, sid, draft, held string) (file string, saved bool) {
	text := strings.TrimSpace(draft)
	if text == "" || text == strings.TrimSpace(held) {
		return "", text != ""
	}
	file, err := hooks.SaveDraft(projectDir, sid, draft)
	return file, err == nil
}

// usageDraftCmd gives a new session the unsent text a fresh start carried over.
// The orchestra mod runs it at session start and fills the prompt box.
func usageDraftCmd() *cobra.Command {
	var from, file string
	var filled, unclaimed bool
	cmd := &cobra.Command{
		Use:   "draft --from <session> --file <name>",
		Short: "Take the unsent prompt text a fresh start carried over from a session",
		Long: `Print the unsent text that a fresh start took from the prompt box of session
--from and saved in --file, as JSON: {"draft": "..."}. Only the first call gets it.

  --filled      the new prompt box holds the text: delete the taken copy
  --unclaimed   the old prompt box has the text back: delete the copy, unless a
                session took it`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			sid := agent.NormaliseSessionID(from)
			cwd, _ := os.Getwd()
			projectDir := hooks.ResolveProjectDir(cwd, sid)
			if filled || unclaimed {
				return hooks.DropDraft(projectDir, sid, file, filled)
			}
			text, err := hooks.ClaimDraft(projectDir, sid, file)
			if err != nil {
				return err
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(map[string]string{"draft": text})
		},
	}
	cmd.Flags().StringVar(&from, "from", "", "The session the draft was typed in")
	cmd.Flags().StringVar(&file, "file", "", "The draft file of this launch")
	cmd.Flags().BoolVar(&filled, "filled", false, "Delete the taken copy: the prompt box holds the text")
	cmd.Flags().BoolVar(&unclaimed, "unclaimed", false, "Delete the copy unless a session took it")
	cmd.MarkFlagsMutuallyExclusive("filled", "unclaimed")
	_ = cmd.MarkFlagRequired("from")
	_ = cmd.MarkFlagRequired("file")
	return cmd
}
