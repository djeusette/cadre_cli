package cli_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/djeusette/cadre_cli/internal/cli"
	"github.com/djeusette/cadre_cli/internal/config"
)

// followingColette answers a repository question as followedBy does, and GET /api/me as answerMe does.
func followingColette(t *testing.T, refused ...string) func(w http.ResponseWriter, r *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/repositories" {
			followedBy(t, []string{"colette.cadre.test"}, refused)(w, r)
			return
		}
		answerMe(w, r)
	}
}

// orgsLine is the line cadre orgs prints for a login of withLogins, with the columns as wide as northwind's.
func orgsLine(slug, suffix string) string {
	return fmt.Sprintf("%-11s%-22s%s%s\n", slug, slug+".cadre.test", "ada@"+slug+".test", suffix)
}

func TestOrgsListsEachLoginAndThePick(t *testing.T) {
	inCloneOfColetteAPI(t)
	f := newFakeCadre(t, followingColette(t))
	h := pickHarness(t, f, withLogins("northwind", "colette"), nil)

	if code := cli.Run([]string{"orgs"}, h.deps); code != 0 {
		t.Fatalf("code = %d, stderr %q", code, h.errb)
	}
	if want := orgsLine("colette", " (this folder)") + orgsLine("northwind", ""); h.out.String() != want || h.errb.Len() != 0 {
		t.Errorf("stdout = %q, stderr = %q, want stdout %q", h.out, h.errb, want)
	}

	h = pickHarness(t, f, withLogins("northwind", "colette"), nil)
	if code := cli.Run([]string{"orgs", "--json"}, h.deps); code != 0 {
		t.Fatalf("--json: code = %d, stderr %q", code, h.errb)
	}
	want := `{"server":"http://www.cadre.test","logins":[` +
		`{"organization":"colette","url":"http://colette.cadre.test","email":"ada@colette.test","picked":true},` +
		`{"organization":"northwind","url":"http://northwind.cadre.test","email":"ada@northwind.test","picked":false}]}` + "\n"
	if h.out.String() != want || h.errb.Len() != 0 {
		t.Errorf("--json: stdout = %q, stderr = %q, want stdout %q", h.out, h.errb, want)
	}
}

func TestOrgsOrgFlagMarksThatLogin(t *testing.T) {
	t.Chdir(t.TempDir())
	f := newFakeCadre(t, answerMe)
	h := pickHarness(t, f, withLogins("northwind", "colette"), nil)

	if code := cli.Run([]string{"orgs", "--org", "northwind"}, h.deps); code != 0 {
		t.Fatalf("code = %d, stderr %q", code, h.errb)
	}
	if want := orgsLine("colette", "") + orgsLine("northwind", " (this folder)"); h.out.String() != want {
		t.Errorf("stdout = %q, want %q", h.out, want)
	}
}

func TestOrgsWithNoLogin(t *testing.T) {
	f := newFakeCadre(t, answerMe)
	h := pickHarness(t, f, nil, nil)

	if code := cli.Run([]string{"orgs"}, h.deps); code != 0 {
		t.Fatalf("code = %d, stderr %q", code, h.errb)
	}
	if want := "No logins. Run cadre login.\n"; h.out.String() != want || h.errb.Len() != 0 {
		t.Errorf("stdout = %q, stderr = %q, want stdout %q", h.out, h.errb, want)
	}

	h = pickHarness(t, f, nil, nil)
	if code := cli.Run([]string{"orgs", "--json"}, h.deps); code != 0 {
		t.Fatalf("--json: code = %d, stderr %q", code, h.errb)
	}
	if want := `{"server":"","logins":[]}` + "\n"; h.out.String() != want {
		t.Errorf("--json: stdout = %q, want %q", h.out, want)
	}
}

func TestOrgsNeverFailsOnAnUnclearPick(t *testing.T) {
	tests := []struct {
		name  string
		setup func(t *testing.T)
		serve func(t *testing.T) func(w http.ResponseWriter, r *http.Request)
	}{
		{"outside a checkout", func(t *testing.T) { t.Chdir(t.TempDir()) }, func(t *testing.T) func(http.ResponseWriter, *http.Request) { return followingColette(t) }},
		{"a refused key", inCloneOfColetteAPI, func(t *testing.T) func(http.ResponseWriter, *http.Request) {
			return followingColette(t, "northwind.cadre.test")
		}},
		{"two followers", inCloneOfColetteAPI, func(t *testing.T) func(http.ResponseWriter, *http.Request) {
			return followedBy(t, []string{"colette.cadre.test", "northwind.cadre.test"}, nil)
		}},
		{"a server that can't answer", inCloneOfColetteAPI, func(*testing.T) func(http.ResponseWriter, *http.Request) {
			return func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 500, `{"error":"boom"}`) }
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.setup(t)
			f := newFakeCadre(t, tt.serve(t))
			h := pickHarness(t, f, withLogins("northwind", "colette"), nil)

			if code := cli.Run([]string{"orgs"}, h.deps); code != 0 {
				t.Fatalf("code = %d, stderr %q", code, h.errb)
			}
			if want := orgsLine("colette", "") + orgsLine("northwind", ""); h.out.String() != want || h.errb.Len() != 0 {
				t.Errorf("stdout = %q, stderr = %q, want stdout %q and no pick", h.out, h.errb, want)
			}
		})
	}
}

func TestOrgsMigratesALegacyLoginOnceThenMarksIt(t *testing.T) {
	f := newFakeCadre(t, meWithOrganization("colette", "http://colette.cadre.test"))
	h := pickHarness(t, f, nil, nil)
	writeConfig(t, h, legacyColette)

	if code := cli.Run([]string{"orgs"}, h.deps); code != 0 {
		t.Fatalf("code = %d, stderr %q", code, h.errb)
	}
	if want := "colette  colette.cadre.test  ada@colette.club (this folder)\n"; h.out.String() != want {
		t.Errorf("stdout = %q, want %q", h.out, want)
	}
	if got := f.all(); len(got) != 1 || got[0].path != "/api/me" {
		t.Errorf("requests = %v, want the legacy login checked once", got)
	}
	if got := h.load(t); len(got.Logins) != 1 || got.Legacy != nil {
		t.Errorf("config = %+v, want the login migrated", got)
	}
}

func TestOrgsStopsWhenTheLegacyLoginNoLongerWorks(t *testing.T) {
	f := newFakeCadre(t, func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 401, `{"error":"unauthorized"}`) })
	h := pickHarness(t, f, nil, nil)
	writeConfig(t, h, legacyColette)

	if code := cli.Run([]string{"orgs"}, h.deps); code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	if want := "Your login to http://colette.cadre.test no longer works. Run cadre login.\n"; h.errb.String() != want || h.out.Len() != 0 {
		t.Errorf("stderr = %q, stdout = %q, want stderr %q", h.errb, h.out, want)
	}
}

func TestOrgsPrintsNoControlCharacters(t *testing.T) {
	f := newFakeCadre(t, answerMe)
	cfg := withLogins("colette")
	cfg.Logins[0].Email = "ada\x1b[31m@colette.test"
	h := pickHarness(t, f, cfg, nil)

	if code := cli.Run([]string{"orgs"}, h.deps); code != 0 {
		t.Fatalf("code = %d", code)
	}
	if want := "colette  colette.cadre.test  ada[31m@colette.test (this folder)\n"; h.out.String() != want {
		t.Errorf("stdout = %q, want %q", h.out, want)
	}
}

func TestOrgsBadOrgIsAUsageError(t *testing.T) {
	for _, c := range []struct {
		args []string
		vars map[string]string
		want string
	}{
		{[]string{"orgs", "--org", "Not A Slug"}, nil, "--org must be an organization's address name, such as colette.\n"},
		{[]string{"orgs"}, map[string]string{"CADRE_ORG": "Not A Slug"}, "CADRE_ORG must be an organization's address name, such as colette.\n"},
	} {
		f := newFakeCadre(t, answerMe)
		h := pickHarness(t, f, withLogins("colette"), c.vars)

		if code := cli.Run(c.args, h.deps); code != 2 {
			t.Errorf("%q: code = %d, want 2", c.args, code)
		}
		if h.errb.String() != c.want || h.out.Len() != 0 {
			t.Errorf("%q: stderr = %q, stdout = %q, want stderr %q", c.args, h.errb, h.out, c.want)
		}
		if got := f.all(); len(got) != 0 {
			t.Errorf("%q: requests = %v, want none", c.args, got)
		}
	}
}

func TestOrgsTakesNoArgument(t *testing.T) {
	f := newFakeCadre(t, answerMe)
	h := pickHarness(t, f, withLogins("colette"), nil)

	if code := cli.Run([]string{"orgs", "colette"}, h.deps); code != 2 {
		t.Errorf("code = %d, want 2", code)
	}
	if want := "Usage: cadre orgs\nRun cadre help orgs for details.\n"; h.errb.String() != want {
		t.Errorf("stderr = %q, want %q", h.errb, want)
	}
}

const loggedOutOfNorthwind = "Logged out of northwind. Its key stays on http://northwind.cadre.test/keys until you revoke it or it expires.\n"

func TestLogoutWithOrgRemovesOnlyThatLogin(t *testing.T) {
	f := newFakeCadre(t, answerMe)
	h := pickHarness(t, f, withLogins("colette", "northwind"), map[string]string{"CADRE_ORG": "colette"})

	if code := cli.Run([]string{"logout", "--org", "northwind"}, h.deps); code != 0 {
		t.Fatalf("code = %d, stderr %q", code, h.errb)
	}
	if h.out.String() != loggedOutOfNorthwind || h.errb.Len() != 0 {
		t.Errorf("stdout = %q, stderr = %q", h.out, h.errb)
	}
	got := h.load(t)
	if want := []config.Login{orgLogin("colette")}; !slices.Equal(got.Logins, want) || got.Server != "http://www.cadre.test" {
		t.Errorf("config = %+v, want only colette on the same server", got)
	}
	if got := f.all(); len(got) != 0 {
		t.Errorf("requests = %v, want none: logout never calls the server", got)
	}
}

func TestLogoutOfTheOnlyLoginLeavesNone(t *testing.T) {
	f := newFakeCadre(t, answerMe)
	h := pickHarness(t, f, withLogins("northwind"), nil)

	if code := cli.Run([]string{"logout"}, h.deps); code != 0 {
		t.Fatalf("code = %d, stderr %q", code, h.errb)
	}
	if h.out.String() != loggedOutOfNorthwind {
		t.Errorf("stdout = %q", h.out)
	}
	if got := h.load(t); len(got.Logins) != 0 {
		t.Errorf("config = %+v, want no login", got)
	}
	if got := f.all(); len(got) != 0 {
		t.Errorf("requests = %v, want none", got)
	}
}

func TestLogoutPicksLikeACommand(t *testing.T) {
	inCloneOfColetteAPI(t)
	f := newFakeCadre(t, followingColette(t))
	h := pickHarness(t, f, withLogins("northwind", "colette"), nil)

	if code := cli.Run([]string{"logout"}, h.deps); code != 0 {
		t.Fatalf("code = %d, stderr %q", code, h.errb)
	}
	want := "Logged out of colette. Its key stays on http://colette.cadre.test/keys until you revoke it or it expires.\n"
	if h.out.String() != want {
		t.Errorf("stdout = %q, want %q", h.out, want)
	}
	if want := "Using colette: it follows colette-club/colette-api.\n"; h.errb.String() != want {
		t.Errorf("stderr = %q, want %q", h.errb, want)
	}
	if got := h.load(t); !slices.Equal(got.Logins, []config.Login{orgLogin("northwind")}) {
		t.Errorf("config = %+v, want only northwind", got)
	}
}

func TestLogoutNamedByCadreOrgRemovesThatLogin(t *testing.T) {
	t.Chdir(t.TempDir())
	f := newFakeCadre(t, answerMe)
	h := pickHarness(t, f, withLogins("colette", "northwind"), map[string]string{"CADRE_ORG": "northwind"})

	if code := cli.Run([]string{"logout"}, h.deps); code != 0 {
		t.Fatalf("code = %d, stderr %q", code, h.errb)
	}
	if h.out.String() != loggedOutOfNorthwind {
		t.Errorf("stdout = %q", h.out)
	}
	if want := "Using northwind (CADRE_ORG).\n"; h.errb.String() != want {
		t.Errorf("stderr = %q, want %q", h.errb, want)
	}
}

func TestLogoutCantTellAsksForOrg(t *testing.T) {
	t.Chdir(t.TempDir())
	f := newFakeCadre(t, answerMe)
	h := pickHarness(t, f, withLogins("northwind", "colette"), nil)
	before := readConfig(t, h)

	if code := cli.Run([]string{"logout"}, h.deps); code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	if want := "You have logins for colette, northwind. Add --org <slug> to say which to remove.\n"; h.errb.String() != want || h.out.Len() != 0 {
		t.Errorf("stderr = %q, stdout = %q, want stderr %q", h.errb, h.out, want)
	}
	if string(readConfig(t, h)) != string(before) {
		t.Errorf("config = %s, want it untouched", readConfig(t, h))
	}
}

// Step 4's other refusals keep their lines, and nothing is removed.
func TestLogoutKeepsThePickersOtherRefusals(t *testing.T) {
	tests := []struct {
		name  string
		serve func(t *testing.T) func(w http.ResponseWriter, r *http.Request)
		want  string
	}{
		{"two followers", func(t *testing.T) func(http.ResponseWriter, *http.Request) {
			return followedBy(t, []string{"colette.cadre.test", "northwind.cadre.test"}, nil)
		}, "colette and northwind both follow colette-club/colette-api. Add --org <slug> to say which organization.\n"},
		{"a refused key", func(t *testing.T) func(http.ResponseWriter, *http.Request) {
			return followedBy(t, nil, []string{"northwind.cadre.test"})
		}, "Your key for northwind is no longer valid. Run cadre login --org northwind, or cadre logout --org northwind to drop it.\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inCloneOfColetteAPI(t)
			f := newFakeCadre(t, tt.serve(t))
			h := pickHarness(t, f, withLogins("northwind", "colette"), nil)
			before := readConfig(t, h)

			if code := cli.Run([]string{"logout"}, h.deps); code != 1 {
				t.Errorf("code = %d, want 1", code)
			}
			if h.errb.String() != tt.want || h.out.Len() != 0 {
				t.Errorf("stderr = %q, stdout = %q, want stderr %q", h.errb, h.out, tt.want)
			}
			if string(readConfig(t, h)) != string(before) {
				t.Errorf("config = %s, want it untouched", readConfig(t, h))
			}
		})
	}
}

func TestLogoutUnknownOrg(t *testing.T) {
	for _, env := range []map[string]string{nil, {"CADRE_ORG": "mosh"}} {
		f := newFakeCadre(t, answerMe)
		h := pickHarness(t, f, withLogins("colette", "northwind"), env)
		before := readConfig(t, h)
		args := []string{"logout"}
		if env == nil {
			args = append(args, "--org", "mosh")
		}

		if code := cli.Run(args, h.deps); code != 1 {
			t.Errorf("%q: code = %d, want 1", args, code)
		}
		if want := "No login for mosh on this computer.\n"; h.errb.String() != want || h.out.Len() != 0 {
			t.Errorf("%q: stderr = %q, stdout = %q, want stderr %q", args, h.errb, h.out, want)
		}
		if string(readConfig(t, h)) != string(before) {
			t.Errorf("%q: config = %s, want it untouched", args, readConfig(t, h))
		}
	}
}

func TestLogoutUnknownOrgWithNoLogin(t *testing.T) {
	f := newFakeCadre(t, answerMe)
	h := pickHarness(t, f, nil, nil)

	if code := cli.Run([]string{"logout", "--org", "mosh"}, h.deps); code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	if want := "No login for mosh on this computer.\n"; h.errb.String() != want {
		t.Errorf("stderr = %q, want %q", h.errb, want)
	}
}

func TestLogoutWithNoLogin(t *testing.T) {
	f := newFakeCadre(t, answerMe)
	h := pickHarness(t, f, nil, nil)

	if code := cli.Run([]string{"logout"}, h.deps); code != 0 {
		t.Errorf("code = %d, want 0", code)
	}
	if want := "No login to remove.\n"; h.out.String() != want || h.errb.Len() != 0 {
		t.Errorf("stdout = %q, stderr = %q, want stdout %q", h.out, h.errb, want)
	}
}

func TestLogoutBadOrgIsAUsageError(t *testing.T) {
	f := newFakeCadre(t, answerMe)
	h := pickHarness(t, f, withLogins("colette"), nil)

	if code := cli.Run([]string{"logout", "--org", "Not A Slug"}, h.deps); code != 2 {
		t.Errorf("code = %d, want 2", code)
	}
	if want := "--org must be an organization's address name, such as colette.\n"; h.errb.String() != want {
		t.Errorf("stderr = %q, want %q", h.errb, want)
	}
	if got := h.load(t); len(got.Logins) != 1 {
		t.Errorf("config = %+v, want it untouched", got)
	}
}

func TestLogoutTakesNoArgument(t *testing.T) {
	f := newFakeCadre(t, answerMe)
	h := pickHarness(t, f, withLogins("colette"), nil)

	if code := cli.Run([]string{"logout", "colette"}, h.deps); code != 2 {
		t.Errorf("code = %d, want 2", code)
	}
	if want := "Usage: cadre logout [--org <slug>]\nRun cadre help logout for details.\n"; h.errb.String() != want {
		t.Errorf("stderr = %q, want %q", h.errb, want)
	}
	if got := h.load(t); len(got.Logins) != 1 {
		t.Errorf("config = %+v, want it untouched", got)
	}
}

func TestLogoutThatCannotSaveSaysSo(t *testing.T) {
	f := newFakeCadre(t, answerMe)
	h := pickHarness(t, f, withLogins("northwind"), nil)
	readOnlyConfigDir(t, h)

	if code := cli.Run([]string{"logout"}, h.deps); code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	if h.out.Len() != 0 || h.errb.Len() == 0 {
		t.Errorf("stdout = %q, stderr = %q, want the failure on stderr only", h.out, h.errb)
	}
}

func TestLogoutMigratesALegacyLoginFirst(t *testing.T) {
	f := newFakeCadre(t, meWithOrganization("colette", "http://colette.cadre.test"))
	h := pickHarness(t, f, nil, nil)
	writeConfig(t, h, legacyColette)

	if code := cli.Run([]string{"logout"}, h.deps); code != 0 {
		t.Fatalf("code = %d, stderr %q", code, h.errb)
	}
	want := "Logged out of colette. Its key stays on http://colette.cadre.test/keys until you revoke it or it expires.\n"
	if h.out.String() != want {
		t.Errorf("stdout = %q, want %q", h.out, want)
	}
	if got := h.load(t); len(got.Logins) != 0 || got.Legacy != nil {
		t.Errorf("config = %+v, want no login", got)
	}
}

func TestLogoutStopsWhenTheLegacyLoginNoLongerWorks(t *testing.T) {
	f := newFakeCadre(t, func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 401, `{"error":"unauthorized"}`) })
	h := pickHarness(t, f, nil, nil)
	writeConfig(t, h, legacyColette)

	if code := cli.Run([]string{"logout"}, h.deps); code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	if want := "Your login to http://colette.cadre.test no longer works. Run cadre login.\n"; h.errb.String() != want || h.out.Len() != 0 {
		t.Errorf("stderr = %q, stdout = %q, want stderr %q", h.errb, h.out, want)
	}
}

// A stored single login that can't be updated is dropped by logout with no --org, without another request.
func TestLogoutDropsALegacyLoginThatCannotBeUpdated(t *testing.T) {
	down := newFakeCadre(t, answerMe)
	down.srv.Close()
	tests := []struct {
		name     string
		f        *fakeCadre
		requests int
	}{
		{"unreachable", down, 0},
		{"an address off the base", newFakeCadre(t, meWithOrganization("colette", "http://colette.evil.test")), 1},
		{"no organization", newFakeCadre(t, func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, `{"email":"ada@colette.club"}`) }), 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := pickHarness(t, tt.f, nil, nil)
			writeConfig(t, h, legacyColette)

			if code := cli.Run([]string{"logout"}, h.deps); code != 0 {
				t.Fatalf("code = %d, stderr %q", code, h.errb)
			}
			if want := "Logged out of http://colette.cadre.test.\n"; h.out.String() != want || h.errb.Len() != 0 {
				t.Errorf("stdout = %q, stderr = %q, want stdout %q", h.out, h.errb, want)
			}
			if got := h.load(t); got.Legacy != nil || len(got.Logins) != 0 {
				t.Errorf("config = %+v, want no login", got)
			}
			if strings.Contains(string(readConfig(t, h)), "cadre_old") {
				t.Errorf("file = %s, still holds the key", readConfig(t, h))
			}
			if got := tt.f.all(); len(got) != tt.requests {
				t.Errorf("requests = %v, want %d", got, tt.requests)
			}
		})
	}
}

// logout --org names an organization, which a stored single login that can't be updated may not be: it stays.
func TestLogoutWithOrgKeepsALegacyLoginThatCannotBeUpdated(t *testing.T) {
	f := newFakeCadre(t, func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, `{"email":"ada@colette.club"}`) })
	h := pickHarness(t, f, nil, nil)
	before := writeConfig(t, h, legacyColette)

	if code := cli.Run([]string{"logout", "--org", "colette"}, h.deps); code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	want := "http://colette.cadre.test didn't say which organization this key is for. Nothing was saved.\n" + msgRemoveLegacy
	if h.errb.String() != want || h.out.Len() != 0 {
		t.Errorf("stderr = %q, stdout = %q, want stderr %q", h.errb, h.out, want)
	}
	if after := readConfig(t, h); string(after) != string(before) {
		t.Errorf("file = %s, want it untouched", after)
	}
}

func TestLogoutThatCannotSaveTheDroppedLegacyLoginSaysSo(t *testing.T) {
	f := newFakeCadre(t, func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, `{"email":"ada@colette.club"}`) })
	h := pickHarness(t, f, nil, nil)
	before := writeConfig(t, h, legacyColette)
	readOnlyConfigDir(t, h)

	if code := cli.Run([]string{"logout"}, h.deps); code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	if want := "could not save " + h.cfgPath + ": "; !strings.HasPrefix(h.errb.String(), want) || h.out.Len() != 0 {
		t.Errorf("stderr = %q, stdout = %q, want stderr starting %q", h.errb, h.out, want)
	}
	if after := readConfig(t, h); string(after) != string(before) {
		t.Errorf("file = %s, want it untouched", after)
	}
}
