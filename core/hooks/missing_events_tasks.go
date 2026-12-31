package hooks

// Only Claude's native tool raises this event. A block decision cancels creation.
func TaskCreated(*CloudEvent) (*HookResult, error) {
	return &HookResult{Decision: "block", Reason: "The wipnote task mod did not handle this call. No task was saved. Use wipnote task create --stdin-json --json."}, nil
}

// Legacy tasks may still finish after the user installs the mod.
func TaskCompleted(*CloudEvent) (*HookResult, error) {
	return &HookResult{Continue: true}, nil
}
