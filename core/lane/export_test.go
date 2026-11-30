package lane

// SetBeforeCutForTest runs f after Open has looked at the item branch and
// before it cuts it, so a test can play another process that creates the
// branch in that window. It returns a func that restores the old hook.
func SetBeforeCutForTest(f func()) (restore func()) {
	old := beforeCut
	beforeCut = f
	return func() { beforeCut = old }
}
