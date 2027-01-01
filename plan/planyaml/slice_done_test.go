package planyaml

import "testing"

func TestSliceDone(t *testing.T) {
	status := func(id string) string {
		return map[string]string{"feat-done": "done", "feat-open": "in-progress"}[id]
	}
	cases := []struct {
		name   string
		slice  PlanSlice
		lookup func(string) string
		want   bool
	}{
		{"stored done", PlanSlice{ExecutionStatus: "done"}, status, true},
		{"stored superseded", PlanSlice{ExecutionStatus: "superseded"}, status, true},
		{"stored done, feature open", PlanSlice{ExecutionStatus: "done", FeatureID: "feat-open"}, status, true},
		{"promoted, feature done", PlanSlice{ExecutionStatus: "promoted", FeatureID: "feat-done"}, status, true},
		{"promoted, feature open", PlanSlice{ExecutionStatus: "promoted", FeatureID: "feat-open"}, status, false},
		{"promoted, feature unreadable", PlanSlice{ExecutionStatus: "promoted", FeatureID: "feat-gone"}, status, false},
		{"promoted, no lookup", PlanSlice{ExecutionStatus: "promoted", FeatureID: "feat-done"}, nil, false},
		{"not started", PlanSlice{}, status, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := SliceDone(c.slice, c.lookup); got != c.want {
				t.Errorf("SliceDone = %v, want %v", got, c.want)
			}
		})
	}
}
