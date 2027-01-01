package extension

import (
	"archive/zip"
	"encoding/json"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"unicode/utf8"
)

type manifest struct {
	ManifestVersion int               `json:"manifest_version"`
	Name            string            `json:"name"`
	Version         string            `json:"version"`
	Description     string            `json:"description"`
	Permissions     []string          `json:"permissions"`
	Icons           map[string]string `json:"icons"`
	Action          struct {
		DefaultIcon map[string]string `json:"default_icon"`
	} `json:"action"`
	Background struct {
		ServiceWorker string `json:"service_worker"`
	} `json:"background"`
}

func readManifest(t *testing.T) (manifest, map[string]json.RawMessage) {
	t.Helper()
	data, err := os.ReadFile("manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	var m manifest
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &keys); err != nil {
		t.Fatal(err)
	}
	return m, keys
}

func TestManifestAsksForLittle(t *testing.T) {
	m, keys := readManifest(t)
	if m.ManifestVersion != 3 || m.Name != "wipnote cloud setup" || m.Version == "" {
		t.Errorf("manifest_version %d, name %q, version %q", m.ManifestVersion, m.Name, m.Version)
	}
	if n := utf8.RuneCountInString(m.Description); n == 0 || n > 132 {
		t.Errorf("description has %d characters, want 1 to 132", n)
	}
	slices.Sort(m.Permissions)
	if want := []string{"activeTab", "scripting"}; !slices.Equal(m.Permissions, want) {
		t.Errorf("permissions %v, want %v", m.Permissions, want)
	}
	for _, key := range []string{"host_permissions", "optional_permissions", "optional_host_permissions", "content_scripts", "options_page", "options_ui"} {
		if _, found := keys[key]; found {
			t.Errorf("manifest has %q", key)
		}
	}
	if _, found := keys["action"]; !found {
		t.Error("manifest has no action, so there is no toolbar icon to click")
	}
}

func TestManifestFilesExist(t *testing.T) {
	m, _ := readManifest(t)
	for _, file := range []string{m.Background.ServiceWorker, "fill.js"} {
		if info, err := os.Stat(file); err != nil || info.IsDir() {
			t.Errorf("file %q is missing: %v", file, err)
		}
	}
	for field, icons := range map[string]map[string]string{"icons": m.Icons, "action.default_icon": m.Action.DefaultIcon} {
		if len(icons) != 4 {
			t.Errorf("%s names %d sizes, want 16, 32, 48 and 128", field, len(icons))
		}
		for _, size := range []string{"16", "32", "48", "128"} {
			checkPNG(t, field, icons[size], size)
		}
	}
}

func checkPNG(t *testing.T, field, file, size string) {
	t.Helper()
	f, err := os.Open(file)
	if err != nil {
		t.Errorf("%s %s: %v", field, size, err)
		return
	}
	defer f.Close()
	cfg, err := png.DecodeConfig(f)
	if err != nil {
		t.Errorf("%s: %v", file, err)
		return
	}
	if want, _ := strconv.Atoi(size); cfg.Width != want || cfg.Height != want {
		t.Errorf("%s is %dx%d, want %d", file, cfg.Width, cfg.Height, want)
	}
}

func TestWorker(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed, so worker.js cannot run")
	}
	out, err := exec.Command(node, "--test", "testdata/worker.test.mjs").CombinedOutput()
	if err != nil {
		t.Fatalf("node --test: %v\n%s", err, out)
	}
}

func TestPackageHoldsOnlyTheExtension(t *testing.T) {
	if _, err := exec.LookPath("zip"); err != nil {
		t.Skip("zip is not installed, so the package script cannot run")
	}
	m, _ := readManifest(t)
	dir := t.TempDir()
	script := filepath.Join("..", "..", "..", "scripts", "package-extension.sh")
	// A second run must replace the archive, not add to it.
	for range 2 {
		if out, err := exec.Command("bash", script, dir).CombinedOutput(); err != nil {
			t.Fatalf("package script: %v\n%s", err, out)
		}
	}
	r, err := zip.OpenReader(filepath.Join(dir, "wipnote-extension-"+m.Version+".zip"))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	var names []string
	for _, f := range r.File {
		names = append(names, f.Name)
		if f.Name == "fill.js" {
			checkSameAsEmbedded(t, f)
		}
	}
	slices.Sort(names)
	want := []string{"fill.js", "icons/icon-128.png", "icons/icon-16.png", "icons/icon-32.png", "icons/icon-48.png", "manifest.json", "worker.js"}
	if !slices.Equal(names, want) {
		t.Errorf("zip holds %v, want %v", names, want)
	}
}

func checkSameAsEmbedded(t *testing.T, f *zip.File) {
	t.Helper()
	rc, err := f.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	data, err := io.ReadAll(rc)
	if err != nil {
		t.Fatal(err)
	}
	if FillScript == "" || string(data) != FillScript {
		t.Error("fill.js in the zip differs from FillScript")
	}
}
