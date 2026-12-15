package hooks

import (
	"strings"
	"testing"
)

func TestSummariseReadInput(t *testing.T) {
	tests := []struct {
		name  string
		input map[string]any
		want  string
	}{
		{
			name:  "path only",
			input: map[string]any{"file_path": "/src/main.go"},
			want:  "/src/main.go",
		},
		{
			name:  "path with offset and limit",
			input: map[string]any{"file_path": "/src/main.go", "offset": float64(100), "limit": float64(50)},
			want:  "/src/main.go [100:150]",
		},
		{
			name:  "path with offset only",
			input: map[string]any{"file_path": "/src/main.go", "offset": float64(100)},
			want:  "/src/main.go [100:]",
		},
		{
			name:  "path with limit only",
			input: map[string]any{"file_path": "/src/main.go", "limit": float64(50)},
			want:  "/src/main.go [:50]",
		},
		{
			name:  "no path returns Read",
			input: map[string]any{},
			want:  "Read",
		},
		{
			name:  "nil input returns Read",
			input: nil,
			want:  "Read",
		},
		{
			name:  "zero offset and limit omits range",
			input: map[string]any{"file_path": "/src/main.go", "offset": float64(0), "limit": float64(0)},
			want:  "/src/main.go",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := summariseReadInput(tt.input)
			if got != tt.want {
				t.Errorf("summariseReadInput() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSummariseInputReadDispatch(t *testing.T) {
	// Verify SummariseInput dispatches to summariseReadInput for Read tool.
	input := map[string]any{"file_path": "/foo.go", "offset": float64(10), "limit": float64(20)}
	got := SummariseInput("Read", input)
	want := "/foo.go [10:30]"
	if got != want {
		t.Errorf("SummariseInput(Read) = %q, want %q", got, want)
	}
}

func TestSummariseInputNonRead(t *testing.T) {
	// Non-Read tools should use the old path-only logic.
	input := map[string]any{"file_path": "/foo.go", "offset": float64(10)}
	got := SummariseInput("Write", input)
	want := "/foo.go"
	if got != want {
		t.Errorf("SummariseInput(Write) = %q, want %q", got, want)
	}
}

func TestToInt(t *testing.T) {
	tests := []struct {
		name string
		val  any
		want int
	}{
		{"float64", float64(42), 42},
		{"int", int(7), 7},
		{"int64", int64(99), 99},
		{"string", "10", 0},
		{"nil", nil, 0},
		{"bool", true, 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := toInt(tt.val)
			if got != tt.want {
				t.Errorf("toInt(%v) = %d, want %d", tt.val, got, tt.want)
			}
		})
	}
}

// Claude Code's Code Mode runs model-written JavaScript through the REPL tool,
// with the source in tool_input.code (feat-c52e8eba). The summary is the first
// line that says something, so a session view names the script and does not
// show a JSON blob.
func TestSummariseInputREPL(t *testing.T) {
	long := strings.Repeat("x", 200)
	tests := []struct {
		name string
		code string
		want string
	}{
		{"first line", "const files = await $`rg -l foo src`.text();\nreturn files;", "const files = await $`rg -l foo src`.text();"},
		{"skips blank lines", "\n\n  const a = 1;\nconst b = 2;", "const a = 1;"},
		{"truncates", long, long[:120] + "…"},
		{"empty code", "  \n", "REPL"},
	}
	described := map[string]any{"code": "const a = 1;", "description": "List docs/guides and read two file heads"}
	if got, want := SummariseInput("REPL", described), "List docs/guides and read two file heads"; got != want {
		t.Errorf("SummariseInput(REPL with description) = %q, want %q", got, want)
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := SummariseInput("REPL", map[string]any{"code": tt.code})
			if got != tt.want {
				t.Errorf("SummariseInput(REPL) = %q, want %q", got, tt.want)
			}
		})
	}
}
