package limits

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

var levelNow = time.Date(2026, 12, 7, 14, 0, 0, 0, time.UTC)

func levelMeter(kind string, percent float64, age time.Duration) Meter {
	return Meter{Provider: "claude", Kind: kind, Percent: percent,
		ResetsAt: levelNow.Add(24 * time.Hour), TakenAt: levelNow.Add(-age)}
}

func TestHotMetersLevels(t *testing.T) {
	end := levelNow.Add(time.Hour)
	projected := levelMeter("weekly_all", 20, 0)
	projected.ProjectedExhaustion = &end
	other := levelMeter("weekly_all", 99, 0)
	other.Provider = "codex"
	cases := []struct {
		name  string
		meter Meter
		want  int // 0 means not hot
	}{
		{"below", levelMeter("weekly_all", 69.9, 0), 0},
		{"at warn", levelMeter("weekly_all", 70, 0), LevelWarn},
		{"below critical", levelMeter("five_hour", 89, 0), LevelWarn},
		{"at critical", levelMeter("weekly_scoped", 90, 0), LevelCritical},
		{"projection below percent", projected, LevelWarn},
		{"six hours old", levelMeter("weekly_all", 95, 6*time.Hour), LevelCritical},
		{"stale", levelMeter("weekly_all", 95, 6*time.Hour+time.Minute), 0},
		{"spend limit has no routing rule", levelMeter("spend_limit", 99, 0), 0},
		{"another provider", other, 0},
	}
	for _, c := range cases {
		got := HotMeters(Report{Meters: []Meter{c.meter}}, Thresholds{Warn: 70, Critical: 90}, levelNow)
		level := 0
		if len(got) == 1 {
			level = got[0].Level
		}
		if level != c.want {
			t.Errorf("%s: level %d, want %d", c.name, level, c.want)
		}
	}
}

func TestHotMetersOffAtZeroWarn(t *testing.T) {
	got := HotMeters(Report{Meters: []Meter{levelMeter("weekly_all", 99, 0)}}, Thresholds{Critical: 90}, levelNow)
	if len(got) != 0 {
		t.Fatalf("got %v", got)
	}
}

func TestReadThresholds(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := t.TempDir()
	if got := ReadThresholds(dir); got != (Thresholds{Warn: 70, Critical: 90}) {
		t.Fatalf("defaults %+v", got)
	}
	write := func(name, body string) {
		path := filepath.Join(dir, ".wipnote", name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("config.json", `{"usage":{"warnPercent":50,"criticalPercent":60}}`)
	write("config.local.json", `{"usage":{"warnPercent":0}}`)
	if got := ReadThresholds(dir); got != (Thresholds{Warn: 0, Critical: 60}) {
		t.Fatalf("layered %+v", got)
	}
	write("config.local.json", `{"usage":{"warnPercent":"lots","criticalPercent":-1}}`)
	if got := ReadThresholds(dir); got != (Thresholds{Warn: 70, Critical: 90}) {
		t.Fatalf("bad values %+v", got)
	}
}
