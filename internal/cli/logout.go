package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/djeusette/cadre_cli/internal/config"
)

// runLogout removes one login from this computer: the one --org or CADRE_ORG names, else the one a command would
// pick. It never calls the server itself; the key stays valid there until it is revoked or expires.
func runLogout(env Env, org string, args []string) int {
	if len(args) != 0 {
		return usageError(env, "logout")
	}
	named, _, err := namedOrganization(env, org)
	if err != nil {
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

	switch _, found := cfg.Find(named); {
	case named != "" && !found:
		fmt.Fprintf(env.Stderr, "No login for %s on this computer.\n", named)
		return 1
	case named == "" && len(cfg.Logins) == 0:
		fmt.Fprintln(env.Stdout, "No login to remove.")
		return 0
	}

	login, from, err := resolve(ctx, env, &cfg, cfgPath, org)
	var pick *pickError
	if errors.As(err, &pick) && pick.unclear {
		fmt.Fprintf(env.Stderr, "You have logins for %s. Add --org <slug> to say which to remove.\n", strings.Join(cfg.Slugs(), ", "))
		return 1
	}
	if err != nil {
		return failPick(env, err)
	}
	if len(cfg.Logins) > 1 {
		announce(ctx, env, login, from)
	}
	return removeLogin(env, cfgPath, cfg, login)
}

func removeLogin(env Env, cfgPath string, cfg config.Config, login config.Login) int {
	cfg.Remove(login.Organization)
	if err := config.Save(cfgPath, cfg); err != nil {
		return fail(env, fmt.Errorf("could not save %s: %w", cfgPath, err))
	}
	fmt.Fprintf(env.Stdout, "Logged out of %s. Its key stays on %s/keys until you revoke it or it expires.\n",
		printable(login.Organization), printable(strings.TrimRight(login.URL, "/")))
	return 0
}
