package session

import "context"

func Watch(ctx context.Context, d Deps, name string, o WaitOptions, emit func(line string)) (WaitResult, error) {
	return WatchTo(ctx, d, name, o, func(line string) error { emit(line); return nil })
}

func WatchAll(ctx context.Context, d Deps, o WaitOptions, emit func(line string)) (WaitResult, error) {
	return WatchTo(ctx, d, "", o, func(line string) error { emit(line); return nil })
}
