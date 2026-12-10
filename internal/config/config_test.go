package config_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/djeusette/cadre_cli/internal/config"
)

func getenvFrom(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestSaveWritesPrivateFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cadre", "config.json")
	want := config.Config{
		Server: "https://www.x.test",
		Logins: []config.Login{{Organization: "colette", URL: "https://colette.x.test", APIKey: "cadre_abc", Email: "a@b.c"}},
	}

	if err := config.Save(path, want); err != nil {
		t.Fatalf("Save: %v", err)
	}

	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := fi.Mode().Perm(); got != 0o600 {
		t.Errorf("file mode = %o, want 600", got)
	}
	di, err := os.Stat(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if got := di.Mode().Perm(); got != 0o700 {
		t.Errorf("dir mode = %o, want 700", got)
	}

	got, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Load = %+v, want %+v", got, want)
	}
}

func TestLoadMissingFileIsEmpty(t *testing.T) {
	got, err := config.Load(filepath.Join(t.TempDir(), "nope.json"))
	if err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
	if !reflect.DeepEqual(got, config.Config{}) {
		t.Errorf("got %+v, want zero Config", got)
	}
}

func TestPathHonorsXDG(t *testing.T) {
	got, err := config.Path(getenvFrom(map[string]string{"XDG_CONFIG_HOME": "/x", "HOME": "/h"}))
	if err != nil || got != "/x/cadre/config.json" {
		t.Errorf("got %q, %v", got, err)
	}

	got, err = config.Path(getenvFrom(map[string]string{"HOME": "/h"}))
	if err != nil || got != "/h/.config/cadre/config.json" {
		t.Errorf("got %q, %v", got, err)
	}
}

func TestPathUsesCadreConfigDir(t *testing.T) {
	got, err := config.Path(getenvFrom(map[string]string{"CADRE_CONFIG_DIR": "/c", "XDG_CONFIG_HOME": "/x", "HOME": "/h"}))
	if err != nil || got != "/c/config.json" {
		t.Errorf("got %q, %v", got, err)
	}
}

func writeFile(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadReadsALegacySingleLogin(t *testing.T) {
	path := writeFile(t, `{"url":"https://x.test","api_key":"cadre_abc","email":"a@b.c"}`)

	got, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := &config.Login{URL: "https://x.test", APIKey: "cadre_abc", Email: "a@b.c"}
	if !reflect.DeepEqual(got.Legacy, want) {
		t.Errorf("Legacy = %+v, want %+v", got.Legacy, want)
	}
	if len(got.Logins) != 0 {
		t.Errorf("Logins = %+v, want none", got.Logins)
	}
}

func TestLoadNeedsBothOldKeysForALegacyLogin(t *testing.T) {
	for _, body := range []string{`{"url":"https://x.test"}`, `{"api_key":"cadre_abc"}`} {
		got, err := config.Load(writeFile(t, body))
		if err != nil {
			t.Fatalf("%s: Load: %v", body, err)
		}
		if got.Legacy != nil {
			t.Errorf("%s: Legacy = %+v, want nil", body, got.Legacy)
		}
	}
}

func TestLoadIgnoresOldKeysBesideLogins(t *testing.T) {
	path := writeFile(t, `{"url":"https://x.test","api_key":"cadre_abc","logins":[{"organization":"colette","url":"https://colette.x.test","api_key":"k","email":"a@b.c"}]}`)

	got, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.Legacy != nil {
		t.Errorf("Legacy = %+v, want nil", got.Legacy)
	}
	if len(got.Logins) != 1 {
		t.Errorf("Logins = %+v, want one", got.Logins)
	}
}

func TestSaveWritesOnlyTheNewShape(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	c := config.Config{
		Server: "https://www.x.test",
		Logins: []config.Login{{Organization: "colette", URL: "https://colette.x.test", APIKey: "k", Email: "a@b.c"}},
		Legacy: &config.Login{URL: "https://old.test", APIKey: "old"},
	}
	if err := config.Save(path, c); err != nil {
		t.Fatalf("Save: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var keys map[string]any
	if err := json.Unmarshal(data, &keys); err != nil {
		t.Fatal(err)
	}
	if len(keys) != 2 || keys["server"] == nil || keys["logins"] == nil {
		t.Errorf("keys = %v, want only server and logins", keys)
	}

	got, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Server != c.Server || !reflect.DeepEqual(got.Logins, c.Logins) || got.Legacy != nil {
		t.Errorf("Load = %+v", got)
	}
}

func TestFindAndSlugs(t *testing.T) {
	c := config.Config{Logins: []config.Login{{Organization: "mosh"}, {Organization: "colette", APIKey: "k"}}}

	if l, ok := c.Find("colette"); !ok || l.APIKey != "k" {
		t.Errorf("Find(colette) = %+v, %v", l, ok)
	}
	if _, ok := c.Find("nope"); ok {
		t.Error("Find(nope) found a login")
	}
	if got := c.Slugs(); !reflect.DeepEqual(got, []string{"colette", "mosh"}) {
		t.Errorf("Slugs = %v", got)
	}
}

func TestPutReplacesTheSameOrganization(t *testing.T) {
	c := config.Config{Server: "https://www.x.test", Logins: []config.Login{
		{Organization: "colette", APIKey: "old"}, {Organization: "mosh", APIKey: "m"},
	}}

	replaced := c.Put("https://www.x.test", config.Login{Organization: "colette", APIKey: "new"})

	if replaced {
		t.Error("replaced = true, want false: the server is the same")
	}
	if len(c.Logins) != 2 {
		t.Fatalf("Logins = %+v, want two", c.Logins)
	}
	if l, _ := c.Find("colette"); l.APIKey != "new" {
		t.Errorf("colette key = %q, want new", l.APIKey)
	}
	if l, _ := c.Find("mosh"); l.APIKey != "m" {
		t.Errorf("mosh key = %q, want m", l.APIKey)
	}
}

func TestPutAddsANewOrganization(t *testing.T) {
	c := config.Config{Server: "https://www.x.test", Logins: []config.Login{{Organization: "colette"}}}

	c.Put("https://www.x.test", config.Login{Organization: "mosh"})

	if got := c.Slugs(); !reflect.DeepEqual(got, []string{"colette", "mosh"}) {
		t.Errorf("Slugs = %v", got)
	}
}

func TestPutToAnotherServerReplacesTheList(t *testing.T) {
	c := config.Config{Server: "https://www.x.test", Logins: []config.Login{{Organization: "colette"}, {Organization: "mosh"}}}

	replaced := c.Put("https://www.y.test", config.Login{Organization: "acme"})

	if !replaced {
		t.Error("replaced = false, want true")
	}
	if c.Server != "https://www.y.test" || !reflect.DeepEqual(c.Slugs(), []string{"acme"}) {
		t.Errorf("config = %+v", c)
	}
}

func TestPutOnAnEmptyConfigReplacesNothing(t *testing.T) {
	var c config.Config

	if c.Put("https://www.x.test", config.Login{Organization: "colette"}) {
		t.Error("replaced = true, want false")
	}
	if c.Server != "https://www.x.test" || len(c.Logins) != 1 {
		t.Errorf("config = %+v", c)
	}
}

func TestRemove(t *testing.T) {
	c := config.Config{Server: "https://www.x.test", Logins: []config.Login{
		{Organization: "colette", APIKey: "c"}, {Organization: "mosh", APIKey: "m"},
	}}

	if !c.Remove("colette") {
		t.Error("Remove(colette) = false, want true")
	}
	if c.Remove("colette") {
		t.Error("Remove(colette) twice = true, want false")
	}
	if c.Remove("nope") {
		t.Error("Remove(nope) = true, want false")
	}
	if got := c.Slugs(); !reflect.DeepEqual(got, []string{"mosh"}) || c.Server != "https://www.x.test" {
		t.Errorf("config = %+v, want only mosh on the same server", c)
	}
}

func TestReplaces(t *testing.T) {
	withLogins := config.Config{Server: "https://www.x.test", Logins: []config.Login{{Organization: "colette"}}}
	for _, c := range []struct {
		name   string
		cfg    config.Config
		server string
		want   bool
	}{
		{"another server with logins", withLogins, "https://www.y.test", true},
		{"the same server", withLogins, "https://www.x.test", false},
		{"another server with no login", config.Config{Server: "https://www.x.test"}, "https://www.y.test", false},
		{"an empty config", config.Config{}, "https://www.x.test", false},
	} {
		if got := c.cfg.Replaces(c.server); got != c.want {
			t.Errorf("%s: Replaces = %v, want %v", c.name, got, c.want)
		}
	}
}
