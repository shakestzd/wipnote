//go:build !linux && !darwin

package session

import "errors"

func systemLoad() (float64, swapReading, error) {
	return 0, swapReading{free: -1}, errors.New("machine load and swap unavailable on this platform")
}
