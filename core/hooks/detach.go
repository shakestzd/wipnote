package hooks

import "syscall"

// DetachAttr is the process setting for a background child that must outlive
// the hook which started it.
func DetachAttr() *syscall.SysProcAttr { return detachAttr() }
