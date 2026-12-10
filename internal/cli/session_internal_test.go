package cli

import (
	"errors"
	"strings"
	"testing"
)

func TestPrintableDropsControlAndFormatCharacters(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"Colette", "Colette"},
		{"Café ✓", "Café ✓"},
		{"Co\x1b[31mlette", "Co[31mlette"},
		{"Co\x1b]0;title\alette", "Co]0;titlelette"},
		{"tab\tnew\nline\rdel\x7f", "tabnewlinedel"},
		{"‮evil", "evil"},
		{"zero​width", "zerowidth"},
		{"c1\u009bcontrol", "c1control"},
	} {
		if got := printable(c.in); got != c.want {
			t.Errorf("printable(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestFailAPIPrintsNoControlCharacters(t *testing.T) {
	var errb strings.Builder
	s := &session{env: Env{Stderr: &errb}, baseURL: "https://colette.usecadre.app"}

	if code := s.failAPI(errors.New("bad \x1b[2Janswer")); code != 1 {
		t.Errorf("code = %d", code)
	}
	if want := "Could not complete the request to https://colette.usecadre.app: bad [2Janswer\n"; errb.String() != want {
		t.Errorf("stderr = %q, want %q", errb.String(), want)
	}
}
