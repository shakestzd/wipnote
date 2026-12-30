package cloud

import (
	"slices"
	"testing"
)

// testRecord is a valid record of state.
func testRecord(state State) Session {
	return Session{State: state, Reason: ReasonNoAnswer, SessionID: "session_abc", URL: "https://claude.ai/code/session_abc",
		Branch: "main", Commit: "c0", Pane: "w1:p2", TerminalID: "t-w1:p2"}
}

func TestLoad_WantsTheFieldsOfTheState(t *testing.T) {
	t.Parallel()
	pane, terminal, reason := func(s *Session) { s.Pane = "" }, func(s *Session) { s.TerminalID = "" }, func(s *Session) { s.Reason = "" }
	all := []State{StateStarting, StateWaiting, StateTimedOut, StateStarted, StateFailed}
	for name, tc := range map[string]struct {
		spoil func(s *Session)
		bad   []State
	}{
		"whole":          {func(*Session) {}, nil},
		"no pane":        {pane, []State{StateStarting, StateWaiting, StateTimedOut, StateStarted}},
		"no terminal":    {terminal, []State{StateStarting, StateWaiting, StateTimedOut, StateStarted}},
		"closed pane":    {func(s *Session) { pane(s); terminal(s) }, []State{StateStarting, StateWaiting, StateTimedOut}},
		"no reason":      {reason, []State{StateWaiting, StateTimedOut, StateFailed}},
		"unknown reason": {func(s *Session) { s.Reason = "what the screen said" }, all},
		"no session":     {func(s *Session) { s.SessionID = "" }, []State{StateStarted}},
		"no link":        {func(s *Session) { s.URL = "" }, []State{StateStarted}},
		"no branch":      {func(s *Session) { s.Branch = "" }, all},
		"no commit":      {func(s *Session) { s.Commit = "" }, all},
		"unknown state":  {func(s *Session) { s.State = "paused" }, all},
	} {
		for _, state := range all {
			s := testRecord(state)
			tc.spoil(&s)
			if s.valid() == slices.Contains(tc.bad, state) {
				t.Errorf("%s in state %s: valid = %v", name, state, s.valid())
			}
		}
	}
}

func TestAdvance_StateOnlyMovesForward(t *testing.T) {
	t.Parallel()
	order := []State{StateStarting, StateTimedOut, StateWaiting, StateStarted}
	e := newEnv(t, "")
	for i, from := range append(order, StateFailed) {
		for j, to := range append(order, StateFailed) {
			run, err := e.claude.Store.CreateRun("dlg-0000000000" + string(rune('a'+i)) + string(rune('a'+j)))
			if err != nil {
				t.Fatal(err)
			}
			set := func(to State) Session {
				got, err := advance(run, func(Session) (Session, error) { return testRecord(to), nil })
				if err != nil {
					t.Fatal(err)
				}
				return got
			}
			set(from)
			want := to
			if j < i || from.ended() {
				want = from
			}
			if got := set(to); got != testRecord(want) {
				t.Errorf("%s then %s = %+v, want %s", from, to, got, want)
			}
		}
	}
}
