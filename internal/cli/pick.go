package cli

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/djeusette/cadre_cli/internal/api"
	"github.com/djeusette/cadre_cli/internal/config"
	"github.com/djeusette/cadre_cli/internal/git"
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
	fromRepo                   // the only organization that follows the checkout's repo
)

// picked is the login resolve picked, the step that picked it and, when step 4 did, the repo its organization follows.
type picked struct {
	login config.Login
	from  source
	repo  string
}

// pickKind is what kind of reason a pickError gives, for the callers that act on it.
type pickKind int

const (
	pickStop          pickKind = iota // any other reason: the command stops (exit 1)
	pickUsage                         // the call itself was wrong (exit 2)
	pickUnclear                       // several logins and nothing to tell them apart: step 5's second line
	pickLegacyDropped                 // migrate dropped a stored single login whose key or address no longer works
	pickLegacyKept                    // migrate could not update a stored single login, and kept it
)

// pickError is why no login was picked: the line the CLI prints, and its kind.
type pickError struct {
	line string
	kind pickKind
}

func (e *pickError) Error() string { return e.line }

// isPick reports whether err is a pickError of kind.
func isPick(err error, kind pickKind) bool {
	var pick *pickError
	return errors.As(err, &pick) && pick.kind == kind
}

// resolve picks the login a command uses, first match wins: a stored single login is migrated first (step 0), then
// --org (1), CADRE_ORG (2), the only login (3), the only organization that follows the checkout's repo (4). With
// none of them it says why (5). An organization named by --org or CADRE_ORG with no login never falls back to
// another one.
func resolve(ctx context.Context, env Env, cfg *config.Config, cfgPath, org string) (picked, error) {
	named, from, err := namedOrganization(env, org)
	if err != nil {
		return picked{}, err
	}
	if err := migrate(ctx, env, cfg, cfgPath); err != nil {
		return picked{}, err
	}
	if named != "" {
		login, ok := cfg.Find(named)
		if !ok {
			return picked{}, &pickError{line: fmt.Sprintf("No login for %s on this computer. Run cadre login --org %s.", named, named)}
		}
		return picked{login: login, from: from}, nil
	}
	if len(cfg.Logins) == 1 {
		return picked{login: cfg.Logins[0], from: fromOnly}, nil
	}
	return followingTheRepo(ctx, env, cfg)
}

// followingTheRepo is step 4: with several logins, the one whose organization follows the repo named by the
// checkout's origin. Outside a checkout, with an origin it can't read, or with no organization following, it falls
// to step 5. Several following, or a server that can't answer, stop the command.
func followingTheRepo(ctx context.Context, env Env, cfg *config.Config) (picked, error) {
	repo, ok := checkoutRepository(ctx)
	if !ok {
		return picked{}, noPick(*cfg)
	}
	following, err := followers(ctx, env, cfg.Logins, repo)
	switch {
	case err != nil:
		return picked{}, err
	case len(following) == 1:
		return picked{login: following[0], from: fromRepo, repo: repo}, nil
	case len(following) > 1:
		return picked{}, bothFollow(following, repo)
	}
	return picked{}, noPick(*cfg)
}

// checkoutRepository is the "owner/name" of the working directory's checkout's origin. Anything that keeps git from
// saying so, from a folder with no checkout to a missing git, gives false.
func checkoutRepository(ctx context.Context) (string, bool) {
	checkout, err := git.Open(ctx)
	if err != nil {
		return "", false
	}
	repo, err := checkout.Repository(ctx)
	return repo, err == nil
}

// followers asks every login's server at once whether its organization follows repo, and returns the logins that do,
// in slug order. A key refused returns its login's key line, the first in slug order; a server that can't answer
// returns the first such line in slug order. Neither ever counts as not following.
func followers(ctx context.Context, env Env, logins []config.Login, repo string) ([]config.Login, error) {
	ordered := slices.SortedFunc(slices.Values(logins), func(a, b config.Login) int { return strings.Compare(a.Organization, b.Organization) })
	follows := make([]bool, len(ordered))
	errs := make([]error, len(ordered))
	var wg sync.WaitGroup
	for i, login := range ordered {
		wg.Add(1)
		go func() {
			defer wg.Done()
			refs, err := loginClient(env, login).RepositoriesByFullName(ctx, repo)
			follows[i] = slices.ContainsFunc(refs, func(ref api.RepositoryRef) bool { return strings.EqualFold(ref.FullName, repo) })
			errs[i] = err
		}()
	}
	wg.Wait()

	if err := firstFailure(ordered, errs); err != nil {
		return nil, err
	}
	var following []config.Login
	for i, login := range ordered {
		if follows[i] {
			following = append(following, login)
		}
	}
	return following, nil
}

// firstFailure is the key line of the first login, in order, whose key was refused, else the "could not complete" line
// of the first login whose server failed, else nil.
func firstFailure(logins []config.Login, errs []error) error {
	for i, err := range errs {
		if errors.Is(err, api.ErrUnauthorized) {
			return &pickError{line: keyRefused(logins[i].Organization)}
		}
	}
	for i, err := range errs {
		if err != nil {
			return &pickError{line: fmt.Sprintf("Could not complete the request to %s: %v", strings.TrimRight(logins[i].URL, "/"), err)}
		}
	}
	return nil
}

func keyRefused(slug string) string {
	return fmt.Sprintf("Your key for %[1]s is no longer valid. Run cadre login --org %[1]s, or cadre logout --org %[1]s to drop it.", slug)
}

// bothFollow is step 4's refusal to pick: two or more organizations follow repo.
func bothFollow(following []config.Login, repo string) error {
	slugs := make([]string, len(following))
	for i, login := range following {
		slugs[i] = login.Organization
	}
	last := len(slugs) - 1
	verb := "both"
	if last > 1 {
		verb = "all"
	}
	return &pickError{line: fmt.Sprintf("%s and %s %s follow %s. Add --org <slug> to say which organization.", strings.Join(slugs[:last], ", "), slugs[last], verb, repo)}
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
	return &pickError{line: where + " must be an organization's address name, such as colette.", kind: pickUsage}
}

func shapedSlug(slug string) bool {
	return slugShape.MatchString(slug) && !strings.Contains(slug, "--")
}

// noPick is step 5: no login, or several and nothing to tell them apart.
func noPick(cfg config.Config) error {
	if len(cfg.Logins) == 0 {
		return &pickError{line: msgNotSignedIn}
	}
	return &pickError{line: fmt.Sprintf("You have logins for %s. Add --org <slug> to say which organization.", strings.Join(cfg.Slugs(), ", ")), kind: pickUnclear}
}

// migrate turns a stored single login into the list's first login, asking its server which organization the key is
// in. A key refused, or an address no organization has, drops the login and saves (pickLegacyDropped); a server
// that can't answer, or answers no organization or one off its base, changes nothing (pickLegacyKept). It does
// nothing without a stored single login.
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
		return &pickError{line: fmt.Sprintf("Your login to %s no longer works. Run cadre login.", address), kind: pickLegacyDropped}
	case err != nil:
		return legacyKept(fmt.Sprintf("Could not reach %s to update your login: %s.", address, printable(err.Error())))
	case me.Organization == nil:
		return legacyKept(fmt.Sprintf("%s didn't say which organization this key is for. Nothing was saved.", address))
	}

	server := frontDoor(address)
	organizationURL, ok := acceptedURL(server, me.Organization.Slug, me.Organization.URL)
	if !ok {
		return legacyKept(fmt.Sprintf("%s answered an address outside %s: %s. Nothing was saved.", address, baseOf(address), printable(me.Organization.URL)))
	}
	cfg.Legacy = nil
	cfg.Put(server, config.Login{Organization: me.Organization.Slug, URL: organizationURL, APIKey: legacy.APIKey, Email: me.Email})
	if err := config.Save(cfgPath, *cfg); err != nil {
		return fmt.Errorf("could not save %s: %w", cfgPath, err)
	}
	return nil
}

// legacyKept is migrate's refusal when it kept a stored single login it could not update: line, then how to drop it.
func legacyKept(line string) error {
	return &pickError{line: line + "\nRun cadre logout to remove it.", kind: pickLegacyKept}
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

// baseDomain is host without its first label, lower-cased; false when host has a single label or is an IP address.
func baseDomain(host string) (string, bool) {
	if net.ParseIP(host) != nil {
		return "", false
	}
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
	clean := u.User == nil && u.RawQuery == "" && !u.ForceQuery && u.Fragment == "" &&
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
