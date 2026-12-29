//go:build !linux && !darwin

package config

import (
	"errors"
	"io/fs"
	"os"
)

// exchangeFiles is not available here, so changing a file is refused.
func exchangeFiles(*os.Root, string, string) error { return errors.ErrUnsupported }

func hardLinked(fs.FileInfo) bool { return false }
