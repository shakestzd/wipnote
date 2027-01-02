package cloud

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/shakestzd/wipnote/core/filelock"
	"github.com/shakestzd/wipnote/internal/cloudenv/definition"
	"github.com/shakestzd/wipnote/internal/cloudenv/target"
)

// EnvironmentFile is the name of the environment's definition in the store.
const EnvironmentFile = "cloud-environment.yaml"

// setup is one harness's environment and the place of its proof.
type setup struct {
	id, hash, path string
	definition     definition.Definition
}

// proof is what a probe session answered about one definition.
type proof struct {
	Hash    string `json:"hash"`
	Passed  bool   `json:"passed"`
	Failure string `json:"failure,omitempty"`
}

// check is the one rule for a proof that holds for the definition with this hash.
func (p proof) check(hash string) error {
	switch {
	case !p.Passed || p.Failure != "":
		return errors.New("cloud environment is unproved")
	case p.Hash != hash:
		return errors.New("cloud environment proof is stale")
	}
	return nil
}

var environmentID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,127}$`)

func (svc *Service) readSetup(harness string) (setup, error) {
	dir := filepath.Dir(svc.Deps.Store.Root())
	data, err := os.ReadFile(filepath.Join(dir, EnvironmentFile))
	if err != nil {
		return setup{}, fmt.Errorf("run wipnote cloud env write: %w", err)
	}
	f, err := definition.Parse(data)
	if err != nil {
		return setup{}, err
	}
	if err = f.Validate(); err != nil {
		return setup{}, err
	}
	id := f.CodexEnvironment
	if harness == "claude" {
		id = f.ClaudeEnvironment
	}
	if !environmentID.MatchString(id) || CheckText(id) != nil {
		return setup{}, fmt.Errorf("set a valid %s_environment in %s", harness, EnvironmentFile)
	}
	return setup{id, fmt.Sprintf("%x", sha256.Sum256(data)), filepath.Join(dir, "cloud-proof-"+harness+".json"), f.Definition}, nil
}

// provedEnvironment returns the id of an environment whose probe passed for the
// definition as it is now.
func (svc *Service) provedEnvironment(harness string) (string, error) {
	e, err := svc.readSetup(harness)
	if err == nil {
		data, readErr := os.ReadFile(e.path)
		var p proof
		if readErr != nil || json.Unmarshal(data, &p) != nil {
			p = proof{} // no proof, or one that cannot be read
		}
		if err = p.check(e.hash); err == nil {
			return e.id, nil
		}
	}
	return "", fmt.Errorf("%w. Run wipnote cloud probe --harness %s", err, harness)
}

// Probe runs the definition's checks in a cloud session and records the proof. It
// is the one start in an unproved environment. It returns the definition's hash,
// and what the session left on GitHub also when it failed.
func (svc *Service) Probe(ctx context.Context, harness, projectDir, base string) (string, Collection, error) {
	e, err := svc.readSetup(harness)
	if err != nil {
		return "", Collection{}, err
	}
	brief := fmt.Sprintf("Cloud probe. Run all checks below. Do not change the project. Return only JSON with hash %q, boolean passed and optional failure naming the failed check and output line. Pass only when every check and setup step succeeds.\n%s", e.hash, target.CheckStep(e.definition))
	row, _, err := svc.launch(ctx, WorkerRequest{Harness: harness, ProjectDir: projectDir, Base: base, Brief: brief, oneShot: true}, e.id)
	if err != nil {
		return e.hash, Collection{}, err // no check ran, so an earlier proof still holds
	}
	resetErr := filelock.WriteFileAtomic(e.path, []byte("{}"), 0o600)
	out, err := svc.finish(ctx, row, func(body string) error {
		if resetErr != nil {
			return resetErr
		}
		var p proof
		if json.Unmarshal([]byte(strings.TrimSpace(body)), &p) != nil || p.check(e.hash) != nil {
			return fmt.Errorf("cloud probe failed or returned invalid proof: %s", p.Failure)
		}
		data, err := json.Marshal(p)
		if err != nil {
			return err
		}
		return filelock.WriteFileAtomic(e.path, data, 0o600)
	})
	return e.hash, out, err
}
