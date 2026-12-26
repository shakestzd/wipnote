package hooks

// Session aliases. The title a person sees on a session has one rule, in
// session_title.go and session_title_gen.go. An alias is that same text with a
// session id suffix, kept in core/sessionalias so commands can find a session
// by it. Hooks only refresh the record. They never send an alias as a title.

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/shakestzd/wipnote/core/agent"
	"github.com/shakestzd/wipnote/core/claimledger"
	"github.com/shakestzd/wipnote/core/containerwrite"
	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/core/ingest"
	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/core/sessionalias"
	"github.com/shakestzd/wipnote/core/slug"
)

// aliasLockWait is how long a hook waits for the alias lock.
const aliasLockWait = 200 * time.Millisecond

// assignAlias is the store write behind every trigger; tests fault it.
var assignAlias = func(s *sessionalias.Store, sessionID string, read func() sessionalias.Context) error {
	_, err := s.Assign(sessionID, read)
	return err
}

// AliasHint is what a trigger knows about a session beyond the claim ledger.
type AliasHint struct {
	WorkItem, Role, Topic string
	// Better is set for a title, which may replace a prompt topic.
	Better bool
	// SourceAt is when the title was current, and SourceLen how many bytes of
	// the transcript were read to find it.
	SourceAt  time.Time
	SourceLen int64
}

// RefreshSessionAlias renames a session's automatic alias from its current
// context. It never fails its caller: an error or panic is logged and dropped.
// A container worker does nothing: alias records and their name lock are
// shared files, and it writes only its own (core/containerwrite).
func RefreshSessionAlias(projectDir, sessionID string, hint AliasHint) {
	if containerwrite.Active() {
		return
	}
	defer func() {
		if r := recover(); r != nil {
			debugLog(projectDir, "[session-alias] %s: panic: %v", sessionID, r)
		}
	}()
	wipnoteDir := filepath.Join(projectDir, ".wipnote")
	if info, err := os.Stat(wipnoteDir); err != nil || !info.IsDir() || sessionID == "" {
		return
	}
	store := sessionalias.NewStore(wipnoteDir).Bounded(aliasLockWait)
	read := func() sessionalias.Context { return SessionAliasContext(projectDir, sessionID, hint) }
	if err := assignAlias(store, sessionID, read); err != nil {
		debugLog(projectDir, "[session-alias] %s: %v", sessionID, err)
	}
}

// refreshAliasOnPrompt gives the alias the text this prompt gave the session:
// the title just sent, else the prompt's own words.
func refreshAliasOnPrompt(event *CloudEvent, projectDir, sessionID, prompt, title string) {
	if isSubagentEvent(event) {
		return
	}
	hint := AliasHint{Role: workerRole(projectDir), Topic: promptTopic(projectDir, prompt)}
	if title != "" && title != hint.Topic { // a generated title
		hint.Topic, hint.Better, hint.SourceAt = title, true, time.Now()
	}
	RefreshSessionAlias(projectDir, sessionID, hint)
}

// RefreshIngestedSessionAlias names a session from its transcript. A subagent
// transcript (agentID set) is not a session of its own.
func RefreshIngestedSessionAlias(projectDir, sessionID, agentID string, transcript *ingest.ParseResult) {
	if agentID == "" {
		RefreshSessionAlias(projectDir, sessionID, TranscriptAliasHint(projectDir, sessionID, transcript))
	}
}

// promptTopic is the prompt's opening words by the session title's own rule.
// It is "" when the project turned generated titles off, because that setting
// also keeps prompt text out of names.
func promptTopic(projectDir, prompt string) string {
	if !SessionTitleGenerationEnabled(projectDir) {
		return ""
	}
	return promptTitleOf(prompt)
}

// TranscriptAliasHint is what a transcript says about its session: its title,
// else the first prompt that says something. A title that only repeats a prompt
// follows the prompt's rules: no credential, and none with titles turned off. A
// title that repeats only the credential is dropped too. A prompt has no
// SourceAt, because it is older than any title. Title lines carry no time of
// their own, so a title is dated by the last message read that has one.
func TranscriptAliasHint(projectDir, sessionID string, transcript *ingest.ParseResult) AliasHint {
	title := cleanAliasTopic(projectDir, sessionID, transcript.Title)
	var prompts []string
	for _, m := range transcript.Messages {
		if m.Role == "user" {
			prompts = append(prompts, m.Content)
		}
	}
	if repeatsCredential(title, prompts...) ||
		(!SessionTitleGenerationEnabled(projectDir) && repeatsPrompt(title, transcript)) {
		title = ""
	}
	if title != "" {
		hint := AliasHint{Topic: title, Better: true, SourceLen: transcript.FileSize}
		for _, m := range slices.Backward(transcript.Messages) {
			if hint.SourceAt = m.Timestamp; !hint.SourceAt.IsZero() {
				break
			}
		}
		return hint
	}
	for _, m := range transcript.Messages {
		if m.Role != "user" || ingest.IsSystemMessage(m.Content) {
			continue
		}
		if topic := promptTopic(projectDir, sanitizePrompt(m.Content)); topic != "" {
			return AliasHint{Topic: topic}
		}
	}
	return AliasHint{}
}

// repeatsPrompt reports a title that is a run of a prompt's words, as wipnote
// named sessions before generated titles were turned off, or that holds a whole
// prompt. Older versions cut, quoted and spaced it by other rules, or put the
// launch name first, so only letters and digits count.
func repeatsPrompt(title string, transcript *ingest.ParseResult) bool {
	_, afterLaunchName, _ := strings.Cut(title, slug.TitleSep)
	for _, m := range transcript.Messages {
		if m.Role != "user" {
			continue
		}
		prompt := sanitizePrompt(m.Content)
		if len(strings.Fields(prompt)) >= promptTitleMinWords && strings.Contains(lettersOnly(title), lettersOnly(prompt)) {
			return true // a shorter prompt, such as "yes", is in many titles by chance
		}
		asTitle := SanitizeGeneratedTitle(prompt, len(prompt)) // without a leading "Title:"
		for _, part := range []string{title, afterLaunchName} {
			words := lettersOnly(part)
			if words != "" && (strings.Contains(lettersOnly(prompt), words) || strings.HasPrefix(lettersOnly(asTitle), words)) {
				return true
			}
		}
	}
	return false
}

// lettersOnly is s in lower case without spaces, marks or punctuation.
func lettersOnly(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, s)
}

// SessionAliasContext completes a hint with the session's work item, that
// item's title and track, and the session family. An open claim beats the
// hinted item, which beats a released claim. It only reads.
func SessionAliasContext(projectDir, sessionID string, hint AliasHint) sessionalias.Context {
	item := existingItem(projectDir, canonicalFamilyActiveWorkItem(projectDir, sessionID))
	if item == "" {
		item = existingItem(projectDir, hint.WorkItem)
	}
	if item == "" { // reads every item the session ever claimed, so it comes last
		item = lastClaimedItem(projectDir, sessionID)
	}
	ctx := sessionalias.Context{WorkItem: item, Role: hint.Role, Better: hint.Better,
		SourceAt: hint.SourceAt, SourceLen: hint.SourceLen,
		Topic:  cleanAliasTopic(projectDir, sessionID, hint.Topic),
		Family: agent.SessionFamilyFor(projectDir, sessionID)}
	if node := canonicalWorkItemNode(projectDir, item); node != nil {
		ctx.Title, ctx.Track = slug.WorkTitle(item, node.Title, 0), node.TrackID
	} else if item == "" {
		ctx.GoneItem = goneAliasItem(projectDir, sessionID)
	}
	return ctx
}

// goneAliasItem is the work item the stored alias came from when that item has
// been deleted, else "".
func goneAliasItem(projectDir, sessionID string) string {
	r, found, err := sessionalias.NewStore(filepath.Join(projectDir, ".wipnote")).Get(sessionID)
	if err != nil || !found || existingItem(projectDir, r.WorkItem) != "" {
		return ""
	}
	return r.WorkItem
}

// cleanAliasTopic drops a topic that is only a launcher's default name. The
// recorded launch name also covers a launch from a worktree, whose default
// carries the worktree's name.
func cleanAliasTopic(projectDir, sessionID, topic string) string {
	data, err := os.ReadFile(filepath.Join(sessionStateDir(projectDir, sessionID), launchNameFile))
	if err == nil && strings.TrimSpace(topic) == strings.TrimSpace(string(data)) {
		return ""
	}
	return sessionalias.CleanTopic(topic, sessionID, paths.CodeRoot(projectDir))
}

// existingItem is id unless that work item is gone. An item that is there and
// cannot be read right now still exists: its session keeps the name it has.
func existingItem(projectDir, id string) string {
	path := canonicalWorkItemPath(projectDir, id)
	if path == "" {
		return ""
	}
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	return id
}

// lastClaimedItem is the work item of the session's latest claim, open or not,
// among the items that still exist: a deleted one has no title to give.
func lastClaimedItem(projectDir, sessionID string) string {
	episodes, err := claimledger.NewStore(filepath.Join(projectDir, ".wipnote")).ReadShard(sessionID)
	if err != nil {
		return ""
	}
	var last claimledger.Episode
	for _, e := range episodes {
		if e.SessionID == sessionID && !e.StartedAt.Before(last.StartedAt) &&
			existingItem(projectDir, e.WorkItemID) != "" {
			last = e
		}
	}
	return last.WorkItemID
}

// workerRole is this process's delegate worker name, "" for any other session.
// It comes from the run's ledger row: the launcher passes LaunchNameEnv only for
// a default name, which a worker's name never is.
func workerRole(projectDir string) string {
	run := strings.TrimSpace(os.Getenv(DelegateRunEnv))
	if run == "" {
		return ""
	}
	recs, err := delegationledger.NewStore(filepath.Join(projectDir, ".wipnote")).ReadAll()
	if err != nil {
		return ""
	}
	for _, r := range recs {
		if r.ID == run {
			return r.Name
		}
	}
	return ""
}
