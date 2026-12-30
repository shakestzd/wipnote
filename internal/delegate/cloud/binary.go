package cloud

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/internal/version"
)

// MinClaudeVersion is the inferred floor: the first Claude Code that holds the
// texts this package reads. No start was tried with it. The version that was
// tried is 2.1.358. Neither the docs nor the changelog name a first version, so
// the texts were looked up in the npm package
// @anthropic-ai/claude-code-linux-x64:
//
//	npm pack @anthropic-ai/claude-code-linux-x64@<version>
//	tar -xzOf <file> package/claude | grep -acF -- '<text>'
//
//	text                    last without  first with
//	--cloud [               2.1.165       2.1.166
//	Created cloud session   2.1.168       2.1.169
//	Sent to cloud session   2.1.179       2.1.181 (2.1.180 was not published)
//
// A start reads the second text and a follow-up the third, so the last row is
// the floor.
const MinClaudeVersion = "2.1.181"

// ErrOldClaude refuses a Claude Code that cannot start a cloud session.
var ErrOldClaude = errors.New("cloud: this Claude Code cannot start a cloud session")

const versionTimeout = 15 * time.Second

// claudeBinary returns the path of the claude on PATH once its version is good.
// The pane runs that path, so a shell profile cannot give it another one.
func claudeBinary(ctx context.Context) (string, error) {
	bin, err := exec.LookPath("claude")
	if err != nil {
		return "", fmt.Errorf("cloud: Claude Code is not installed: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, versionTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "--version")
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("cloud: claude --version: %w", err)
	}
	found, _, _ := strings.Cut(strings.TrimSpace(string(out)), " ")
	if !version.Parseable(found) || version.IsNewer(MinClaudeVersion, found) {
		return "", fmt.Errorf("%w: it is version %q and needs %s or later. Run: claude update", ErrOldClaude, found, MinClaudeVersion)
	}
	return bin, nil
}
