package runstore

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/filelock"
)

// Run-folder file names: the feat-a1df60c2 contract that the retired
// herdr pane mod wrote and its follower and viewer read. The mod
// wrote label with no newline and start, end, exit and host with one;
// readers trim.
const (
	FileRawLog   = "raw.log"   // harness output as captured
	FileCleanLog = "clean.log" // the log with noise removed
	FileCleanMD  = "clean.md"  // the run as Markdown with safe fencing
	FileLastMD   = "last.md"   // the final answer
	FileUsage    = "usage"     // one-line token summary
	FileStart    = "start"     // unix seconds
	FileEnd      = "end"       // unix seconds
	FileExit     = "exit"      // int; its presence ends the run
	FileLabel    = "label"     // pane title
	FileHost     = "host"      // claude | herdr | none
	FileRunHTML  = "run.html"  // rendered page
)

// ContractFiles lists every run-folder file of the contract.
var ContractFiles = []string{
	FileRawLog, FileCleanLog, FileCleanMD, FileLastMD, FileUsage,
	FileStart, FileEnd, FileExit, FileLabel, FileHost, FileRunHTML,
}

// Files wipnote delegate run writes beside the contract (plan-28b4a7f6
// slice 8): ccx's stdout, which the mod keeps as out.txt too, and the job
// the run's herdr pane executes.
const (
	FileOut = "out.txt"  // ccx's stdout (status line and result)
	FileJob = "job.json" // the argv and settings a pane worker runs
)

// Files an interactive worker's run folder holds beside the contract
// (plan-28b4a7f6 slice 10): the worker's pane, name and harness, and the
// brief the pane's boot passes to the launcher.
const (
	FileSession = "session.json" // internal/delegate/session.Info
	FileBrief   = "brief.md"     // the brief plus the result preamble
	// FileState is the run's state and pull request as list last observed
	// them, with its Overview group, so the band and tree, which run no
	// readiness predicate and ask GitHub nothing, show what list shows.
	FileState = "state.json"
)

// Files a container run holds (plan-28b4a7f6 slice 21): where it ran (the
// place and the container's workspace folder) and devcontainer up's
// progress.
const (
	FileContainer = "container.json"
	FileUpLog     = "up.log"
)

// Files a Claude one-shot worker's run folder holds (plan-28b4a7f6 slice
// 22): the --settings file its launch gets (the status line command), and
// what that status line command last saw (cost and token totals).
const (
	FileClaudeSettings = "claude-settings.json"
	FileStatus         = "status.json"
)

// Files a cloud run holds: the session it started, or how its start ended
// (internal/delegate/cloud.Session), and the exit status of the harness's start
// command, which the pane's script writes.
const (
	FileCloud     = "cloud.json"
	FileCloudExit = "cloud-exit"
	// FileCloudReports holds the reply of each turn of a cloud run.
	FileCloudReports = "cloud-reports.json"
)

// RunnerFiles lists the files beside the contract that WriteFile accepts.
var RunnerFiles = []string{FileOut, FileJob, FileSession, FileBrief, FileState, FileContainer, FileUpLog,
	FileClaudeSettings, FileStatus, FileCloud, FileCloudExit, FileCloudReports}

// Hosts a run can name in its host file.
const (
	HostClaude = "claude"
	HostHerdr  = "herdr"
	HostNone   = "none"
)

// RunFolder is <root>/runs/<run-id>/.
type RunFolder struct {
	id  string
	dir string
}

// RunInfo is a run folder read back.
type RunInfo struct {
	ID       string
	Label    string
	Host     string
	Usage    string
	Start    time.Time
	End      time.Time
	Finished bool // the exit file exists
	Exit     int
}

// CreateRun makes the run folder for id (mode 0700). It refuses an invalid
// id and one whose folder already exists.
func (s *Store) CreateRun(id string) (*RunFolder, error) {
	if !ValidRunID(id) {
		return nil, fmt.Errorf("runstore: invalid run id %q", id)
	}
	runs := filepath.Join(s.root, runsDir)
	if err := s.privateMkdir(runs); err != nil {
		return nil, err
	}
	dir := filepath.Join(runs, id)
	if err := os.Mkdir(dir, dirPerm); err != nil {
		return nil, fmt.Errorf("runstore: create run %s: %w", id, err)
	}
	return &RunFolder{id: id, dir: dir}, nil
}

// Run opens the existing run folder for id.
func (s *Store) Run(id string) (*RunFolder, error) {
	if !ValidRunID(id) {
		return nil, fmt.Errorf("runstore: invalid run id %q", id)
	}
	dir := filepath.Join(s.root, runsDir, id)
	if fi, err := os.Lstat(dir); err != nil || !fi.IsDir() {
		return nil, fmt.Errorf("runstore: no run %s", id)
	}
	return &RunFolder{id: id, dir: dir}, nil
}

// ID is the run id.
func (r *RunFolder) ID() string { return r.id }

// Dir is the run folder's path.
func (r *RunFolder) Dir() string { return r.dir }

// WriteFile replaces one contract file atomically (temp file, fsync,
// rename). Names outside ContractFiles are refused; exit is written only by
// Finish.
func (r *RunFolder) WriteFile(name string, data []byte) error {
	if !isContractFile(name) || name == FileExit {
		return fmt.Errorf("runstore: %q is not a writable run-folder file", name)
	}
	return filelock.WriteFileAtomic(filepath.Join(r.dir, name), data, filePerm)
}

// WriteLabel writes the pane title (one line, no newline, as the mod does).
func (r *RunFolder) WriteLabel(label string) error {
	label = strings.TrimSpace(strings.SplitN(label, "\n", 2)[0])
	return r.WriteFile(FileLabel, []byte(label))
}

// WriteHost writes claude, herdr or none.
func (r *RunFolder) WriteHost(host string) error {
	switch host {
	case HostClaude, HostHerdr, HostNone:
		return r.WriteFile(FileHost, []byte(host+"\n"))
	}
	return fmt.Errorf("runstore: invalid host %q", host)
}

// WriteUsage writes the one-line token summary.
func (r *RunFolder) WriteUsage(line string) error {
	line = strings.TrimSpace(strings.SplitN(line, "\n", 2)[0])
	return r.WriteFile(FileUsage, []byte(line+"\n"))
}

// WriteStart writes the start time in unix seconds.
func (r *RunFolder) WriteStart(t time.Time) error {
	return r.WriteFile(FileStart, unixLine(t))
}

// Finish ends the run: end first, then exit, so a reader that sees exit also
// sees end. exit goes through a temp file and rename as in the mod.
func (r *RunFolder) Finish(exit int, end time.Time) error {
	if err := r.WriteFile(FileEnd, unixLine(end)); err != nil {
		return err
	}
	data := []byte(strconv.Itoa(exit) + "\n")
	return filelock.WriteFileAtomic(filepath.Join(r.dir, FileExit), data, filePerm)
}

// Read returns the run's label, host, usage, times and exit.
func (r *RunFolder) Read() (RunInfo, error) { return r.readInfo(false) }

// ReadForView reports unreadable metadata while allowing absent optional files.
func (r *RunFolder) ReadForView() (RunInfo, error) { return r.readInfo(true) }

func (r *RunFolder) readInfo(strict bool) (RunInfo, error) {
	if fi, err := os.Lstat(r.dir); err != nil || !fi.IsDir() {
		return RunInfo{}, fmt.Errorf("runstore: no run %s", r.id)
	}
	var readErr error
	text := func(name string) string {
		if !strict {
			return r.text(name)
		}
		data, _, err := r.ReadFrom(name, 0)
		if err != nil && !errors.Is(err, os.ErrNotExist) && readErr == nil {
			readErr = fmt.Errorf("read %s: %w", name, err)
		}
		return strings.TrimSpace(string(data))
	}
	info := RunInfo{
		ID:    r.id,
		Label: text(FileLabel),
		Host:  text(FileHost),
		Usage: text(FileUsage),
		Start: unixOf(text(FileStart)),
		End:   unixOf(text(FileEnd)),
	}
	if _, err := os.Lstat(filepath.Join(r.dir, FileExit)); err == nil {
		info.Finished = true
		info.Exit, err = strconv.Atoi(text(FileExit))
		if err != nil {
			info.Exit = 1
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return info, err
	}
	return info, readErr
}

// text returns a trimmed contract file, empty when absent or a symlink.
func (r *RunFolder) text(name string) string {
	path := filepath.Join(r.dir, name)
	if !isPlainFile(path) {
		return ""
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func isContractFile(name string) bool {
	for _, n := range append(ContractFiles[:len(ContractFiles):len(ContractFiles)], RunnerFiles...) {
		if n == name {
			return true
		}
	}
	return false
}

func unixLine(t time.Time) []byte {
	return []byte(strconv.FormatInt(t.Unix(), 10) + "\n")
}

func unixOf(s string) time.Time {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 {
		return time.Time{}
	}
	return time.Unix(n, 0)
}
