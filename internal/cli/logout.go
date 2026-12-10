package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/djeusette/cadre_cli/internal/config"
)

// runLogout removes one login from this computer: the one --org or CADRE_ORG names, else the one a command would
// pick. Without --org, a stored single login that can't be updated is dropped instead. It never revokes the key, which
// stays valid on the server until it is revoked or expires.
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

	p, err := resolve(context.Background(), env, &cfg, cfgPath, org)
	switch {
	case err == nil:
		if len(cfg.Logins) > 1 {
			announce(env, p)
		}
		return removeLogin(env, cfgPath, cfg, p.login)
	case org == "" && isPick(err, pickLegacyKept):
		return removeLegacy(env, cfgPath, cfg)
	}
	return refuseLogout(env, cfg, named, err)
}

// refuseLogout says why there is no login to remove, once resolve has migrated any stored single login. With an
// organization named, resolve's refusal can only mean it has no login.
func refuseLogout(env Env, cfg config.Config, named string, err error) int {
	var pick *pickError
	switch {
	case !errors.As(err, &pick), pick.kind == pickLegacyDropped, pick.kind == pickLegacyKept:
		return failPick(env, err)
	case named != "":
		fmt.Fprintf(env.Stderr, "No login for %s on this computer.\n", named)
		return 1
	case len(cfg.Logins) == 0:
		fmt.Fprintln(env.Stdout, "No login to remove.")
		return 0
	case pick.kind == pickUnclear:
		fmt.Fprintf(env.Stderr, "You have logins for %s. Add --org <slug> to say which to remove.\n", strings.Join(cfg.Slugs(), ", "))
		return 1
	}
	return failPick(env, err)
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

// removeLegacy drops the stored single login, which migrate could not update, without asking its server again: Save
// never writes it.
func removeLegacy(env Env, cfgPath string, cfg config.Config) int {
	address := strings.TrimRight(cfg.Legacy.URL, "/")
	if err := config.Save(cfgPath, cfg); err != nil {
		return fail(env, fmt.Errorf("could not save %s: %w", cfgPath, err))
	}
	fmt.Fprintf(env.Stdout, "Logged out of %s.\n", printable(address))
	return 0
}
