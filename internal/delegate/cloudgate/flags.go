package cloudgate

import "strings"

// arity is how many words a flag takes after it.
type arity int

const (
	none     arity = iota
	one            // always the next word, also one with a dash
	optional       // the next word, when it has no dash
	many           // all next words without a dash
)

// table is the flags of a tool that keep its work on this computer. It is a list
// of what is allowed: a flag that is not here is refused, so a cloud flag that a
// tool adds later is refused before anyone knows its name.
type table map[string]arity

func newTable(words map[arity]string) table {
	t := table{}
	for a, flags := range words {
		for _, f := range strings.Fields(flags) {
			t[f] = a
		}
	}
	return t
}

// claudeFlags are from claude --help, and the print and prompt-file flags that it
// does not list. testdata holds the whole recorded list and the version it is from.
var claudeFlags = newTable(map[arity]string{
	none: `--allow-account-switch --allow-dangerously-skip-permissions --ax-screen-reader --background --bare --bg
		--brief --chrome -c --continue --dangerously-skip-permissions --disable-slash-commands
		--exclude-dynamic-system-prompt-sections --fork-session --forward-subagent-text -h --help --ide
		--include-hook-events --include-partial-messages --no-chrome --no-session-persistence -p --print
		--replay-user-messages --restricted --safe-mode --strict-mcp-config --tmux --verbose -v --version`,
	one: `--agent --agents --append-system-prompt --append-system-prompt-file --autocompact --debug-file --effort
		--fallback-model --input-format --json-schema --max-budget-usd --max-turns --model -n --name --output-format
		--permission-mode --permission-prompt-tool --permission-prompts --plugin-dir --plugin-url --session-id
		--setting-sources --settings --system-prompt --system-prompt-file --system-prompt-snapshot --teammate-mode`,
	optional: `-d --debug --from-pr --prompt-suggestions -r --resume -w --worktree`,
	many: `--add-dir --allowedTools --allowed-tools --betas --disallowedTools --disallowed-tools --file --mcp-config
		--tools`,
})

// codexFlags are from the help of codex, exec, exec resume and review. testdata
// holds the whole recorded list and the version it is from.
var codexFlags = newTable(map[arity]string{
	none: `--all --approve-for-me --dangerously-bypass-approvals-and-sandbox --dangerously-bypass-hook-trust
		--ephemeral --full-auto -h --help --ignore-rules --ignore-user-config --json --last --no-alt-screen
		--no-daemon --no-read-memories --no-subagents --not-so-yolo --oss --read-memories --search
		--skip-git-repo-check --strict-config --subagents --trust --uncommitted -V --version --worktree --yolo`,
	one: `--add-dir --approvals-reviewer -a --ask-for-approval --base -C --cd -c --config --color --commit
		--cyber-access-program --disable --effort --enable --local-provider -m --model -o --output-last-message
		--output-schema -p --profile --reasoning-summary -s --sandbox --service-tier --thread-source --title
		--verbosity --web-search`,
	many: `-i --image`,
})

// agyFlags are the flags of agy that wipnote knows. agy takes one dash or two.
var agyFlags = newTable(map[arity]string{
	none: `--c --continue --dangerously-skip-permissions --help --sandbox --version`,
	one: `--add-dir --conversation --effort --i --log-file --mode --model --output-format --p --print --print-timeout
		--prompt --prompt-interactive --settings`,
})

// launcherFlags are what session.BootArgv gives wipnote's own launchers.
var launcherFlags = newTable(map[arity]string{
	none: `--in-place --no-orchestrator-prompt`,
	one:  `--name --project-dir --resume --work-dir --work-item --worktree`,
})
