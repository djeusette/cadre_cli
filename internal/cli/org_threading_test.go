package cli_test

import (
	"strings"
	"testing"

	"github.com/djeusette/cadre_cli/internal/cli"
)

// Every command that talks to Cadre takes --org to its login, so two logins and no CADRE_ORG never end in
// "You have logins for".
func TestEveryCommandUsesTheOrganizationNamedByOrg(t *testing.T) {
	file := writeFile(t, "{}")
	commands := [][]string{
		{"whoami"},
		{"status"},
		{"status", "wish-reminders"},
		{"project", "create", file},
		{"project", "pull", "wish-reminders"},
		{"project", "update", file},
		{"project", "archive", "wish-reminders"},
		{"project", "unarchive", "wish-reminders"},
		{"spec", "pull", "wish-reminders/1"},
		{"spec", "push", "wish-reminders/1", file},
		{"pr", "link", "https://github.com/colette-club/colette-api/pull/1", "wish-reminders/1"},
		{"repo", "set", "shop-site", "--platform", "render"},
		{"repo", "unset", "shop-site", "--platform", "render"},
		{"repo", "show", "shop-site"},
		{"fly", "org", "add", "colette"},
		{"fly", "org", "remove", "colette"},
		{"vercel", "team", "add", "colette"},
		{"vercel", "team", "remove", "colette"},
		{"app-store", "key", "add", "KEY1", "--issuer", "iss"},
		{"app-store", "key", "remove", "KEY1"},
		{"google-play", "account", "add"},
		{"google-play", "account", "remove", "ada@colette.iam.gserviceaccount.com"},
		{"link"},
		{"deploy", "shop-site"},
		{"orgs"},
		{"logout"},
	}
	for _, command := range commands {
		t.Run(strings.Join(command, " "), func(t *testing.T) {
			t.Chdir(t.TempDir())
			f := newFakeCadre(t, answerMe)
			h := pickHarness(t, f, withLogins("colette", "northwind"), nil)
			h.deps.Stdin = strings.NewReader("")
			h.deps.Terminal = func() bool { return false }

			cli.Run(append(command, "--org", "northwind"), h.deps)

			if strings.Contains(h.errb.String(), "You have logins for") {
				t.Errorf("stderr = %q, want --org to pick northwind", h.errb)
			}
			if got := f.to("colette.cadre.test"); len(got) != 0 {
				t.Errorf("colette got %v, want nothing", got)
			}
		})
	}
}
