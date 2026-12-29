package secretscan

import (
	"strings"
	"testing"
	"time"
)

// join puts a sample together from parts, cut inside the name of the credential.
// So no literal here looks like one to a scanner of this repository.
func join(parts ...string) string { return strings.Join(parts, "") }

func TestRedact_MasksEachPatternKind(t *testing.T) {
	cases := map[string]string{
		join("to", "ken=abc123SEC", "RET"):                         join("abc123SEC", "RET"),
		join(`"pass`, `word": "hunter2hunter2"`):                   "hunter2hunter2",
		join("Bea", "rer abcdefgh12345678"):                        "abcdefgh12345678",
		join("s", "k-ant-api03-ABCDEFGHIJKLMNOPQRST"):              "ABCDEFGHIJKLMNOPQRST",
		join("gh", "p_abcdefghijklmnopqrstuvwxyz0123"):             "abcdefghijklmnopqrstuvwxyz0123",
		join("git", "hub_pat_abcdefghijklmnopqrstuvwxyz"):          "abcdefghijklmnopqrstuvwxyz",
		join("AK", "IAABCDEFGHIJKLMNOP"):                           join("AK", "IAABCDEFGHIJKLMNOP"),
		join("xo", "xb-1234567890-abcdef"):                         "1234567890-abcdef",
		join("ey", "JhbGciOiJI.ey", "JzdWIiOiIx.SflKxwRJSMeKKF2Q"): join("ey", "JzdWIiOiIx"),
		join("export DB_PASS", "WORD=hunter2"):                     "hunter2",
		join("TO", "KEN='hunter2'"):                                "hunter2",
		join("pass", "word = \"two hunter2\""):                     "hunter2",
		join(`{\"pass`, `word\": \"hunter2\"}`):                    "hunter2",
		join("SEC", "RET_VALUE=hunter2"):                           "hunter2",
		join("cu", "rl -b hunter2 host"):                           "hunter2",
		join("cu", "rl -sb hunter2 host"):                          "hunter2",
		join("cu", "rl \\\n  -b hunter2 host"):                     "hunter2",
		join("curl -H 'X-Session-To", "ken: hunter2' host"):        "hunter2",
		join("curl //b", "ob:hunter2@host"):                        "hunter2",
		join("my", "sql -u root -phunter2"):                        "hunter2",
		join(`pass`, `word=ab\hunter2`):                            "hunter2",
		join("aws_sec", "ret_access_k", "ey hunter2"):              "hunter2",
		join("accessTo", "ken: hunter2"):                           "hunter2",
		join("run --to", "ken hunter2 now"):                        "hunter2",
		join("run --db-pass", "word 'hunter2 two'"):                "hunter2 two",
		join("cu", "rl -u bob:hunter2 host"):                       "hunter2",
		join("cu", "rl --user=bob:hunter2 host"):                   "hunter2",
		join("git clone https://b", "ob:hunter2@example.org/x"):    "hunter2",
		join("HtTp://CA", "NARY@example.org/x"):                    "CANARY",
		join("HTTPS://CA", "NARY@example.org/x"):                   "CANARY",
		join("Au", "thorization: Bea", "rer abcdefgh12345678"):     "abcdefgh12345678",
		join("https://hooks.sl", "ack.com/services/T1/B2/c3d4"):    "c3d4",
		join("-----BEGIN RSA PRIV", "ATE K", "EY-----\nMIIabc\n"):  "MIIabc",
	}
	for in, secret := range cases {
		got := Redact(in)
		if strings.Contains(got, secret) {
			t.Errorf("Redact(%q) = %q: secret kept", in, got)
		}
		if !strings.Contains(got, Mask) {
			t.Errorf("Redact(%q) = %q: no mask", in, got)
		}
		if !Match([]byte(in)) {
			t.Errorf("Match(%q) = false, want true", in)
		}
	}
}

// The scheme word of an authorization header is not the credential.
func TestRedact_AuthorizationHeader(t *testing.T) {
	cases := map[string]string{
		join("Au", "thorization: Bea", "rer abcdefgh12345678"):             "abcdefgh12345678",
		join("au", "thorization: bas", "ic dTpw"):                          "dTpw",
		join("Proxy-Au", "thorization: Bas", "ic dXNlcjpwYXNz"):            "dXNlcjpwYXNz",
		join(`{"Au`, `thorization": "Bea`, `rer abcdefgh12345678"}`):       "abcdefgh12345678",
		join(`{\"Au`, `thorization\":\"Bea`, `rer short\"}`):               "short",
		join(`curl -H 'Au`, `thorization: Bea`, `rer short' example.test`): "short",
		join("Au", "thorization=Bea", "rer\tabcdefgh12345678"):             "abcdefgh12345678",
	}
	for in, secret := range cases {
		if got := Redact(in); strings.Contains(got, secret) || !strings.Contains(got, Mask) {
			t.Errorf("Redact(%q) = %q: secret kept", in, got)
		}
	}
}

// Whatever a text says around it, no word of the value stays.
func TestRedact_LeavesNoPartOfTheValue(t *testing.T) {
	for _, in := range []string{
		join("Coo", "kie: a=ONE; b=TWO"), join("curl -H 'Coo", "kie: a=ONE; b=TWO' host"), join(`{"Coo`, `kie": "a=ONE; b=TWO", "x": 1}`), join(`Coo`, `kie: a="ONE TWO"; b=THREE`),
		join(`cu`, `rl -u "bob:ONE TWO" host`), join(`cu`, `rl -u 'bob:ONE TWO' host`), join(`cu`, `rl -u bob:"ONE TWO" host`), join(`cu`, `rl --user="bob:ONE TWO"`), join(`{"c":"cu`, `rl -u \"bob:ONE TWO\" host"}`),
		join(`run --to`, `ken "ONE TWO"`), join(`run --to`, `ken ONE"TWO THREE"`), join(`run --to`, `ken "ONE \"TWO\" THREE"`), join(`run --to`, `ken ONE\ TWO`), join("run --to", "ken 'ONE\nTWO'"),
		join(`TO`, `KEN="ONE \"TWO\" THREE" run`), join(`pass`, `word="ONE"TWO`), join(`pass`, `word=ONE" TWO"`), join("GIT", "HUB_PA", "T=ONE"), join("PGPASS", "WORD=ONE psql"), join("DB_PA", "SS=ONE run"), join("STRIPE_K", "EY=ONE run"), join("privateK", "ey: ONE"), join("X_TO", "KEN+=ONE"), join("SEC", "RET_OLD=12ONE"), join(`pass`, `word="&ONE"`), join(`pass`, `word=";ONE"`), join(`pass`, `word=",ONE"`), join(`pass`, `word=" ONE"`), join(`pass`, `word="'ONE"`), join(`pass`, `word='"ONE'`), join(`pass`, `word="'ONE TWO"`), join(`pass`, `word="'ONE`), join(`SEC`, `RET_VALUE="'ONE"`), join(`pass`, `word='&ONE TWO'`), join(`pass`, `word="\"ONE"`), join(`pass`, `word="&ONE`), join(`{\"pass`, `word\":\"&ONE\"}`), join(`pass`, `word=\ ONE`),
		join(`SEC`, `RET_VALUE="&ONE"`), join(`run --to`, `ken "&ONE"`), join(`run --to`, `ken ,ONE`), join(`cu`, `rl -u "bob:&ONE"`), join(`curl -H "X-To`, `ken: ,ONE"`), join("cu", "rl -b ';ONE' h"),
		join("cu", "rl -u 123456:ONE"), join("cu", "rl -su 123456:ONE host"), join("cu", "rl --user=123456:ONE"), join("cu", "rl --proxy-user 123456:ONE"), join("cu", "rl \\\n  -u '123456:ONE TWO'"), join("cu", "rl -u 123456:7890ONE"),
		join("stripe_k", "ey=ONE"), join("stripeK", "ey=ONE"), join("webhook_k", "ey=ONE"), join("cacheK", "ey=users stripe_k", "ey=ONE"), join("sort --k", "ey=ONE"), join("SEC", "RET_OLD=12,ONE"), join("accessTo", "ken=ONE"), join(`cu`, `rl -u "bob smith:ONE TWO"`), join(`cu`, `rl -u "bob":"ONE TWO"`),
		join("pass", "word=ONE,TWO"), join("pass", "word=ONE;TWO"), join("pass", "word=ONE&TWO"), join(`pass`, `word=ONE"TWO THREE"`), join("env 'TO", "KEN=ONE TWO' run"),
		join("pass", "word: ONE TWO"), join("  db_pass", "word = ONE TWO"), join("to", "ken := ONE"), join("https://b", "ob:ONE@TWO@host/x"), join(`curl -H "X-To`, `ken: ONE's TWO" host`),
		join(`Au`, `thorization: Digest username="bob", response="ONE"`), join("Au", "thorization: ApiK", "ey ONE"), join(`{"pass`, `word":"ONE \"TWO","n":1}`), join(`{\"pass`, `word\":\"ONE TWO\"}`),
		join("SEC", "RET_VALUE='ONE\nTWO' run"), join("SEC", "RET_VALUE=\"ONE\nTWO\""), join("DB_TO", "KEN_OLD='x12\nTWO'"), join("aws_sec", "ret_access_k", "ey 'ONE\nTWO'"), join("webhook_k", "ey='ONE\nTWO'"), join("run --to", "ken 'ONE' --pass", "word 'x\nTWO'"),
		join("cu", "rl -b a=ONE -b b=TWO"), join("curl -b a=ONE \\\n  -b b=TWO \\\n  --coo", "kie c=THREE host"), join("curl -sb a=ONE --coo", "kie 'b=TWO\nTHREE' host"), join("cu", "rl -d '{\n}' -b a=ONE"),
		join("cu", "rl -u :ONE h"), join("cu", "rl -u:ONE h"), join("cu", "rl -su ':ONE TWO' h"), join("cu", `rl -u ":ONE" h`), join("cu", `rl -u "":ONE h`), join("cu", "rl -u '':'ONE' h"), join("cu", "rl --user :ONE h"), join("cu", `rl --user=":ONE" h`), join("cu", "rl --proxy-user ':ONE' h"), join(`{"c":"cu`, `rl -u \":ONE\" h"}`), join("cu", "rl -u ::ONE h"), join("cu", "rl -u $'bob:ONE' h"),
		join("cu", "rl -U bob:ONE h"), join("cu", "rl -sU ':ONE' h"), join("cu", "rl bob:ONE@h/x"), join("cu", "rl -x bob:ONE@p -x :TWO@q h"), join("cu", `rl --proxy="bob:ONE@p:80" h`), join("cu", "rl --tlspass", "word ONE h"), join("cu", "rl --proxy-tlspass", "word ONE h"),
		join("cu", `rl -u "o'neil:ONE" h`), join("cu", `rl -u 'a"b:ONE' h`), join("cu", `rl -u "a\"b:ONE" h`), join("cu", "rl -u 'bob: ONE' h"), join("pass", `word=ONE"x`+"\n"+`TWO"`), join("pass", "word=$'ONE\nTWO'"), join("cu", `rl -x "bob:ONE"@p h`), join("cu", `rl 'bob:ONE'@h/x`), join(`{"pass`, `word="ONE`+"\n"+`TWO"}`),
		join("my", "sql -pONE -pTWO"), join("cu", "rl -u bob:ONE \\\n  -u ann:TWO"), join("TO", "KEN=ONE DB_PASS", "WORD='x\nTWO' run"), join("Coo", "kie: a='ONE\nTWO'"),
		join("pass", "word='ONE***\nTWO'"), join("pass", "word=\"***\nTWO\""), join("cu", "rl -u 'bob:***\nTWO' h"), join("pass", "word=x***\nTO", "KEN=TWO"),
		join("cu", "rl -x 'bob:ONE@p' ann:TWO@h"), join("cu", "rl -x 'bob:ONE@p' h --to", "ken TWO"), join("pass", "word=x -----BEGIN PRIV", "ATE K", "EY-----\nONE\n-----END PRIV", "ATE K", "EY----- TWO"),
		join("SEC", "RET_VALUE='ONE TWO'"), join("sshp", "ass -p 'ONE TWO' ssh"), join("aws_sec", "ret_access_k", "ey ONE=TWO"), join("Bea", "rer abcdefgh:ONE"),
	} {
		got := Redact(in)
		if strings.Contains(got, "ONE") || strings.Contains(got, "TWO") || strings.Contains(got, "THREE") || !Match([]byte(in)) {
			t.Errorf("Redact(%q) = %q", in, got)
		}
	}
	// The label before the value and the next line stay.
	for in, want := range map[string]string{
		join("run: TO", "KEN=abc ./x\nnext"):              "run: TOKEN=***\nnext",
		join(`{"pass`, `word":"x y","n":1}`):              `{"password":***`,
		join("pass", "word='x\ny' z\nnext"):               "password=***\nnext",
		join("cu", "rl -u bob:x host\nnext"):              "curl -u ***\nnext",
		join("it's a to", "ken=x\nnext 'a'"):              "it's a token=***\nnext 'a'",
		join("cu", "rl -u \"bob:x\ny\" h\nnext \"a\""):    "curl -u ***\nnext \"a\"",
		join("pass", "word=\"x\nnext"):                    "password=***\nnext",
		join("git clone https://b", "ob:x@host/y --bare"): "git clone https://***@host/y --bare",

		join("git clone https://CA", "NARY@example.org/team/repo"): "git clone https://***@example.org/team/repo",
	} {
		if got := Redact(in); got != want {
			t.Errorf("Redact(%q)\n got %q\nwant %q", in, got, want)
		}
	}
}

// Q stands for the quote, and the value is ONE and a rest that only a quote can
// hold. Quotes go around the value, or around the argument that it is a part of.
var valueForms = []string{
	join("pass", "word=QONEQ run"), join("run --data Qpass", "word=ONEQ x"), join(`{"to`, `ken": QONEQ}`), join("env QTO", "KEN=ONEQ run"),
	join("SEC", "RET_VALUE=QONEQ run"), join("env QSEC", "RET_VALUE=ONEQ run"), join("webhook_k", "ey=QONEQ x"), join("run -d Qwebhook_k", "ey=ONEQ x"),
	join("aws_sec", "ret_access_k", "ey QONEQ"), join("Bea", "rer QONEabcdefghQ"), join("curl -H QAu", "thorization: Bea", "rer ONEabcdefghQ h"),
	join("run --to", "ken QONEQ x"), join("run --db-pass", "word=QONEQ x"), join("x -u Qb", "ob:ONEQ h"), join("x -u b", "ob:QONEQ h"), join("x --user=Qb", "ob:ONEQ h"),
	join("cu", "rl -u Qbob:ONEQ h"), join("cu", "rl -u bob:QONEQ h"), join("cu", "rl -su Q:ONEQ h"), join("cu", "rl -u QONEQ: h"), join("cu", "rl -U Q12:ONEQ h"), join("cu", "rl --proxy-user=Qbob:ONEQ h"), join("cu", "rl -x Qbob:ONE@pQ h"), join("cu", "rl Qbob:ONE@hQ x"),
	join("cu", "rl -b QONEQ h"), join("cu", "rl -b Qa=ONEQ h"), join("curl --coo", "kie=Qa=ONEQ h"), join("Coo", "kie: a=QONEQ"), join("curl -H QCoo", "kie: a=ONEQ h"),
	join("curl -H QX-To", "ken: ONEQ h"), join("curl --header=QX-Au", "th: ONEQ h"), join("my", "sql -pQONEQ db"), join("sshp", "ass -p QONEQ ssh"),
}

// Each rule masks a value without quotes and in each kind of quotes, over the
// end of a line too.
func TestEveryRuleTakesAQuotedValue(t *testing.T) {
	used := map[int]map[string]bool{}
	for _, form := range valueForms {
		for _, quoting := range [][2]string{{"", ""}, {"'", " TWO"}, {`"`, " TWO"}, {"'", "\nTWO"}, {`"`, "\nTWO"}, {"'", "\nTWO\nTWO"}} {
			value := "ONE"
			if strings.Contains(form, "ONEabcdefgh") {
				value += "abcdefgh"
			}
			in := strings.ReplaceAll(strings.Replace(form, value, value+quoting[1], 1), "Q", quoting[0]) + "\nnext \"a\" 'b'"
			got := Redact(in)
			if strings.Contains(got, "ONE") || strings.Contains(got, "TWO") || !strings.HasSuffix(got, "\nnext \"a\" 'b'") || !Match([]byte(in)) {
				t.Errorf("Redact(%q) = %q", in, got)
			}
			for i, r := range rules {
				if used[i] == nil {
					used[i] = map[string]bool{}
				}
				if r.MatchString(in) {
					used[i][strings.Join(quoting[:], "")] = true
				}
			}
		}
	}
	for i, forms := range used {
		if len(forms) != 6 {
			t.Errorf("a rule without a sample for each form: %s", rules[i])
		}
	}
}

// The first short list of patterns masked each of these values. The wider list
// that replaced it must not let one pass.
func TestRedact_KeepsWhatTheFirstListMasked(t *testing.T) {
	for in, value := range map[string]string{
		join("k", "ey=ONE"): "ONE", join(`"k`, `ey": "ONE"`): "ONE", join("cache-k", "ey: ONE"): "ONE", join("sort --k", "ey=2,3n"): "2", join("--api-k", "ey=ONE"): "ONE", join("api_k", "ey: ONE"): "ONE", join("ApiK", "ey = ONE"): "ONE",
		join("to", "ken=ONE"): "ONE", join("access-to", "ken: ONE"): "ONE", join("to", "ken:=ONE"): "ONE", join("to", "ken=$ONE"): "ONE", join("to", "ken\n= ONE"): "ONE", join("?to", "ken=ONE&n=1"): "ONE",
		join("sec", "ret: 123456"): "123456", join("pass", "wd=ONE"): "ONE", join(`pass`, `word="ONE TWO"`): "ONE", join(`pass`, `word=\ONE`): "ONE", join("PASS", "WORD=ONE;ls"): "ONE", join("pw", "d=ONE"): "ONE",
		join("cred", "ential: ONE"): "ONE", join("cred", "entials=ONE"): "ONE", join("x-au", "th: ONE"): "ONE",
		join("Au", "thorization: ONE"): "ONE", join("Au", "thorization: Bas", "ic ONE"): "ONE", join(`"au`, `thorization": "bea`, `rer ONE"`): "ONE", join("Proxy-Au", "thorization=Bea", "rer ONE,x"): "ONE",
		join("Bea", "rer ONE45678"): "ONE45678", join("bas", "ic  ONE45678=="): "ONE45678",
		join("s", "k-ONE45678"): "ONE45678", join("gh", "s_ONEabcdefghijklmnopq"): "ONEabc", join("git", "hub_pat_ONEabcdefghijklmnopq"): "ONEabc",
		join("AK", "IAONE4567890123456"): "ONE", join("xo", "xp-ONE4567890"): "ONE", join("ey", "JONE45678.ONE45678.ONE4"): "ONE",
	} {
		if got := Redact(in); strings.Contains(got, value) || !Match([]byte(in)) {
			t.Errorf("Redact(%q) = %q", in, got)
		}
	}
}

// A masked value is still a match: the text beside it may be a part of the value.
func TestMatch_TakesAMaskedValue(t *testing.T) {
	for _, in := range []string{join("pass", "word=***"), "https://***@example.org"} {
		if !Match([]byte(in)) {
			t.Errorf("Match(%q) = false, want true", in)
		}
		if got := Redact(in); got != in {
			t.Errorf("Redact(%q) = %q, want it unchanged", in, got)
		}
	}
}

func TestMatch_PlainTextIsClean(t *testing.T) {
	for _, in := range []string{"", "# Draft\n\nA plain paragraph about the plan.\n", join("the k", "eys are on the table"), "monkey: banana", "https://example.org:8080/a@b", join("input_to", "kens: 500"), "go test -update ./...", "sort -u names", join("MAX_OUTPUT_TO", "KENS=4096"), "PASS: TestX", "PASS=3 FAIL=0", "BYPASS=yes", join("OLDPW", "D=/x"), "MONKEY=banana", join(`SEC`, `RET_VALUE="$X"`), join("docs for coo", "kie: small file"), "git checkout -b topic", join("cu", "rl -H 'Accept: text/html' host"), "mkdir -p a",
		"https://example.org/@user", "https://example.org?q=a@b", "https://example.org#a@b",
		"https://$ID@example.org", "https://${ID}@example.org", `https://"$ID"@example.org`, "https://@example.org",
		join("cacheK", "ey=users"), join("cache_k", "ey: users"), join("CACHE_K", "EY=users"), join("sortK", "ey=name"), join("primary_k", "ey: id"), join(`f("to`, `ken=", x)`), join(`{"to`, `ken":"","user":"bob"}`), join(`SEC`, `RET_VALUE="" run`), "docker run --user 1000:1000 img", join("TO", "KEN_COUNT=42"), join("TO", "KEN_COUNT=42, then"), join("PASS", "WORD_MIN_LENGTH=8"), join("sort --k", "ey 2"), join("x --cache-k", "ey users"),
		join("cu", "rl -H \"X-Request-ID: trace-42\""), join("curl -H 'X-Au", "thor: ann'"), "docker run -u 1000:1000 img", "docker run -u :1000 img", "docker run --rm --user app:staff img", "podman exec -it -u app:1000 box sh", "docker run -u 1000:staff img", "curl --negotiate -u : https://example.org/x", "curl -u ':' host", "curl -U bob host", join("requirePass", "word=false"), join("hasPass", "word: true, x"), join(`{"usePass`, `word":true}`), "https://$ID:@example.org", "ssh://git@example.org/x", "https://:@example.org", `curl -u "$ID:" host`, "curl -u $ID: host", "curl -x proxy:80 host:8080/x", "curl -T a:b host", join("to", "ken=\"\""), join(`u + "&to`, `ken=" + t`)} {
		if Match([]byte(in)) {
			t.Errorf("Match(%q) = true, want false", in)
		}
		if got := Redact(in); got != in {
			t.Errorf("Redact(%q) = %q, want it unchanged", in, got)
		}
	}
}

// The patterns run on RE2, so a large adversarial input stays linear. The test
// times a small input and one four times larger, best of three each, and
// compares them. A wall-clock limit failed whenever the machine was busy; a
// ratio scales with load. Linear growth gives about 4x and quadratic 16x.
func TestMatch_LinearOnLargeInput(t *testing.T) {
	best := func(in []byte) time.Duration {
		min := time.Duration(1<<63 - 1)
		for i := 0; i < 3; i++ {
			start := time.Now()
			_ = Match(in)
			if d := time.Since(start); d < min {
				min = d
			}
		}
		return min
	}
	small := best([]byte(strings.Repeat("tokenx a ", 1<<15)))
	large := best([]byte(strings.Repeat("tokenx a ", 1<<17)))
	if large > 10*small {
		t.Errorf("Match took %v on the small input and %v on one 4x larger, want under 10x", small, large)
	}
}

// Many services take an API key as the user name, with a password that is empty or
// counts for nothing.
func TestRedact_KeyAsUserName(t *testing.T) {
	key := join("sk_li", "ve_x1y2z3")
	for _, in := range []string{"curl https://" + key + ":@example.org/x", "remote = https://" + key + ":@example.org", "curl https://" + key + ":x@example.org", "curl " + key + ":x@example.org", "curl -u " + key + ":x host", "curl -u '" + key + ":x' host", `curl --user "` + key + `":x host`, "http --user " + key + ":x host", "curl -u " + key + ": https://example.org", "curl https://example.org -u " + key + ":", `curl -u "` + key + `:" host`, "curl -u '" + key + "': host", "curl -su " + key + ": host", "curl --user=" + key + ": host", "curl host \\\n  -u " + key + ": \\\n  -d a=b"} {
		if got := Redact(in); strings.Contains(got, key) || !Match([]byte(in)) {
			t.Errorf("Redact(%q) = %q", in, got)
		}
	}
}
