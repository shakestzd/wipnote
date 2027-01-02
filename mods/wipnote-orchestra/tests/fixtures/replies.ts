// Recorded from the Go commands by TestModReplies in cmd/wipnote. Do not edit.

/** What `wipnote usage switch` prints, by case. */
export const GO_SWITCH = {
  switch: '{"action":"switch","id":"delivery1"}',
  attachment: '',
  queued: '{"action":"held","notice":"A prompt is already held. This prompt was saved separately. Prompt held. Type /clear to switch or run wipnote usage keep and resend here.","id":"delivery2"}',
  may: '{"action":"switch","id":"delivery1"}',
  waiting: '{"action":"waiting","notice":"Prompt held. Waiting for ownership before submitting."}',
  claimed: '{"action":"claimed","id":"delivery1","prompt":"move me"}',
  elsewhere: '{"action":"done"}',
  cancel: '{"action":"leave","notice":"Switch cancelled. Your prompt goes back to you."}',
  returned: '{"action":"returned","notice":"Switch cancelled. Prompt returned. move me","id":"delivery1","prompt":"move me"}',
  manual: '{"action":"leave","notice":"Prompt held. Type /clear to switch or run wipnote usage keep."}',
  heldHere: '{"action":"manual","notice":"Prompt held. Type /clear to switch or run wipnote usage keep and resend here."}',
  movedManual: '{"action":"done","notice":"Work moved from session-1 to fresh. Your held prompt is not sent yet. Send a follow-up to start the turn."}',
  mayCancel: '{"action":"leave","notice":"Switch cancelled. Your prompt goes back to you."}',
  vetoed: '{"action":"leave","notice":"Switch cancelled. Your prompt is held."}',
  explicitVetoed: '{"action":"leave","notice":"Fresh start not available here. This session was kept with wipnote usage keep, or it has changed."}',
  explicit: '{"action":"switch"}',
  ask: '{"action":"ask","notice":"Prompt held. Type /clear to switch or run wipnote usage keep and resend here.","id":"delivery1"}',
  expiredAsk: '{"action":"ask","notice":"The held prompt expired. Prompt returned. move me\\n\\nPrompt held. Type /clear to switch or run wipnote usage keep and resend here.","id":"delivery2","prompt":"move me"}',
  expiredSwitch: '{"action":"switch","notice":"The held prompt expired. Prompt returned. move me","id":"delivery2","prompt":"move me"}',
  expiredLeave: '{"action":"leave","notice":"The held prompt expired. Prompt returned. move me","prompt":"move me"}',
  leave: '{"action":"leave"}',
} as const

/** What `wipnote usage cold` prints, by case. */
export const GO_COLD = {
  opened: '{"switch_at":250000,"session":"session-1","cold":true,"fresh_start":true,"context":200000,"resume_units":250000,"fresh_units":37500,"warm_until":"2026-12-26T12:00:00Z","handoff":"/p/.wipnote/sessions/session-1/handoff.md","label":"cache cold · resuming ~250k units · fresh start ~38k (configured)","opened":"t9"}',
  openedDraft: '{"switch_at":250000,"session":"session-1","cold":true,"fresh_start":true,"context":200000,"resume_units":250000,"fresh_units":37500,"warm_until":"2026-12-26T12:00:00Z","handoff":"/p/.wipnote/sessions/session-1/handoff.md","label":"cache cold · resuming ~250k units · fresh start ~38k (configured)","opened":"t9","draft_saved":true,"draft_file":"draft-prompt.1.md"}',
  notOpened: '{"switch_at":250000,"session":"session-1","cold":true,"fresh_start":true,"context":200000,"resume_units":250000,"fresh_units":37500,"warm_until":"2026-12-26T12:00:00Z","prompt":"keep going","handoff":"/p/.wipnote/sessions/session-1/handoff.md","label":"cache cold · resuming ~250k units · fresh start ~38k (configured)","opened":"","open_error":"not inside a herdr pane"}',
  unsure: '{"switch_at":250000,"session":"session-1","cold":true,"fresh_start":true,"context":200000,"resume_units":250000,"fresh_units":37500,"warm_until":"2026-12-26T12:00:00Z","prompt":"keep going","handoff":"/p/.wipnote/sessions/session-1/handoff.md","label":"cache cold · resuming ~250k units · fresh start ~38k (configured)","opened":"","open_error":"the new tab may have opened: herdr-app tab.new","uncertain":true}',
  unsureDraft: '{"switch_at":250000,"session":"session-1","cold":true,"fresh_start":true,"context":200000,"resume_units":250000,"fresh_units":37500,"warm_until":"2026-12-26T12:00:00Z","prompt":"keep going","handoff":"/p/.wipnote/sessions/session-1/handoff.md","label":"cache cold · resuming ~250k units · fresh start ~38k (configured)","opened":"","open_error":"the new tab may have opened: herdr-app tab.new","uncertain":true,"draft_saved":true,"draft_file":"draft-prompt.1.md"}',
  noHandoff: '{"switch_at":250000,"session":"session-1","cold":true,"fresh_start":false,"context":200000,"resume_units":250000,"warm_until":"2026-12-26T12:00:00Z","prompt":"keep going","opened":"","open_error":"no handoff was written"}',
  refused: '{"switch_at":250000,"session":"session-1","cold":true,"fresh_start":false,"context":200000,"resume_units":250000,"warm_until":"2026-12-26T12:00:00Z","not_ready":"Fresh start not available here. This session was kept with wipnote usage keep, or it has changed.","opened":"","open_error":"Fresh start not available here. This session was kept with wipnote usage keep, or it has changed."}',
} as const
