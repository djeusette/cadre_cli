package cli_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/djeusette/cadre_cli/internal/cli"
)

func TestAValidationErrorPrintsNoControlCharacters(t *testing.T) {
	var got string
	srv := projectServer(t, 422, `{"errors":[{"path":"na\u001b[2Jme","message":"is \u001b[2Jrequired"}]}`, &got)
	h := newHarness(t, srv, colette(), nil)

	if code := cli.Run([]string{"project", "create", writeFile(t, "{}")}, h.deps); code != 1 {
		t.Fatalf("code = %d", code)
	}
	if want := "na[2Jme: is [2Jrequired\n"; h.errb.String() != want {
		t.Errorf("stderr = %q, want %q", h.errb, want)
	}
}

func TestAFailedCallPrintsNoControlCharacters(t *testing.T) {
	f := newFakeCadre(t, answerMe)
	h := pickHarness(t, f, withLogins("colette"), nil)
	h.deps.HTTP = &http.Client{Transport: failingWith{errors.New("bad \x1b[2Janswer")}}

	if code := cli.Run([]string{"whoami"}, h.deps); code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	if strings.ContainsRune(h.errb.String(), '\x1b') || !strings.Contains(h.errb.String(), "bad [2Janswer") {
		t.Errorf("stderr = %q, want the error without its ESC", h.errb)
	}
}

func TestAConfigThatCannotBeReadStopsACommand(t *testing.T) {
	f := newFakeCadre(t, answerMe)
	h := pickHarness(t, f, nil, nil)
	writeConfig(t, h, `{not json`)

	if code := cli.Run([]string{"whoami"}, h.deps); code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	if !strings.Contains(h.errb.String(), "parse ") || h.out.Len() != 0 {
		t.Errorf("stderr = %q, stdout = %q, want a parse error", h.errb, h.out)
	}
	if got := f.all(); len(got) != 0 {
		t.Errorf("requests = %v, want none", got)
	}
}

func TestAStoredAddressWithATrailingSlashIsUsedWithout(t *testing.T) {
	f := newFakeCadre(t, answerMe)
	cfg := withLogins("colette")
	cfg.Logins[0].URL += "/"
	h := pickHarness(t, f, cfg, nil)

	if code := cli.Run([]string{"whoami", "--json"}, h.deps); code != 0 {
		t.Fatalf("code = %d, stderr %q", code, h.errb)
	}
	want := `{"email":"ada@colette.cadre.test","url":"http://colette.cadre.test","organization":{"slug":"colette","name":"colette"}}` + "\n"
	if h.out.String() != want {
		t.Errorf("stdout = %q, want %q", h.out, want)
	}
	if got := f.all(); len(got) != 1 || got[0].path != "/api/me" {
		t.Errorf("requests = %v, want one for /api/me", got)
	}
}

func TestLogoutOfTheOnlyLoginAnnouncesNothing(t *testing.T) {
	f := newFakeCadre(t, answerMe)
	h := pickHarness(t, f, withLogins("colette"), map[string]string{"CADRE_ORG": "colette"})

	if code := cli.Run([]string{"logout"}, h.deps); code != 0 || h.errb.Len() != 0 {
		t.Errorf("code = %d, stderr = %q, want no line", code, h.errb)
	}
}

const storedWithEscapes = `{"server":"http://www.cadre.test","logins":[{"organization":"col\u001b[2Jette","url":"http://colette.cadre.test\u001b[2J/","api_key":"cadre_k","email":"ada@\u001b[2Jcolette.club"}]}`

func TestLogoutPrintsNoControlCharactersAndTrimsTheAddress(t *testing.T) {
	h := pickHarness(t, newFakeCadre(t, answerMe), nil, nil)
	writeConfig(t, h, storedWithEscapes)

	if code := cli.Run([]string{"logout"}, h.deps); code != 0 {
		t.Fatalf("code = %d, stderr %q", code, h.errb)
	}
	want := "Logged out of col[2Jette. Its key stays on http://colette.cadre.test[2J/keys until you revoke it or it expires.\n"
	if h.out.String() != want {
		t.Errorf("stdout = %q, want %q", h.out, want)
	}
}

func TestLogoutOfAKeptLoginPrintsNoControlCharactersAndTrimsTheAddress(t *testing.T) {
	h := pickHarness(t, newFakeCadre(t, answerMe), nil, nil)
	writeConfig(t, h, `{"url":"http://colette.cadre.test\u001b[2J/","api_key":"cadre_old","email":"ada@colette.club"}`)

	if code := cli.Run([]string{"logout"}, h.deps); code != 0 {
		t.Fatalf("code = %d, stderr %q", code, h.errb)
	}
	if want := "Logged out of http://colette.cadre.test[2J.\n"; h.out.String() != want {
		t.Errorf("stdout = %q, want %q", h.out, want)
	}
}

func TestOrgsPrintsNoControlCharactersInAStoredLogin(t *testing.T) {
	h := pickHarness(t, newFakeCadre(t, answerMe), nil, nil)
	writeConfig(t, h, storedWithEscapes)

	if code := cli.Run([]string{"orgs"}, h.deps); code != 0 {
		t.Fatalf("code = %d, stderr %q", code, h.errb)
	}
	out := h.out.String()
	if strings.ContainsRune(out, '\x1b') || !strings.Contains(out, "col[2Jette") || !strings.Contains(out, "http://colette.cadre.test[2J/") {
		t.Errorf("stdout = %q, want the login without its ESC", out)
	}
}

func TestAnUnreadableAnswerNamesTheStoredAddressWithoutItsTrailingSlash(t *testing.T) {
	f := newFakeCadre(t, func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, `not json`) })
	cfg := withLogins("colette")
	cfg.Logins[0].URL += "/"
	h := pickHarness(t, f, cfg, nil)

	if code := cli.Run([]string{"whoami"}, h.deps); code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	if want := "unexpected response from http://colette.cadre.test (status 200)"; !strings.Contains(h.errb.String(), want) {
		t.Errorf("stderr = %q, want it to contain %q", h.errb, want)
	}
}
