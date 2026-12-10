package cli

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/djeusette/cadre_cli/internal/api"
	"github.com/djeusette/cadre_cli/internal/config"
)

const msgNotSignedIn = "Not signed in. Run cadre login."

// slugShape is an organization's address name, as the server's Slug.shaped?/1 has it, but for two dashes in a row,
// which Go's regexp can't refuse without lookahead: shapedSlug checks those.
var slugShape = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,38}[a-z0-9]$`)

// source is the step of the resolver that picked a login.
type source int

const (
	fromFlag source = iota + 1 // --org
	fromEnv                    // CADRE_ORG
	fromOnly                   // the only login
	fromRepo                   // the organization that follows the checkout's repo: Task 6 adds the step
)

// pickError is why no login was picked: the line the CLI prints, and whether the call itself was wrong (exit 2).
type pickError struct {
	line  string
	usage bool
}

func (e *pickError) Error() string { return e.line }

// resolve picks the login a command uses, first match wins: a stored single login is migrated first (step 0), then
// --org (1), CADRE_ORG (2), the only login (3). With none of them it says why (5). An organization named by --org or
// CADRE_ORG with no login never falls back to another one.
func resolve(ctx context.Context, env Env, cfg *config.Config, cfgPath, org string) (config.Login, source, error) {
	named, from, err := namedOrganization(env, org)
	if err != nil {
		return config.Login{}, 0, err
	}
	if err := migrate(ctx, env, cfg, cfgPath); err != nil {
		return config.Login{}, 0, err
	}
	if named != "" {
		login, ok := cfg.Find(named)
		if !ok {
			return config.Login{}, 0, &pickError{line: fmt.Sprintf("No login for %s on this computer. Run cadre login --org %s.", named, named)}
		}
		return login, from, nil
	}
	if len(cfg.Logins) == 1 {
		return cfg.Logins[0], fromOnly, nil
	}
	return config.Login{}, 0, noPick(*cfg)
}

// namedOrganization is the organization --org names, else CADRE_ORG, else none. A name out of shape is a usage error
// that names where it came from.
func namedOrganization(env Env, org string) (string, source, error) {
	switch {
	case org != "":
		return checkedSlug(org, "--org", fromFlag)
	case env.Getenv("CADRE_ORG") != "":
		return checkedSlug(env.Getenv("CADRE_ORG"), "CADRE_ORG", fromEnv)
	}
	return "", 0, nil
}

func checkedSlug(slug, where string, from source) (string, source, error) {
	if !shapedSlug(slug) {
		return "", 0, badOrg(where)
	}
	return slug, from, nil
}

func badOrg(where string) error {
	return &pickError{line: where + " must be an organization's address name, such as colette.", usage: true}
}

func shapedSlug(slug string) bool {
	return slugShape.MatchString(slug) && !strings.Contains(slug, "--")
}

// noPick is step 5: no login, or several and nothing to tell them apart.
func noPick(cfg config.Config) error {
	if len(cfg.Logins) == 0 {
		return &pickError{line: msgNotSignedIn}
	}
	return &pickError{line: fmt.Sprintf("You have logins for %s. Add --org <slug> to say which organization.", strings.Join(cfg.Slugs(), ", "))}
}

// migrate turns a stored single login into the list's first login, asking its server which organization the key is
// in. A key refused, or an address no organization has, drops the login and saves; any other failure changes
// nothing. It does nothing without a stored single login.
func migrate(ctx context.Context, env Env, cfg *config.Config, cfgPath string) error {
	legacy := cfg.Legacy
	if legacy == nil {
		return nil
	}
	address := strings.TrimRight(legacy.URL, "/")
	client := &api.Client{BaseURL: address, APIKey: legacy.APIKey, UserAgent: "cadre-cli/" + env.Version, HTTP: env.HTTP}

	me, err := client.Me(ctx)
	var status *api.StatusError
	switch {
	case errors.Is(err, api.ErrUnauthorized), errors.As(err, &status) && status.Status == 404:
		cfg.Legacy = nil
		if err := config.Save(cfgPath, *cfg); err != nil {
			return fmt.Errorf("could not save %s: %w", cfgPath, err)
		}
		return &pickError{line: fmt.Sprintf("Your login to %s no longer works. Run cadre login.", address)}
	case err != nil:
		return &pickError{line: fmt.Sprintf("Could not reach %s to update your login: %v.", address, err)}
	case me.Organization == nil:
		return &pickError{line: fmt.Sprintf("%s didn't say which organization this key is for. Nothing was saved.", address)}
	}

	server := frontDoor(address)
	organizationURL, ok := acceptedURL(server, me.Organization.Slug, me.Organization.URL)
	if !ok {
		return &pickError{line: fmt.Sprintf("%s answered an address outside %s: %s. Nothing was saved.", address, baseOf(address), me.Organization.URL)}
	}
	cfg.Legacy = nil
	cfg.Put(server, config.Login{Organization: me.Organization.Slug, URL: organizationURL, APIKey: legacy.APIKey, Email: me.Email})
	if err := config.Save(cfgPath, *cfg); err != nil {
		return fmt.Errorf("could not save %s: %w", cfgPath, err)
	}
	return nil
}

// frontDoor is the www address of the domain address is on: https://colette.usecadre.app gives
// https://www.usecadre.app. An address whose host has a single label has none, and gives "".
func frontDoor(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return ""
	}
	base, ok := baseDomain(u.Hostname())
	if !ok {
		return ""
	}
	return u.Scheme + "://" + withPort("www."+base, u.Port())
}

// baseOf is the domain address is on, for a message: its host without the first label, or the host itself when it
// has a single label.
func baseOf(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return address
	}
	if base, ok := baseDomain(u.Hostname()); ok {
		return base
	}
	return u.Hostname()
}

// baseDomain is host without its first label, lower-cased; false when host has a single label.
func baseDomain(host string) (string, bool) {
	_, base, ok := strings.Cut(strings.ToLower(host), ".")
	return base, ok && base != ""
}

// acceptedURL is the organization slug's address rebuilt as scheme://host[:port], when raw is exactly
// <slug>.<base> on server's scheme and port, with no userinfo, query, fragment or path but "/". <base> is server's
// host without its first label, so a server whose host has a single label accepts nothing.
func acceptedURL(server, slug, raw string) (string, bool) {
	s, err := url.Parse(server)
	if err != nil || !shapedSlug(slug) {
		return "", false
	}
	base, ok := baseDomain(s.Hostname())
	if !ok {
		return "", false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", false
	}
	clean := u.User == nil && u.RawQuery == "" && !u.ForceQuery && u.Fragment == "" && u.Opaque == "" &&
		(u.Path == "" || u.Path == "/")
	host := slug + "." + base
	if !clean || u.Scheme != s.Scheme || u.Port() != s.Port() || strings.ToLower(u.Hostname()) != host {
		return "", false
	}
	return s.Scheme + "://" + withPort(host, s.Port()), true
}

func withPort(host, port string) string {
	if port == "" {
		return host
	}
	return host + ":" + port
}
