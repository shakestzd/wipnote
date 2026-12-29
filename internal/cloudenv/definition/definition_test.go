package definition

import (
	"reflect"
	"strings"
	"testing"
)

// valid is a small definition every check accepts.
func valid() Definition {
	return Definition{
		Name:      "app",
		Network:   NetworkLimited,
		Hosts:     []string{"npm.acme.dev", "*.acme.io"},
		Variables: map[string]string{"MODE": "test", "NOTE": "a # b", "EMPTY": ""},
		Steps:     []Command{{Name: "apt", Run: "apt-get install -y jq"}, {Name: "go-mod-core", Dir: "core", Run: "go mod download"}},
		Checks:    []Command{{Name: "apt", Run: "jq --version"}},
	}
}

func TestValidateAcceptsAPlainDefinition(t *testing.T) {
	if err := valid().Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestValidateRefusesASecretAndNeverPrintsIt(t *testing.T) {
	const hidden = "hunter2hunter2"
	for name, value := range map[string]string{
		"PASSWORD":     hidden,
		"DB_PASSWORD":  hidden,
		"ACME_API_KEY": hidden,
		"api_token":    hidden,
		"CI_HEADER":    "Bearer " + hidden,
		"PLAIN":        "ghp_" + strings.Repeat(hidden, 2),
		"DATABASE_URL": "postgres://app:" + hidden + "@db/app",
	} {
		d := valid()
		d.Variables[name] = value
		err := d.Validate()
		if err == nil || !strings.Contains(err.Error(), name) || !strings.Contains(err.Error(), "secret") {
			t.Errorf("%s: err = %v, want a refusal that names it", name, err)
		}
		if err != nil && strings.Contains(err.Error(), hidden) {
			t.Errorf("%s: the message holds the value: %v", name, err)
		}
	}
	d := valid()
	d.Steps[0].Run = "curl -H 'Authorization: " + hidden + "' https://x"
	if err := d.Validate(); err == nil || !strings.Contains(err.Error(), `step "apt"`) || strings.Contains(err.Error(), hidden) {
		t.Errorf("step: err = %v, want a refusal that names the step only", err)
	}
}

func TestValidateAcceptsNamesThatOnlyMentionASecret(t *testing.T) {
	d := valid()
	d.Variables = map[string]string{"MAX_TOKENS": "5", "KEYBOARD": "us", "BASIC_AUTH_MODE": "disabled-for-tests", "BASH_MAX_TIMEOUT_MS": "1800000"}
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestValidateNamesEachProblem(t *testing.T) {
	for want, breakIt := range map[string]func(*Definition){
		"name":                                 func(d *Definition) { d.Name = "a\nb" },
		`network "open"`:                       func(d *Definition) { d.Network = "open" },
		`host "https://x"`:                     func(d *Definition) { d.Hosts = []string{"https://x"} },
		`variable "A-B"`:                       func(d *Definition) { d.Variables["A-B"] = "1" },
		"variable TWO":                         func(d *Definition) { d.Variables["TWO"] = "a\nb" },
		"variable QUOTES":                      func(d *Definition) { d.Variables["QUOTES"] = `'"` },
		`step "../x"`:                          func(d *Definition) { d.Steps[0].Name = "../x" },
		`two steps named "go-mod-core"`:        func(d *Definition) { d.Steps[0].Name = "go-mod-core" },
		`step "apt" has no command`:            func(d *Definition) { d.Steps[0].Run = " " },
		`step "go-mod-core": folder "../core"`: func(d *Definition) { d.Steps[1].Dir = "../core" },
		`check "apt" has no command`:           func(d *Definition) { d.Checks[0].Run = "" },
	} {
		d := valid()
		breakIt(&d)
		if err := d.Validate(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want it to contain %s", err, want)
		}
	}
}

func TestMarshalAndParseKeepTheFile(t *testing.T) {
	want := File{Definition: valid(), Generated: valid()}
	want.Variables["TIMEOUT"] = "600000"
	data, err := want.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	got, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v\nfrom:\n%s", got, want, data)
	}
	if !strings.HasPrefix(string(data), "# ") {
		t.Errorf("the file does not say what it is:\n%s", data)
	}
}

func TestParseReadsPlainNumbersAndRefusesUnknownFields(t *testing.T) {
	f, err := Parse([]byte("name: a\nnetwork: limited\nvariables:\n  N: 600000\n  B: true\n"))
	if err != nil || f.Variables["N"] != "600000" || f.Variables["B"] != "true" {
		t.Errorf("variables = %v, err = %v", f.Variables, err)
	}
	if _, err := Parse([]byte("varables: {}\n")); err == nil || !strings.Contains(err.Error(), "varables") {
		t.Errorf("err = %v, want the unknown field named", err)
	}
}

func TestParseErrorHoldsNoValue(t *testing.T) {
	_, err := Parse([]byte("name: a\nvariables: hunter2\n"))
	if err == nil || strings.Contains(err.Error(), "hunter2") || !strings.Contains(err.Error(), "line 2") {
		t.Errorf("err = %v, want the line and not the value", err)
	}
}
