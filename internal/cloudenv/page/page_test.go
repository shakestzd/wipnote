package page

import (
	"encoding/json"
	"encoding/xml"
	"html"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/internal/cloudenv/definition"
	"github.com/shakestzd/wipnote/internal/cloudenv/target"
)

func renderCloud(t *testing.T, d definition.Definition, repo string) string {
	t.Helper()
	b, err := Render(d, repo)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestCloudSharedSettings(t *testing.T) {
	d := definition.Definition{Name: "unique-project", Network: "limited", Hosts: []string{"assets.example", "cdn.example"},
		Variables: map[string]string{"KEY": `</script>"&'`}, Checks: []definition.Command{{Dir: "core", Run: "go test"}}}
	doc := renderCloud(t, d, "me/repo")
	_, rest, _ := strings.Cut(doc, `id="all">`)
	raw, _, _ := strings.Cut(rest, "</script>")
	var data struct {
		Script, Variables, Repository, Network, Hosts, Name string
		WipnoteCloudEnvironment                             int
	}
	if err := json.Unmarshal([]byte(raw), &data); err != nil {
		t.Fatal(err)
	}
	if data.Script != target.SetupScript(d, target.WorkDir) || data.Variables != target.Variables(d) || data.Repository != "me/repo" || data.Network != "limited" || data.Hosts != "assets.example\ncdn.example" || data.Name != "unique-project" || data.WipnoteCloudEnvironment != 1 {
		t.Errorf("wrong settings %s", raw)
	}
	for _, s := range []string{"{{", "#ZgotmplZ", `</script>"&`} {
		if strings.Contains(doc, s) {
			t.Errorf("found %s", s)
		}
	}
	for _, s := range []string{"(cd core &amp;&amp; go test)", "1 variable<", `<link rel="icon" href="data:image/svg&#43;xml,%3Csvg`, "assets.example", "cdn.example", "@11.9.0", "sha256-g3pvpbDHNrUrveKythkPMF2j/J7UFoHbUyFQcFe1yEY=", "aria-label=\"Read setup script\"", "title=\"Copy setup script\""} {
		if !strings.Contains(doc, s) {
			t.Error(s)
		}
	}
	for _, kind := range target.Targets {
		if !strings.Contains(doc, `type="radio" name="cloud" value="`+kind.Name+`"`) || !strings.Contains(doc, "</svg>\n"+kind.Name+"</label>") {
			t.Error(kind.Name)
		}
	}
}

func TestCloudNetworksAndEmptyFields(t *testing.T) {
	for level, label := range map[string]string{"none": "None", "limited": "Limited", "full": "Full"} {
		doc := renderCloud(t, definition.Definition{Name: "app", Network: level}, "")
		for _, v := range []string{"<dt>Network access</dt><dd>" + label + "</dd>", "Add your project's repository", "0 variables"} {
			if !strings.Contains(doc, v) {
				t.Error(v)
			}
		}
		if strings.Contains(doc, `data-copy="repo"`) || strings.Contains(doc, `data-copy="vars"`) {
			t.Error("empty copy button")
		}
	}
}

func TestCloudBookmark(t *testing.T) {
	doc := renderCloud(t, definition.Definition{Name: "unique-project"}, "me/repo")
	_, rest, _ := strings.Cut(doc, `id="mark" href="javascript:`)
	encoded, _, _ := strings.Cut(rest, `"`)
	got, err := url.PathUnescape(html.UnescapeString(encoded))
	src, readErr := os.ReadFile("bookmark.js")
	if err != nil || readErr != nil || got != string(src) || strings.Contains(got, "unique-project") || strings.Contains(got, "me/repo") {
		t.Fatal("bookmark differs from standalone source", err, readErr)
	}
}

func TestCloudActionRows(t *testing.T) {
	d := definition.Definition{Name: "sample", Network: "limited", Variables: map[string]string{"MODE": "test"}, Checks: []definition.Command{{Run: "go test"}}}
	doc := renderCloud(t, d, "")
	main, _, _ := strings.Cut(doc, "</main>")
	for _, s := range []string{" columns:", "main:has(", "wipnote cloud env export", "MODE=test", "go test", "#!/usr/bin/env bash", "id=\"shared\""} {
		if strings.Contains(main, s) {
			t.Errorf("unexpected %s", s)
		}
	}
	for name, addr := range map[string]string{"Codex": "https://chatgpt.com/settings/codex-cloud", "Antigravity": "https://antigravity.google.com"} {
		_, rest, _ := strings.Cut(main, `<ol class="how" data-cloud="`+name+`"`)
		rows, _, _ := strings.Cut(rest, "</ol>")
		if !strings.Contains(rows, `href="`+addr+`"`) || !strings.Contains(rows, "</svg>Open</a>") {
			t.Errorf("%s missing open link", name)
		}
		checkActionOrder(t, name, rows)
		for _, field := range []string{"script", "vars", "check"} {
			for _, attr := range []string{"data-copy", "data-read"} {
				if strings.Count(rows, attr+`="`+field+`"`) != 1 {
					t.Errorf("%s missing %s for %s", name, attr, field)
				}
			}
		}
	}
	_, rest, _ := strings.Cut(main, `<section data-cloud="Claude">`)
	claude, after, _ := strings.Cut(rest, "</section>")
	if !strings.Contains(claude, `data-btn="outline" href="https://claude.ai/code"`) {
		t.Error("Claude has no open button in its steps")
	}
	for _, label := range []string{"<dt>Setup script", "<dt>Environment variables", "<dt>Check message"} {
		if !strings.Contains(claude, label) || strings.Contains(after, label) {
			t.Error(label)
		}
	}
}

func checkActionOrder(t *testing.T, name, rows string) {
	t.Helper()
	var actions []string
	for _, row := range strings.Split(rows, "</li>") {
		if strings.Contains(row, "</svg>Open</a>") {
			actions = append(actions, "open")
		}
		_, rest, ok := strings.Cut(row, `data-read="`)
		if !ok {
			continue
		}
		field, _, _ := strings.Cut(rest, `"`)
		if !strings.Contains(row, `data-copy="`+field+`"`) {
			t.Errorf("%s: missing copy for %s in its row", name, field)
		}
		actions = append(actions, field)
	}
	want := map[string]string{"Codex": "open vars script check", "Antigravity": "open script vars check"}
	if got := strings.Join(actions, " "); got != want[name] {
		t.Errorf("%s actions %s", name, got)
	}
}

func TestCloudIgnoresInactiveDomains(t *testing.T) {
	for _, level := range []string{"none", "full"} {
		doc := renderCloud(t, definition.Definition{Name: "app", Network: level, Hosts: []string{"hidden.example"}}, "")
		if strings.Contains(doc, "hidden.example") || strings.Contains(doc, "<dt>Allowed domains</dt>") {
			t.Errorf("%s includes inactive domains", level)
		}
	}
}

// A browser reads the tab icon as XML, which is stricter than the page.
func TestCloudTabIcon(t *testing.T) {
	mark, err := readLogo("wipnote")
	if err != nil {
		t.Fatal(err)
	}
	svg, err := url.PathUnescape(strings.TrimPrefix(string(tabIcon(mark)), "data:image/svg+xml,"))
	if err != nil {
		t.Fatal(err)
	}
	var root struct {
		XMLName xml.Name `xml:"http://www.w3.org/2000/svg svg"`
	}
	if err := xml.Unmarshal([]byte(svg), &root); err != nil {
		t.Errorf("the icon is not an SVG image: %v", err)
	}
}
