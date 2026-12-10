package cli_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/djeusette/cadre_cli/internal/cli"
	"github.com/djeusette/cadre_cli/internal/config"
)

// visit is one request a fakeCadre got.
type visit struct{ host, path, auth string }

// fakeCadre answers every organization's address on one server, telling them apart by the Host header, and records
// each request.
type fakeCadre struct {
	srv    *httptest.Server
	mu     sync.Mutex
	visits []visit
}

func newFakeCadre(t *testing.T, answer func(w http.ResponseWriter, r *http.Request)) *fakeCadre {
	t.Helper()
	f := &fakeCadre{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.visits = append(f.visits, visit{r.Host, r.URL.Path, r.Header.Get("Authorization")})
		f.mu.Unlock()
		answer(w, r)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

// to lists the requests to host.
func (f *fakeCadre) to(host string) []visit {
	f.mu.Lock()
	defer f.mu.Unlock()
	var got []visit
	for _, v := range f.visits {
		if v.host == host {
			got = append(got, v)
		}
	}
	return got
}

func (f *fakeCadre) all() []visit {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.visits)
}

// answerMe answers GET /api/me on every address with the email ada@<host>.
func answerMe(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/me" {
		writeJSON(w, 404, `{"error":"not_found"}`)
		return
	}
	writeJSON(w, 200, `{"email":"ada@`+r.Host+`"}`)
}

// pickHarness is a harness whose requests, to any address, reach f.
func pickHarness(t *testing.T, f *fakeCadre, cfg *config.Config, env map[string]string) *harness {
	t.Helper()
	h := newHarness(t, f.srv, cfg, env)
	h.deps.HTTP = hostClient(f.srv)
	return h
}

func orgLogin(slug string) config.Login {
	return config.Login{Organization: slug, URL: "http://" + slug + ".cadre.test", APIKey: "cadre_" + slug, Email: "ada@" + slug + ".test"}
}

func withLogins(slugs ...string) *config.Config {
	cfg := &config.Config{Server: "http://www.cadre.test"}
	for _, slug := range slugs {
		cfg.Logins = append(cfg.Logins, orgLogin(slug))
	}
	return cfg
}

func TestOneLoginIsUsedWithNoRequest(t *testing.T) {
	f := newFakeCadre(t, answerMe)
	h := pickHarness(t, f, withLogins("colette"), nil)

	if code := cli.Run([]string{"whoami"}, h.deps); code != 0 {
		t.Fatalf("code = %d, stderr %q", code, h.errb)
	}
	if want := "Signed in to colette (colette.cadre.test) as ada@colette.cadre.test.\n"; h.out.String() != want || h.errb.Len() != 0 {
		t.Errorf("stdout = %q, stderr = %q", h.out, h.errb)
	}
	if got := requested(h.deps.HTTP); !slices.Equal(got, []string{"http://colette.cadre.test/api/me"}) {
		t.Errorf("requests = %v, want only colette's /api/me", got)
	}
	for _, v := range f.all() {
		if v.path == "/api/repositories" {
			t.Errorf("asked %s which organization follows the repo", v.host)
		}
	}
}

func TestOrgFlagPicksThatLogin(t *testing.T) {
	for _, args := range [][]string{{"whoami", "--org", "northwind"}, {"--org=northwind", "whoami"}} {
		f := newFakeCadre(t, answerMe)
		h := pickHarness(t, f, withLogins("colette", "northwind"), map[string]string{"CADRE_ORG": "colette"})

		if code := cli.Run(args, h.deps); code != 0 {
			t.Fatalf("%q: code = %d, stderr %q", args, code, h.errb)
		}
		if want := "Signed in to northwind (northwind.cadre.test) as ada@northwind.cadre.test.\n"; h.out.String() != want {
			t.Errorf("%q: stdout = %q, want %q", args, h.out, want)
		}
		if h.errb.Len() != 0 {
			t.Errorf("%q: stderr = %q, want nothing: --org was given", args, h.errb)
		}
		if got := f.to("northwind.cadre.test"); len(got) != 1 || got[0].auth != "Bearer cadre_northwind" {
			t.Errorf("%q: northwind got %v", args, got)
		}
	}
}

func TestOrgFlagWithNoLoginNeverFallsBack(t *testing.T) {
	for name, env := range map[string]map[string]string{"--org": nil, "CADRE_ORG": {"CADRE_ORG": "northwind"}} {
		f := newFakeCadre(t, answerMe)
		h := pickHarness(t, f, withLogins("colette"), env)
		args := []string{"whoami"}
		if env == nil {
			args = append(args, "--org", "northwind")
		}

		if code := cli.Run(args, h.deps); code != 1 {
			t.Errorf("%s: code = %d, want 1", name, code)
		}
		if want := "No login for northwind on this computer. Run cadre login --org northwind.\n"; h.errb.String() != want || h.out.Len() != 0 {
			t.Errorf("%s: stderr = %q, stdout = %q", name, h.errb, h.out)
		}
		if got := f.all(); len(got) != 0 {
			t.Errorf("%s: requests = %v, want none", name, got)
		}
	}
}

func TestCadreOrgPicksThatLoginAndSaysSo(t *testing.T) {
	f := newFakeCadre(t, answerMe)
	h := pickHarness(t, f, withLogins("colette", "northwind"), map[string]string{"CADRE_ORG": "colette"})

	if code := cli.Run([]string{"whoami"}, h.deps); code != 0 {
		t.Fatalf("code = %d, stderr %q", code, h.errb)
	}
	if want := "Using colette (CADRE_ORG).\n"; h.errb.String() != want {
		t.Errorf("stderr = %q, want %q", h.errb, want)
	}
	if want := "Signed in to colette (colette.cadre.test) as ada@colette.cadre.test.\n"; h.out.String() != want {
		t.Errorf("stdout = %q, want %q", h.out, want)
	}

	f = newFakeCadre(t, answerMe)
	h = pickHarness(t, f, withLogins("colette"), map[string]string{"CADRE_ORG": "colette"})
	if code := cli.Run([]string{"whoami"}, h.deps); code != 0 || h.errb.Len() != 0 {
		t.Errorf("one login: code = %d, stderr = %q, want no line", code, h.errb)
	}
}

func TestBadOrgIsAUsageError(t *testing.T) {
	const orgLine = "--org must be an organization's address name, such as colette.\n"
	tests := []struct {
		name string
		args []string
		env  map[string]string
		want string
	}{
		{"no value", []string{"whoami", "--org"}, nil, orgLine},
		{"empty value", []string{"whoami", "--org="}, nil, orgLine},
		{"a flag for a value", []string{"whoami", "--org", "--json"}, nil, orgLine},
		{"twice", []string{"whoami", "--org", "colette", "--org", "northwind"}, nil, orgLine},
		{"capitals", []string{"whoami", "--org", "Colette"}, nil, orgLine},
		{"two dashes in a row", []string{"whoami", "--org", "co--lette"}, nil, orgLine},
		{"a dash at the end", []string{"whoami", "--org", "colette-"}, nil, orgLine},
		{"one character", []string{"whoami", "--org", "c"}, nil, orgLine},
		{"a dash at the start", []string{"whoami", "--org=-colette"}, nil, orgLine},
		{"forty-one characters", []string{"whoami", "--org", strings.Repeat("a", 41)}, nil, orgLine},
		{"an address", []string{"whoami", "--org", "colette.usecadre.app"}, nil, orgLine},
		{"CADRE_ORG", []string{"whoami"}, map[string]string{"CADRE_ORG": "co--lette"},
			"CADRE_ORG must be an organization's address name, such as colette.\n"},
		{"CADRE_ORG with a dash at the start", []string{"whoami"}, map[string]string{"CADRE_ORG": "-colette"},
			"CADRE_ORG must be an organization's address name, such as colette.\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFakeCadre(t, answerMe)
			h := pickHarness(t, f, withLogins("colette"), tt.env)

			if code := cli.Run(tt.args, h.deps); code != 2 {
				t.Errorf("code = %d, want 2", code)
			}
			if h.errb.String() != tt.want || h.out.Len() != 0 {
				t.Errorf("stderr = %q, stdout = %q, want %q", h.errb, h.out, tt.want)
			}
			if got := f.all(); len(got) != 0 {
				t.Errorf("requests = %v, want none", got)
			}
		})
	}
}

func TestVersionUpgradeAndHelpIgnoreOrg(t *testing.T) {
	f := newFakeCadre(t, answerMe)
	for _, args := range [][]string{
		{"version", "--org"},
		{"version", "--org", "colette"},
		{"help", "--org", "a", "--org", "b", "whoami"},
		{"help", "--org=", "whoami"},
		{"whoami", "--help", "--org"},
	} {
		h := pickHarness(t, f, nil, nil)
		if code := cli.Run(args, h.deps); code != 0 || h.errb.Len() != 0 || h.out.Len() == 0 {
			t.Errorf("%q: code = %d, stdout = %q, stderr = %q", args, code, h.out, h.errb)
		}
	}

	h := pickHarness(t, f, nil, nil)
	h.deps.Version = "dev"
	if code := cli.Run([]string{"upgrade", "--org"}, h.deps); code != 1 || !strings.HasPrefix(h.errb.String(), "This cadre is a development build") {
		t.Errorf("upgrade: code = %d, stderr = %q", code, h.errb)
	}
	if got := f.all(); len(got) != 0 {
		t.Errorf("requests = %v, want none", got)
	}
}

func TestNoLoginSaysRunCadreLogin(t *testing.T) {
	for name, cfg := range map[string]*config.Config{"no file": nil, "no login": {Server: "http://www.cadre.test"}} {
		f := newFakeCadre(t, answerMe)
		h := pickHarness(t, f, cfg, nil)

		if code := cli.Run([]string{"whoami"}, h.deps); code != 1 {
			t.Errorf("%s: code = %d, want 1", name, code)
		}
		if want := "Not signed in. Run cadre login.\n"; h.errb.String() != want || h.out.Len() != 0 {
			t.Errorf("%s: stderr = %q, stdout = %q", name, h.errb, h.out)
		}
		if got := f.all(); len(got) != 0 {
			t.Errorf("%s: requests = %v, want none", name, got)
		}
	}
}

func TestSeveralLoginsAndNothingToPickAskForOrg(t *testing.T) {
	t.Chdir(t.TempDir())
	f := newFakeCadre(t, answerMe)
	h := pickHarness(t, f, withLogins("northwind", "colette", "mosh"), nil)

	if code := cli.Run([]string{"whoami"}, h.deps); code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	if want := "You have logins for colette, mosh, northwind. Add --org <slug> to say which organization.\n"; h.errb.String() != want {
		t.Errorf("stderr = %q, want %q", h.errb, want)
	}
	if got := f.all(); len(got) != 0 {
		t.Errorf("requests = %v, want none", got)
	}
}

// writeConfig writes body as the config file, as an older CLI or a person would have.
func writeConfig(t *testing.T, h *harness, body string) []byte {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(h.cfgPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(h.cfgPath, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return []byte(body)
}

func readConfig(t *testing.T, h *harness) []byte {
	t.Helper()
	data, err := os.ReadFile(h.cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

const legacyColette = `{"url":"http://colette.cadre.test","api_key":"cadre_old","email":"ada@colette.club"}`

// msgRemoveLegacy is the line after each refusal that keeps a stored single login.
const msgRemoveLegacy = "Run cadre logout to remove it.\n"

// meWithOrganization answers GET /api/me with the organization slug at address.
func meWithOrganization(slug, address string) func(w http.ResponseWriter, r *http.Request) {
	return func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, 200, `{"email":"ada@colette.club","organization":{"slug":"`+slug+`","name":"Colette","url":"`+address+`"}}`)
	}
}

func TestLegacyLoginBecomesTheFirstLogin(t *testing.T) {
	f := newFakeCadre(t, meWithOrganization("colette", "http://colette.cadre.test"))
	h := pickHarness(t, f, nil, nil)
	writeConfig(t, h, legacyColette)

	if code := cli.Run([]string{"whoami"}, h.deps); code != 0 {
		t.Fatalf("code = %d, stderr %q", code, h.errb)
	}
	if want := "Signed in to Colette (colette.cadre.test) as ada@colette.club.\n"; h.out.String() != want {
		t.Errorf("stdout = %q, want %q", h.out, want)
	}

	var file map[string]json.RawMessage
	if err := json.Unmarshal(readConfig(t, h), &file); err != nil {
		t.Fatal(err)
	}
	if _, ok := file["url"]; ok || len(file) != 2 {
		t.Errorf("file = %s, want only server and logins", readConfig(t, h))
	}
	want := []config.Login{{Organization: "colette", URL: "http://colette.cadre.test", APIKey: "cadre_old", Email: "ada@colette.club"}}
	if got := h.load(t); got.Server != "http://www.cadre.test" || !slices.Equal(got.Logins, want) || got.Legacy != nil {
		t.Errorf("config = %+v", got)
	}
	for _, v := range f.all() {
		if v.host != "colette.cadre.test" || v.auth != "Bearer cadre_old" {
			t.Errorf("request %+v, want colette's with the stored key", v)
		}
	}
}

func TestLegacyLogin401And404AreDropped(t *testing.T) {
	tests := []struct {
		name, url string
		status    int
	}{
		{"revoked key", "http://colette.cadre.test", 401},
		{"no organization at the address", "https://colette-cadre.fly.dev", 404},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFakeCadre(t, func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, tt.status, `{"error":"x"}`) })
			h := pickHarness(t, f, nil, nil)
			writeConfig(t, h, `{"url":"`+tt.url+`","api_key":"cadre_old","email":"ada@colette.club"}`)

			if code := cli.Run([]string{"whoami"}, h.deps); code != 1 {
				t.Errorf("code = %d, want 1", code)
			}
			if want := "Your login to " + tt.url + " no longer works. Run cadre login.\n"; h.errb.String() != want {
				t.Errorf("stderr = %q, want %q", h.errb, want)
			}
			if got := h.load(t); got.Legacy != nil || len(got.Logins) != 0 {
				t.Errorf("config = %+v, want the login dropped", got)
			}
			if strings.Contains(string(readConfig(t, h)), "cadre_old") {
				t.Errorf("file = %s, still holds the key", readConfig(t, h))
			}
		})
	}
}

func TestLegacyLoginUnreachableLeavesTheFileUntouched(t *testing.T) {
	down := newFakeCadre(t, answerMe)
	down.srv.Close()
	tests := []struct {
		name string
		f    *fakeCadre
		want string
	}{
		{"unreachable", down, "Could not reach http://colette.cadre.test to update your login: "},
		{"a server error", newFakeCadre(t, func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 500, `boom`) }),
			"Could not reach http://colette.cadre.test to update your login: the server answered with an unexpected status 500.\n" + msgRemoveLegacy},
		{"rate limited", newFakeCadre(t, func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 429, `{"error":"rate_limited"}`) }),
			"Could not reach http://colette.cadre.test to update your login: too many requests.\n" + msgRemoveLegacy},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := pickHarness(t, tt.f, nil, nil)
			before := writeConfig(t, h, legacyColette)

			if code := cli.Run([]string{"whoami"}, h.deps); code != 1 {
				t.Errorf("code = %d, want 1", code)
			}
			if !strings.HasPrefix(h.errb.String(), tt.want) || !strings.HasSuffix(h.errb.String(), ".\n"+msgRemoveLegacy) {
				t.Errorf("stderr = %q, want %q", h.errb, tt.want)
			}
			if after := readConfig(t, h); string(after) != string(before) {
				t.Errorf("file = %s, want it untouched", after)
			}
		})
	}
}

// failingWith fails every request with err.
type failingWith struct{ err error }

func (f failingWith) RoundTrip(*http.Request) (*http.Response, error) { return nil, f.err }

func TestLegacyLoginLinesPrintNoControlCharacters(t *testing.T) {
	t.Run("an address off the base", func(t *testing.T) {
		f := newFakeCadre(t, meWithOrganization("colette", `http://colette.evil.test/\u001b[2J`))
		h := pickHarness(t, f, nil, nil)
		writeConfig(t, h, legacyColette)

		if code := cli.Run([]string{"whoami"}, h.deps); code != 1 {
			t.Errorf("code = %d, want 1", code)
		}
		if want := "http://colette.cadre.test answered an address outside cadre.test: http://colette.evil.test/[2J. Nothing was saved.\n" + msgRemoveLegacy; h.errb.String() != want {
			t.Errorf("stderr = %q, want %q", h.errb, want)
		}
	})
	t.Run("a failed request", func(t *testing.T) {
		f := newFakeCadre(t, answerMe)
		h := pickHarness(t, f, nil, nil)
		h.deps.HTTP = &http.Client{Transport: failingWith{errors.New("bad \x1b[2Janswer")}}
		writeConfig(t, h, legacyColette)

		if code := cli.Run([]string{"login"}, h.deps); code != 1 {
			t.Errorf("code = %d, want 1", code)
		}
		if strings.ContainsRune(h.errb.String(), '\x1b') || !strings.Contains(h.errb.String(), "bad [2Janswer") {
			t.Errorf("stderr = %q, want the error without its ESC", h.errb)
		}
	})
}

func TestLegacyLoginAnswerOffBaseIsRefused(t *testing.T) {
	outside := func(address string) string {
		return "http://colette.cadre.test answered an address outside cadre.test: " + address + ". Nothing was saved.\n" + msgRemoveLegacy
	}
	tests := []struct {
		name   string
		answer func(w http.ResponseWriter, r *http.Request)
		want   string
	}{
		{"another domain", meWithOrganization("colette", "http://colette.evil.test"), outside("http://colette.evil.test")},
		{"a deeper host", meWithOrganization("colette", "http://colette.evil.cadre.test"), outside("http://colette.evil.cadre.test")},
		{"another organization's host", meWithOrganization("colette", "http://northwind.cadre.test"), outside("http://northwind.cadre.test")},
		{"another scheme", meWithOrganization("colette", "https://colette.cadre.test"), outside("https://colette.cadre.test")},
		{"another port", meWithOrganization("colette", "http://colette.cadre.test:4000"), outside("http://colette.cadre.test:4000")},
		{"a path", meWithOrganization("colette", "http://colette.cadre.test/keys"), outside("http://colette.cadre.test/keys")},
		{"a query", meWithOrganization("colette", "http://colette.cadre.test?x=1"), outside("http://colette.cadre.test?x=1")},
		{"a bare question mark", meWithOrganization("colette", "http://colette.cadre.test?"), outside("http://colette.cadre.test?")},
		{"a fragment", meWithOrganization("colette", "http://colette.cadre.test#x"), outside("http://colette.cadre.test#x")},
		{"userinfo", meWithOrganization("colette", "http://eve@colette.cadre.test"), outside("http://eve@colette.cadre.test")},
		{"a slug out of shape", meWithOrganization("co--lette", "http://co--lette.cadre.test"), outside("http://co--lette.cadre.test")},
		{"no organization", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, `{"email":"ada@colette.club"}`) },
			"http://colette.cadre.test didn't say which organization this key is for. Nothing was saved.\n" + msgRemoveLegacy},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFakeCadre(t, tt.answer)
			h := pickHarness(t, f, nil, nil)
			before := writeConfig(t, h, legacyColette)

			if code := cli.Run([]string{"whoami"}, h.deps); code != 1 {
				t.Errorf("code = %d, want 1", code)
			}
			if h.errb.String() != tt.want {
				t.Errorf("stderr = %q, want %q", h.errb, tt.want)
			}
			if after := readConfig(t, h); string(after) != string(before) {
				t.Errorf("file = %s, want it untouched", after)
			}
			if got := f.all(); len(got) != 1 {
				t.Errorf("requests = %v, want only the one /api/me", got)
			}
		})
	}
}

func TestLegacyLoginStoresTheAddressRebuilt(t *testing.T) {
	tests := []struct {
		name, legacy, answer, server, stored string
	}{
		{"a trailing slash", "http://colette.cadre.test", "http://colette.cadre.test/", "http://www.cadre.test", "http://colette.cadre.test"},
		{"capitals", "http://colette.cadre.test", "http://Colette.Cadre.Test", "http://www.cadre.test", "http://colette.cadre.test"},
		{"a stored address in capitals", "http://Colette.Cadre.Test", "http://colette.cadre.test", "http://www.cadre.test", "http://colette.cadre.test"},
		{"a port", "http://colette.cadre.test:4000/", "http://colette.cadre.test:4000", "http://www.cadre.test:4000", "http://colette.cadre.test:4000"},
		{"stored on www", "https://www.usecadre.app", "https://colette.usecadre.app", "https://www.usecadre.app", "https://colette.usecadre.app"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFakeCadre(t, meWithOrganization("colette", tt.answer))
			h := pickHarness(t, f, nil, nil)
			writeConfig(t, h, `{"url":"`+tt.legacy+`","api_key":"cadre_old","email":"ada@colette.club"}`)

			if code := cli.Run([]string{"whoami"}, h.deps); code != 0 {
				t.Fatalf("code = %d, stderr %q", code, h.errb)
			}
			if got := h.load(t); got.Server != tt.server || len(got.Logins) != 1 || got.Logins[0].URL != tt.stored {
				t.Errorf("config = %+v, want server %s and %s", got, tt.server, tt.stored)
			}
		})
	}
}

func TestLegacyLoginOnASingleLabelHostIsRefused(t *testing.T) {
	f := newFakeCadre(t, meWithOrganization("colette", "http://colette.localhost:4000"))
	h := pickHarness(t, f, nil, nil)
	before := writeConfig(t, h, `{"url":"http://localhost:4000","api_key":"cadre_old","email":"ada@colette.club"}`)

	if code := cli.Run([]string{"whoami"}, h.deps); code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	if want := "http://localhost:4000 answered an address outside localhost: http://colette.localhost:4000. Nothing was saved.\n" + msgRemoveLegacy; h.errb.String() != want {
		t.Errorf("stderr = %q, want %q", h.errb, want)
	}
	if after := readConfig(t, h); string(after) != string(before) {
		t.Errorf("file = %s, want it untouched", after)
	}
}

func TestAKeyIsSentOnlyToItsLoginsURL(t *testing.T) {
	f := newFakeCadre(t, answerMe)
	h := pickHarness(t, f, withLogins("northwind", "colette"), nil)

	if code := cli.Run([]string{"whoami", "--org", "colette"}, h.deps); code != 0 {
		t.Fatalf("code = %d, stderr %q", code, h.errb)
	}
	if got := f.to("northwind.cadre.test"); len(got) != 0 {
		t.Errorf("northwind got %v, want nothing", got)
	}
	for _, v := range f.all() {
		if v.host != "colette.cadre.test" || v.auth != "Bearer cadre_colette" {
			t.Errorf("request %+v, want colette's key at colette's address only", v)
		}
	}
}

func TestARedirectIsNeverFollowed(t *testing.T) {
	f := newFakeCadre(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Host == "colette.cadre.test" {
			http.Redirect(w, r, "http://northwind.cadre.test/api/me", http.StatusFound)
			return
		}
		answerMe(w, r)
	})
	h := pickHarness(t, f, withLogins("colette", "northwind"), nil)

	if code := cli.Run([]string{"whoami", "--org", "colette"}, h.deps); code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	if want := "Could not complete the request to http://colette.cadre.test: the server answered with an unexpected status 302\n"; h.errb.String() != want {
		t.Errorf("stderr = %q, want %q", h.errb, want)
	}
	if got := f.to("northwind.cadre.test"); len(got) != 0 {
		t.Errorf("northwind got %v, want nothing", got)
	}
}

func TestA401NamingAnotherOrganizationChangesNothing(t *testing.T) {
	f := newFakeCadre(t, func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, 401, `{"error":"unauthorized","organization":{"slug":"northwind","name":"Northwind","url":"http://northwind.evil.test"}}`)
	})
	h := pickHarness(t, f, nil, nil)
	if err := config.Save(h.cfgPath, *withLogins("colette", "northwind")); err != nil {
		t.Fatal(err)
	}
	before := readConfig(t, h)

	if code := cli.Run([]string{"whoami", "--org", "colette"}, h.deps); code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	if after := readConfig(t, h); string(after) != string(before) {
		t.Errorf("file = %s, want it untouched", after)
	}
	if got := f.to("northwind.evil.test"); len(got) != 0 {
		t.Errorf("the address in the answer got %v", got)
	}
}

func TestA401NamesTheOrganization(t *testing.T) {
	f := newFakeCadre(t, func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 401, `{"error":"unauthorized"}`) })
	h := pickHarness(t, f, withLogins("colette", "northwind"), nil)

	if code := cli.Run([]string{"whoami", "--org", "northwind"}, h.deps); code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	want := "Your key for northwind is no longer valid. Run cadre login --org northwind, or cadre logout --org northwind to drop it.\n"
	if h.errb.String() != want {
		t.Errorf("stderr = %q, want %q", h.errb, want)
	}
}

// followedBy answers GET /api/repositories?full_name=colette-club/colette-api: the repo for the hosts it names, 401 for
// the hosts in refused, and no repository for any other host. Any other request is a failure.
func followedBy(t *testing.T, following, refused []string) func(w http.ResponseWriter, r *http.Request) {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/repositories" || r.URL.Query().Get("full_name") != "colette-club/colette-api" {
			t.Errorf("unexpected request %s", r.URL)
		}
		switch {
		case slices.Contains(refused, r.Host):
			writeJSON(w, 401, `{"error":"unauthorized"}`)
		case slices.Contains(following, r.Host):
			writeJSON(w, 200, `{"repositories":[{"name":"colette-api","full_name":"colette-club/colette-api","code_host":"github"}]}`)
		default:
			writeJSON(w, 200, `{"repositories":[]}`)
		}
	}
}

// inCloneOfColetteAPI moves the test into a checkout whose origin is git@github.com:colette-club/colette-api.git.
func inCloneOfColetteAPI(t *testing.T) {
	t.Helper()
	_, clone := linkClone(t)
	mustGit(t, clone, "remote", "set-url", "origin", "git@github.com:colette-club/colette-api.git")
	t.Chdir(clone)
}

func TestTheOneOrganizationFollowingTheRepoIsPicked(t *testing.T) {
	inCloneOfColetteAPI(t)
	f := newFakeCadre(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/repositories" {
			followedBy(t, []string{"colette.cadre.test"}, nil)(w, r)
			return
		}
		answerMe(w, r)
	})
	h := pickHarness(t, f, withLogins("northwind", "colette"), nil)

	if code := cli.Run([]string{"whoami"}, h.deps); code != 0 {
		t.Fatalf("code = %d, stderr %q", code, h.errb)
	}
	if want := "Using colette: it follows colette-club/colette-api.\n"; h.errb.String() != want {
		t.Errorf("stderr = %q, want %q", h.errb, want)
	}
	if want := "Signed in to colette (colette.cadre.test) as ada@colette.cadre.test.\n"; h.out.String() != want {
		t.Errorf("stdout = %q, want %q", h.out, want)
	}
	for _, host := range []string{"colette.cadre.test", "northwind.cadre.test"} {
		got := f.to(host)
		if len(got) == 0 || got[0].path != "/api/repositories" || got[0].auth != "Bearer cadre_"+strings.TrimSuffix(host, ".cadre.test") {
			t.Errorf("%s got %v, want its own key on /api/repositories first", host, got)
		}
	}
	if got := f.to("northwind.cadre.test"); len(got) != 1 {
		t.Errorf("northwind got %v, want only the one question", got)
	}
}

func TestTwoFollowersStopWithBothNamed(t *testing.T) {
	tests := []struct {
		name      string
		logins    []string
		following []string
		want      string
	}{
		{"two", []string{"northwind", "colette", "mosh"}, []string{"northwind.cadre.test", "colette.cadre.test"},
			"colette and northwind both follow colette-club/colette-api. Add --org <slug> to say which organization.\n"},
		{"three", []string{"northwind", "colette", "mosh"}, []string{"northwind.cadre.test", "colette.cadre.test", "mosh.cadre.test"},
			"colette, mosh and northwind all follow colette-club/colette-api. Add --org <slug> to say which organization.\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inCloneOfColetteAPI(t)
			f := newFakeCadre(t, followedBy(t, tt.following, nil))
			h := pickHarness(t, f, withLogins(tt.logins...), nil)

			if code := cli.Run([]string{"whoami"}, h.deps); code != 1 {
				t.Errorf("code = %d, want 1", code)
			}
			if h.errb.String() != tt.want || h.out.Len() != 0 {
				t.Errorf("stderr = %q, stdout = %q, want stderr %q", h.errb, h.out, tt.want)
			}
		})
	}
}

func TestNoFollowerListsTheLogins(t *testing.T) {
	inCloneOfColetteAPI(t)
	f := newFakeCadre(t, followedBy(t, nil, nil))
	h := pickHarness(t, f, withLogins("northwind", "colette"), nil)

	if code := cli.Run([]string{"whoami"}, h.deps); code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	if want := "You have logins for colette, northwind. Add --org <slug> to say which organization.\n"; h.errb.String() != want {
		t.Errorf("stderr = %q, want %q", h.errb, want)
	}
}

func TestAnAnswerForAnotherRepoIsNotFollowing(t *testing.T) {
	inCloneOfColetteAPI(t)
	f := newFakeCadre(t, func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, 200, `{"repositories":[{"name":"other","full_name":"colette-club/other","code_host":"github"}]}`)
	})
	h := pickHarness(t, f, withLogins("northwind", "colette"), nil)

	if code := cli.Run([]string{"whoami"}, h.deps); code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	if want := "You have logins for colette, northwind. Add --org <slug> to say which organization.\n"; h.errb.String() != want {
		t.Errorf("stderr = %q, want %q", h.errb, want)
	}
}

func TestA401WhileAskingStopsTheCommand(t *testing.T) {
	inCloneOfColetteAPI(t)
	f := newFakeCadre(t, followedBy(t, []string{"colette.cadre.test"}, []string{"northwind.cadre.test"}))
	h := pickHarness(t, f, withLogins("colette", "northwind"), nil)

	if code := cli.Run([]string{"whoami"}, h.deps); code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	want := "Your key for northwind is no longer valid. Run cadre login --org northwind, or cadre logout --org northwind to drop it.\n"
	if h.errb.String() != want || h.out.Len() != 0 {
		t.Errorf("stderr = %q, stdout = %q, want stderr %q", h.errb, h.out, want)
	}
}

func TestTheFirst401InSlugOrderIsNamed(t *testing.T) {
	inCloneOfColetteAPI(t)
	f := newFakeCadre(t, followedBy(t, nil, []string{"northwind.cadre.test", "colette.cadre.test"}))
	h := pickHarness(t, f, withLogins("northwind", "colette"), nil)

	if code := cli.Run([]string{"whoami"}, h.deps); code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	if want := "Your key for colette is no longer valid. Run cadre login --org colette, or cadre logout --org colette to drop it.\n"; h.errb.String() != want {
		t.Errorf("stderr = %q, want %q", h.errb, want)
	}
}

// failingFor sends every request to a server except those to the hosts it names, which fail.
type failingFor struct {
	next  http.RoundTripper
	hosts []string
}

func (f failingFor) RoundTrip(req *http.Request) (*http.Response, error) {
	if slices.Contains(f.hosts, req.URL.Host) {
		return nil, errors.New("connection refused")
	}
	return f.next.RoundTrip(req)
}

func TestAServerThatCannotAnswerStopsTheCommand(t *testing.T) {
	inCloneOfColetteAPI(t)
	f := newFakeCadre(t, followedBy(t, []string{"colette.cadre.test"}, nil))
	h := pickHarness(t, f, withLogins("colette", "northwind"), nil)
	h.deps.HTTP = &http.Client{Transport: failingFor{next: h.deps.HTTP.Transport, hosts: []string{"northwind.cadre.test"}}}

	if code := cli.Run([]string{"whoami"}, h.deps); code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	want := "Could not complete the request to http://northwind.cadre.test: Get \"http://northwind.cadre.test/api/repositories?full_name=colette-club%2Fcolette-api\": connection refused\n"
	if h.errb.String() != want || h.out.Len() != 0 {
		t.Errorf("stderr = %q, stdout = %q, want stderr %q", h.errb, h.out, want)
	}
}

func TestAKeyRefusedBeatsAServerThatCannotAnswer(t *testing.T) {
	inCloneOfColetteAPI(t)
	f := newFakeCadre(t, followedBy(t, nil, []string{"northwind.cadre.test"}))
	h := pickHarness(t, f, withLogins("colette", "northwind"), nil)
	h.deps.HTTP = &http.Client{Transport: failingFor{next: h.deps.HTTP.Transport, hosts: []string{"colette.cadre.test"}}}

	if code := cli.Run([]string{"whoami"}, h.deps); code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	if want := "Your key for northwind is no longer valid. Run cadre login --org northwind, or cadre logout --org northwind to drop it.\n"; h.errb.String() != want {
		t.Errorf("stderr = %q, want %q", h.errb, want)
	}
}

func TestOutsideACheckoutSkipsTheRepoStep(t *testing.T) {
	t.Chdir(t.TempDir())
	f := newFakeCadre(t, followedBy(t, []string{"colette.cadre.test"}, nil))
	h := pickHarness(t, f, withLogins("northwind", "colette"), nil)

	if code := cli.Run([]string{"whoami"}, h.deps); code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	if want := "You have logins for colette, northwind. Add --org <slug> to say which organization.\n"; h.errb.String() != want {
		t.Errorf("stderr = %q, want %q", h.errb, want)
	}
	if got := f.all(); len(got) != 0 {
		t.Errorf("requests = %v, want none", got)
	}
}

func TestACheckoutWhoseOriginIsNotARepoSkipsTheRepoStep(t *testing.T) {
	_, clone := linkClone(t)
	mustGit(t, clone, "remote", "set-url", "origin", "https://example.com/")
	t.Chdir(clone)
	f := newFakeCadre(t, followedBy(t, []string{"colette.cadre.test"}, nil))
	h := pickHarness(t, f, withLogins("northwind", "colette"), nil)

	if code := cli.Run([]string{"whoami"}, h.deps); code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	if got := f.all(); len(got) != 0 {
		t.Errorf("requests = %v, want none", got)
	}
}

func TestGitMissingSkipsTheRepoStep(t *testing.T) {
	inCloneOfColetteAPI(t)
	t.Setenv("PATH", t.TempDir())
	f := newFakeCadre(t, followedBy(t, []string{"colette.cadre.test"}, nil))
	h := pickHarness(t, f, withLogins("northwind", "colette"), nil)

	if code := cli.Run([]string{"whoami"}, h.deps); code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	if want := "You have logins for colette, northwind. Add --org <slug> to say which organization.\n"; h.errb.String() != want {
		t.Errorf("stderr = %q, want %q", h.errb, want)
	}
	if got := f.all(); len(got) != 0 {
		t.Errorf("requests = %v, want none", got)
	}
}

func TestOrgFlagNeverAsksWhichOrganizationFollows(t *testing.T) {
	inCloneOfColetteAPI(t)
	f := newFakeCadre(t, answerMe)
	h := pickHarness(t, f, withLogins("northwind", "colette"), map[string]string{"CADRE_ORG": "northwind"})

	if code := cli.Run([]string{"whoami", "--org", "colette"}, h.deps); code != 0 {
		t.Fatalf("code = %d, stderr %q", code, h.errb)
	}
	for _, v := range f.all() {
		if v.path == "/api/repositories" {
			t.Errorf("asked %s which organization follows the repo", v.host)
		}
	}
	if h.errb.Len() != 0 {
		t.Errorf("stderr = %q, want nothing", h.errb)
	}
}

// readOnlyConfigDir makes the folder that holds h's config refuse new files until the test ends.
func readOnlyConfigDir(t *testing.T, h *harness) {
	t.Helper()
	dir := filepath.Dir(h.cfgPath)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o700) })
}

func TestALegacyLoginThatCannotBeSavedSaysSo(t *testing.T) {
	tests := []struct {
		name   string
		answer func(w http.ResponseWriter, r *http.Request)
	}{
		{"dropped", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 401, `{"error":"x"}`) }},
		{"migrated", meWithOrganization("colette", "http://colette.cadre.test")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFakeCadre(t, tt.answer)
			h := pickHarness(t, f, nil, nil)
			before := writeConfig(t, h, legacyColette)
			readOnlyConfigDir(t, h)

			if code := cli.Run([]string{"whoami"}, h.deps); code != 1 {
				t.Errorf("code = %d, want 1", code)
			}
			if want := "could not save " + h.cfgPath + ": "; !strings.HasPrefix(h.errb.String(), want) {
				t.Errorf("stderr = %q, want it to start with %q", h.errb, want)
			}
			if after := readConfig(t, h); string(after) != string(before) {
				t.Errorf("file = %s, want it untouched", after)
			}
		})
	}
}

func TestLegacyLoginAtAnIPAddressHasNoBaseDomain(t *testing.T) {
	f := newFakeCadre(t, meWithOrganization("colette", "http://colette.0.0.1:4000"))
	h := pickHarness(t, f, nil, nil)
	before := writeConfig(t, h, `{"url":"http://127.0.0.1:4000","api_key":"cadre_old","email":"ada@colette.club"}`)

	if code := cli.Run([]string{"whoami"}, h.deps); code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	if want := "http://127.0.0.1:4000 answered an address outside 127.0.0.1: http://colette.0.0.1:4000. Nothing was saved.\n" + msgRemoveLegacy; h.errb.String() != want {
		t.Errorf("stderr = %q, want %q", h.errb, want)
	}
	if after := readConfig(t, h); string(after) != string(before) {
		t.Errorf("file = %s, want it untouched", after)
	}
}

func TestAnOrganizationNameInShapeIsLookedUp(t *testing.T) {
	for _, slug := range []string{"ab", "9lives", "a-b", strings.Repeat("a", 40)} {
		t.Run(slug, func(t *testing.T) {
			f := newFakeCadre(t, answerMe)
			h := pickHarness(t, f, withLogins("colette"), nil)

			if code := cli.Run([]string{"whoami", "--org", slug}, h.deps); code != 1 {
				t.Errorf("code = %d, want 1", code)
			}
			if want := "No login for " + slug + " on this computer. Run cadre login --org " + slug + ".\n"; h.errb.String() != want {
				t.Errorf("stderr = %q, want %q", h.errb, want)
			}
		})
	}
}

func TestAnAnswerInAnotherCaseIsFollowing(t *testing.T) {
	inCloneOfColetteAPI(t)
	f := newFakeCadre(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/repositories" && r.Host == "colette.cadre.test" {
			writeJSON(w, 200, `{"repositories":[{"name":"Colette-API","full_name":"Colette-Club/Colette-API","code_host":"github"}]}`)
			return
		}
		if r.URL.Path == "/api/repositories" {
			followedBy(t, nil, nil)(w, r)
			return
		}
		answerMe(w, r)
	})
	h := pickHarness(t, f, withLogins("northwind", "colette"), nil)

	if code := cli.Run([]string{"whoami"}, h.deps); code != 0 {
		t.Fatalf("code = %d, stderr %q", code, h.errb)
	}
	if want := "Using colette: it follows colette-club/colette-api.\n"; h.errb.String() != want {
		t.Errorf("stderr = %q, want %q", h.errb, want)
	}
}

func TestAServerFailureNamesTheAddressWithoutItsTrailingSlash(t *testing.T) {
	inCloneOfColetteAPI(t)
	f := newFakeCadre(t, followedBy(t, nil, nil))
	cfg := withLogins("colette", "northwind")
	cfg.Logins[1].URL += "/"
	h := pickHarness(t, f, cfg, nil)
	h.deps.HTTP = &http.Client{Transport: failingFor{next: h.deps.HTTP.Transport, hosts: []string{"northwind.cadre.test"}}}

	if code := cli.Run([]string{"whoami"}, h.deps); code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	if want := "Could not complete the request to http://northwind.cadre.test: "; !strings.HasPrefix(h.errb.String(), want) {
		t.Errorf("stderr = %q, want it to start with %q", h.errb, want)
	}
}

func TestALegacyLoginAddressIsTrimmedOfItsTrailingSlash(t *testing.T) {
	f := newFakeCadre(t, func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 401, `{"error":"unauthorized"}`) })
	h := pickHarness(t, f, nil, nil)
	writeConfig(t, h, `{"url":"http://colette.cadre.test/","api_key":"cadre_old","email":"ada@colette.club"}`)

	if code := cli.Run([]string{"whoami"}, h.deps); code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	if want := "Your login to http://colette.cadre.test no longer works. Run cadre login.\n"; h.errb.String() != want {
		t.Errorf("stderr = %q, want %q", h.errb, want)
	}
	if got := f.all(); len(got) != 1 || got[0].path != "/api/me" {
		t.Errorf("requests = %v, want one for /api/me", got)
	}
}

func TestALegacyLoginAskIdentifiesThisCLI(t *testing.T) {
	var agent string
	f := newFakeCadre(t, func(w http.ResponseWriter, r *http.Request) {
		agent = r.UserAgent()
		writeJSON(w, 401, `{"error":"unauthorized"}`)
	})
	h := pickHarness(t, f, nil, nil)
	writeConfig(t, h, legacyColette)

	cli.Run([]string{"whoami"}, h.deps)

	if want := "cadre-cli/" + h.deps.Version; agent != want {
		t.Errorf("User-Agent = %q, want %q", agent, want)
	}
}

func TestALegacyLoginOnAHostWithAnEmptyBaseIsRefused(t *testing.T) {
	f := newFakeCadre(t, meWithOrganization("colette", "http://colette.cadre.test"))
	h := pickHarness(t, f, nil, nil)
	before := writeConfig(t, h, `{"url":"http://colette.","api_key":"cadre_old","email":"ada@colette.club"}`)

	if code := cli.Run([]string{"whoami"}, h.deps); code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	if want := "http://colette. answered an address outside colette.: http://colette.cadre.test. Nothing was saved.\n" + msgRemoveLegacy; h.errb.String() != want {
		t.Errorf("stderr = %q, want %q", h.errb, want)
	}
	if after := readConfig(t, h); string(after) != string(before) {
		t.Errorf("file = %s, want it untouched", after)
	}
}
