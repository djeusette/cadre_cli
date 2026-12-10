package cli

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/djeusette/cadre_cli/internal/config"
)

// orgsJSON is what orgs --json prints.
type orgsJSON struct {
	Server string         `json:"server"`
	Logins []orgLoginJSON `json:"logins"`
}

type orgLoginJSON struct {
	Organization string `json:"organization"`
	URL          string `json:"url"`
	Email        string `json:"email"`
	Picked       bool   `json:"picked"`
}

// runOrgs lists the logins on this computer, in slug order, and marks the one this folder picks. It needs no login,
// and a pick it can't make, whatever the reason, only leaves every login unmarked.
func runOrgs(env Env, asJSON bool, org string, args []string) int {
	if len(args) != 0 {
		return usageError(env, "orgs")
	}
	if _, _, err := namedOrganization(env, org); err != nil {
		return failPick(env, err)
	}
	cfgPath, cfg, err := loadConfig(env)
	if err != nil {
		return fail(env, err)
	}
	ctx := context.Background()
	if err := migrate(ctx, env, &cfg, cfgPath); err != nil {
		return failPick(env, err)
	}

	picked := ""
	if p, err := resolve(ctx, env, &cfg, cfgPath, org); err == nil {
		picked = p.login.Organization
	}
	logins := slices.SortedFunc(slices.Values(cfg.Logins), func(a, b config.Login) int {
		return strings.Compare(a.Organization, b.Organization)
	})

	if asJSON {
		out := orgsJSON{Server: cfg.Server, Logins: make([]orgLoginJSON, len(logins))}
		for i, l := range logins {
			out.Logins[i] = orgLoginJSON{Organization: l.Organization, URL: l.URL, Email: l.Email, Picked: l.Organization == picked}
		}
		return printJSON(&session{env: env}, out)
	}
	if len(logins) == 0 {
		fmt.Fprintln(env.Stdout, "No logins. Run cadre login.")
		return 0
	}
	table := tabwriter.NewWriter(env.Stdout, 0, 0, 2, ' ', 0)
	for _, l := range logins {
		mark := ""
		if l.Organization == picked {
			mark = " (this folder)"
		}
		fmt.Fprintf(table, "%s\t%s\t%s%s\n", printable(l.Organization), printable(hostOf(l.URL)), printable(l.Email), mark)
	}
	if err := table.Flush(); err != nil {
		return fail(env, err)
	}
	return 0
}
