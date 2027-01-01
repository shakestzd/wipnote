// Package page renders a read-only cloud environment from its stored definition.
package page

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"net/url"
	"strings"

	"github.com/shakestzd/wipnote/internal/cloudenv/definition"
	"github.com/shakestzd/wipnote/internal/cloudenv/target"
)

//go:embed page.gohtml
var markup string

//go:embed page.css
var styles string

//go:embed page.js
var script string

//go:embed bookmark.js
var bookmark string

// The wipnote mark, drawn after docs/assets/favicon.png, and the product logos,
// one file for each target name. Their source: THIRD-PARTY-NOTICES.md.
//
//go:embed logos
var logos embed.FS

type settings struct {
	Version    int    `json:"wipnoteCloudEnvironment"`
	Name       string `json:"name"`
	Repository string `json:"repository,omitempty"`
	Network    string `json:"network"`
	Hosts      string `json:"hosts"`
	Script     string `json:"script"`
	Variables  string `json:"variables"`
}

type view struct {
	Name  string
	Logo  template.HTML
	Steps []target.Step
}

var layout = template.Must(template.New("environment").Parse(markup))

// Render uses the same setup files and instructions as export and show.
func Render(d definition.Definition, repository string) ([]byte, error) {
	data := settings{1, d.Name, repository, d.Network, target.Domains(d), target.SetupScript(d, target.WorkDir), target.Variables(d)}
	mark, err := readLogo("wipnote")
	if err != nil {
		return nil, err
	}
	var views []view
	for _, kind := range target.Targets {
		logo, err := readLogo(kind.Name)
		if err != nil {
			return nil, err
		}
		v := view{Name: kind.Name, Logo: logo}
		if kind.Name != "Claude" {
			v.Steps = kind.Directions(d)
		}
		views = append(views, v)
	}
	labels := map[string]string{definition.NetworkNone: "None", definition.NetworkLimited: "Limited", definition.NetworkFull: "Full"}
	var out bytes.Buffer
	// Only embedded assets are trusted. The template escapes every project value.
	err = layout.Execute(&out, map[string]any{
		"CSS": template.CSS(styles), "JS": template.JS(script),
		"Bookmark": template.URL("javascript:" + url.PathEscape(bookmark)),
		"Mark":     mark, "Icon": tabIcon(mark),
		"Settings": data, "Views": views, "Network": labels[d.Network],
		"Lines": strings.Count(data.Script, "\n"), "Count": len(d.Variables), "Check": target.CheckStep(d),
	})
	return out.Bytes(), err
}

func readLogo(name string) (template.HTML, error) {
	svg, err := logos.ReadFile("logos/" + strings.ToLower(name) + ".svg")
	if err != nil {
		return "", fmt.Errorf("logo of %s: %w", name, err)
	}
	return template.HTML(svg), nil
}

// tabIcon is the mark as a browser tab icon. An icon takes no colour from the
// page and needs its namespace, so both are set here.
func tabIcon(mark template.HTML) template.URL {
	svg := strings.Replace(string(mark), `fill="currentColor"`, `xmlns="http://www.w3.org/2000/svg" fill="#8fb300"`, 1)
	return template.URL("data:image/svg+xml," + url.PathEscape(svg))
}
