#!/usr/bin/env bash
# scripts/go-test-streaming.sh - Run `go test` with per-event streaming
# output, so a hard process death mid-suite still names the last test that
# started (bug-61973a05).
#
# WHY THIS EXISTS: plain `go test [-v] ./...` buffers output PER PACKAGE —
# nothing is printed until that package's entire run finishes (documented in
# the old code-quality skill's "Go suite timing" note; cmd/wipnote
# alone is ~2-3 minutes). If the test binary dies mid-package — a hard
# os.Exit, an unrecovered panic in a goroutine, an OOM kill — nothing for
# that package was ever flushed, and the run just stops with no name
# attached. A truncated suite and a complete suite that happened to find
# nothing wrong look identical from the outside, so lost coverage is
# invisible and any real failure later in the run is masked by it.
#
# `go test -json` does NOT have this problem: it emits one JSON object per
# event (a test starting, a line of its output, it passing/failing) and
# each one is written to stdout as it happens, not batched per package
# (verified for this repo: a synthetic test calling os.Exit() mid-run still
# left a `{"Action":"run","Test":"<the crasher>"}` record on disk with
# nothing after it — see bug-61973a05 for the induced-crash proof this
# script's behavior is based on). This script is the "make it the default
# so nobody has to remember a special flag" delivery for that property:
# pipe -json through jq to reconstruct the exact human-readable `-v` text
# for live viewing, while also keeping the raw JSONL log so a truncated run
# can still be inspected for the last test that started.
#
# USAGE:
#   scripts/go-test-streaming.sh [go test args, e.g. ./... or -run Pattern]
#
# Examples:
#   scripts/go-test-streaming.sh ./...
#   scripts/go-test-streaming.sh ./cmd/wipnote/...
#   scripts/go-test-streaming.sh ./cmd/wipnote/... -run TestWritableDBOpenBoundary
#
# Defaults to ./... when no package pattern is given. All arguments are
# passed straight through to `go test -json`. The default -timeout is 40m;
# set GO_TEST_TIMEOUT (e.g. 60m) or pass -timeout to change it.
#
# OUTPUT: human-readable test output streams to stdout as it happens (same
# text `go test -v` would print, reconstructed from the JSON `Output`
# field). The raw JSONL is preserved at the path printed at the end — if
# the run is truncated, find the last test that started with:
#   jq -r 'select(.Action=="run") | .Test' <log> | tail -1
set -uo pipefail

# Perl can distinguish a sandbox denial from other open errors. Exec keeps
# the supervisor PID and descriptor 9 through the return to bash.
if [[ "${WIPNOTE_STREAM_SETUP:-}" != "$$" ]]; then
  exec perl -MFcntl=:flock,:DEFAULT,:mode -MPOSIX=dup2 -e '
    use Time::HiRes qw(clock_gettime CLOCK_MONOTONIC sleep);
    my $wait_limit = $ENV{WIPNOTE_CHECK_WAIT_SECONDS} // "";
    # Match the largest whole second that fits in a Go duration.
    $wait_limit = 1800 unless $wait_limit =~ /\A[0-9]+\z/ && $wait_limit <= 9223372036;
    my $deadline = clock_gettime(CLOCK_MONOTONIC) + $wait_limit;
    my $home = ($ENV{HOME} // "") . "/.wipnote";
    my $path = "$home/locks/check.lock";
    my $lock;
    sub fail {
      my $reason = "$path: $!";
      die "$reason\n" unless $!{EACCES} || $!{EPERM} || $!{EROFS};
      run_unlocked($reason);
    }
    sub run_unlocked {
      warn "warning: running without the check lock at $_[0]\n";
      delete $ENV{WIPNOTE_CHECK_HOLDER};
      close $lock if defined $lock && defined fileno($lock);
      exec @ARGV or die "run streaming tests: $!";
    }
    $ENV{WIPNOTE_STREAM_SETUP} = $$;
    run_unlocked("$path: no home folder for the check lock") unless ($ENV{HOME} // "") =~ m{\A/};
    die "$home/locks is a symbolic link\n" if -l "$home/locks";
    for my $dir ($home, "$home/locks") {
      next if -d $dir;
      mkdir($dir, 0700) or $!{EEXIST} or fail();
    }
    sub validate {
      my @st = @_;
      die "$path: expected a regular lock file owned by this user with one link\n"
        unless S_ISREG($st[2]) && $st[3] == 1 && $st[4] == $>;
    }
    sub current {
      my @fd = stat($lock) or die "$path: $!\n";
      my @name = lstat($path);
      return 0 if !@name && $!{ENOENT};
      die "$path: $!\n" unless @name;
      return 0 if $fd[0] != $name[0] || $fd[1] != $name[1];
      validate(@fd);
      return 1;
    }
    my $announced = 0;
    my $tries = 3;
    OPEN_LOCK: while (1) {
      close $lock if defined $lock && defined fileno($lock);
      die "$path: check lock file replaced while waiting\n" unless $tries--;
      unless (sysopen($lock, $path, O_RDWR | O_CREAT | O_NOFOLLOW | O_NONBLOCK, 0600)) {
        my $error = 0 + $!;
        my @st = lstat($path);
        validate(@st) if @st && !S_ISDIR($st[2]);
        $! = $error;
        fail();
      }
      next unless current();
      while (!flock($lock, LOCK_EX | LOCK_NB)) {
        fail() unless $!{EWOULDBLOCK};
        my $remaining = $deadline - clock_gettime(CLOCK_MONOTONIC);
        if ($announced && $remaining > 0) {
          sleep($remaining < 0.2 ? $remaining : 0.2);
          next;
        }
        seek($lock, 0, 0) or die "$path: $!\n";
        my $holder = "";
        defined sysread($lock, $holder, 256) or die "$path: $!\n";
        $holder ||= "another check is starting\n";
        my $pid = $ENV{WIPNOTE_CHECK_HOLDER} // "";
        next OPEN_LOCK unless current();
        if (!$announced && $pid =~ /^[1-9][0-9]*\z/ && $pid <= 2147483647 &&
            $holder =~ / PID $pid$/ && kill(0, $pid)) {
          exec @ARGV or die "run streaming tests: $!";
        }
        warn "Waiting for heavy check: $holder" unless $announced++;
        if ($remaining <= 0) {
          $ENV{WIPNOTE_CHECK_WAIT_SECONDS} = 0;
          chomp $holder;
          run_unlocked("$path: wait limit reached for heavy check: $holder");
        }
      }
      last if current();
    }
    seek($lock, 0, 0) or fail();
    truncate($lock, 0) or fail();
    syswrite($lock, "go-test-streaming.sh PID $$\n") or fail();
    if (fileno($lock) == 9) {
      fcntl($lock, F_SETFD, 0) or die "inherit check lock: $!";
    } else {
      defined dup2(fileno($lock), 9) or die "inherit check lock: $!";
    }
    $ENV{WIPNOTE_CHECK_HOLDER} = $$;
    exec @ARGV or die "run streaming tests: $!";
  ' "$BASH" "$0" "$@"
fi
unset WIPNOTE_STREAM_SETUP
if [[ "${WIPNOTE_CHECK_HOLDER:-}" == "$$" ]]; then
  clear_check_holder() {
    perl -e 'open my $lock, "+<&=9" or die "inherit check lock: $!";
             truncate($lock, 0) or die "clear check holder: $!";'
  }
  trap clear_check_holder EXIT
fi

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
if REPO_ROOT="$(git -C "$SCRIPT_DIR" rev-parse --show-toplevel 2>/dev/null)"; then
    :
else
    REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
fi
cd "$REPO_ROOT"

if ! command -v jq >/dev/null 2>&1; then
    echo "go-test-streaming: jq is required (reconstructs human-readable text from -json events)" >&2
    exit 1
fi

ARGS=("$@")
if [ ${#ARGS[@]} -eq 0 ]; then
    ARGS=("./...")
fi

# Default -timeout is 40m: cmd/wipnote takes ~17m under load, past go's 10m
# default. GO_TEST_TIMEOUT overrides it; an explicit -timeout argument wins.
TIMEOUT_ARGS=()
HAS_TIMEOUT=0
for a in "${ARGS[@]}"; do
    case "$a" in
        -timeout|-timeout=*|--timeout|--timeout=*|-test.timeout|-test.timeout=*) HAS_TIMEOUT=1 ;;
    esac
done
if [ "$HAS_TIMEOUT" -eq 0 ]; then
    TIMEOUT_ARGS=(-timeout "${GO_TEST_TIMEOUT:-40m}")
fi

LOG_DIR="${TMPDIR:-/tmp}/wipnote-go-test-streaming"
mkdir -p "$LOG_DIR"
LOG_FILE="${LOG_DIR}/$(date +%Y%m%dT%H%M%S).jsonl"

echo "go-test-streaming: go test -json ${TIMEOUT_ARGS[*]:-} ${ARGS[*]}"
echo "go-test-streaming: raw event log -> ${LOG_FILE}"
echo

set -o pipefail
go test -json ${TIMEOUT_ARGS[@]+"${TIMEOUT_ARGS[@]}"} "${ARGS[@]}" 9>&- 2>&1 | tee "$LOG_FILE" 9>&- | jq 9>&- -r '.Output // empty'
STATUS=${PIPESTATUS[0]}

echo
if [ "$STATUS" -ne 0 ]; then
    LAST_RUN=$(jq -r 'select(.Action=="run") | .Test' "$LOG_FILE" 2>/dev/null | tail -1)
    if [ -n "$LAST_RUN" ]; then
        LAST_PACKAGE=$(jq -r --arg t "$LAST_RUN" 'select(.Action=="run" and .Test==$t) | .Package' "$LOG_FILE" 2>/dev/null | tail -1)
        LAST_CONCLUDED=$(jq -r --arg t "$LAST_RUN" 'select(.Test==$t and (.Action=="pass" or .Action=="fail" or .Action=="skip")) | .Action' "$LOG_FILE" 2>/dev/null | tail -1)
        if [ -z "$LAST_CONCLUDED" ]; then
            # Only the "never concluded" case is the anonymous-death signature
            # this script exists to catch — a concluded last test just means
            # a normal --- FAIL/PASS already printed above named its own
            # failure, and adding a second message here would only muddy it.
            echo "go-test-streaming: exit ${STATUS}. Last test to start was ${LAST_RUN} (${LAST_PACKAGE}) and it never concluded — the process most likely died inside it (hard exit, panic, or was killed)."
        fi
    else
        echo "go-test-streaming: exit ${STATUS}. No test ever started running — check build/compile output above."
    fi
    echo "go-test-streaming: full event log preserved at ${LOG_FILE}"
fi

exit "$STATUS"
