package gitwatch

import "context"

// tailRunner is a Runner that can drop all but the end of stdout while the
// command still runs.
type tailRunner interface {
	RunTail(ctx context.Context, keep int, name string, args ...string) (stdout, stderr []byte, exitCode int, err error)
}

// RunTail runs a command whose output can be huge and of which only the last
// keep bytes matter. A Runner that is no tailRunner returns all of it.
func RunTail(ctx context.Context, r Runner, keep int, name string, args ...string) ([]byte, []byte, int, error) {
	if t, ok := r.(tailRunner); ok {
		return t.RunTail(ctx, keep, name, args...)
	}
	return r.Run(ctx, name, args...)
}

// RunTail implements tailRunner.
func (r ExecRunner) RunTail(ctx context.Context, keep int, name string, args ...string) ([]byte, []byte, int, error) {
	stdout := &tailBuffer{keep: keep}
	stderr, code, err := r.exec(ctx, stdout, name, args...)
	return stdout.Bytes(), stderr, code, err
}

// tailBuffer is a writer that holds the last keep bytes written to it, in at
// most twice that much memory.
type tailBuffer struct {
	keep int
	data []byte
}

func (b *tailBuffer) Write(p []byte) (int, error) {
	n := len(p)
	p = p[max(0, n-b.keep):]
	if len(b.data)+len(p) > 2*b.keep {
		b.data = append(b.data[:0], b.Bytes()...)
	}
	b.data = append(b.data, p...)
	return n, nil
}

func (b *tailBuffer) Bytes() []byte { return b.data[max(0, len(b.data)-b.keep):] }
