package cli

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/djeusette/cadre_cli/internal/api"
	"github.com/djeusette/cadre_cli/internal/config"
)

const (
	defaultPollInterval = 2 * time.Second
	defaultServer       = "https://www.usecadre.app"
	msgBadURL           = "--url must be an http:// or https:// URL with a host, such as https://www.usecadre.app."
)

// runLogin dispatches `login`, `login --url <url>` or `login --url=<url>`. It signs in to the organization org names,
// or the one picked in the browser, on the server loginServerURL chooses, and adds that organization's login to the
// list.
func runLogin(env Env, asJSON bool, org string, args []string) int {
	given, org, code := loginTarget(env, org, args)
	if code != 0 {
		return code
	}
	cfgPath, cfg, err := loadConfig(env)
	if err != nil {
		return fail(env, err)
	}
	ctx := context.Background()
	if err := migrate(ctx, env, &cfg, cfgPath); err != nil && !legacyDropped(err, cfg) {
		return failPick(env, err)
	}

	server := loginServerURL(cfg, given)
	s := newSession(env, asJSON, cfgPath, cfg, config.Login{URL: server})
	if cfg.Replaces(server) {
		fmt.Fprintf(s.progress(), "This replaces your logins to %s.\n", cfg.Server)
	}
	return login(ctx, s, org)
}

// loginTarget reads login's arguments: the server --url names, if any, and the organization to sign in to. An
// organization's address, such as https://colette.usecadre.app, names the www server of its domain and the
// organization; a --org that names another is a usage error. A non-zero code means a usage error was printed.
func loginTarget(env Env, org string, args []string) (server, organization string, code int) {
	raw, hasURL, ok := loginURLArg(args)
	switch {
	case !ok:
		return "", "", usageError(env, "login")
	case org != "" && !shapedSlug(org):
		return "", "", failPick(env, badOrg("--org"))
	case !hasURL:
		return "", org, 0
	}
	serverURL, ok := parseServerURL(raw)
	if !ok {
		fmt.Fprintln(env.Stderr, msgBadURL)
		return "", "", 2
	}
	server, implied := organizationAddress(serverURL)
	switch {
	case implied == "":
		return server, org, 0
	case org != "" && org != implied:
		fmt.Fprintf(env.Stderr, "--org %s and --url %s name different organizations.\n", org, raw)
		return "", "", 2
	}
	return server, implied, 0
}

// loginURLArg reads no arguments, `--url <url>` or `--url=<url>`, and says whether a URL was given.
func loginURLArg(args []string) (raw string, hasURL, ok bool) {
	switch {
	case len(args) == 0:
		return "", false, true
	case len(args) == 2 && args[0] == "--url":
		return args[1], true, true
	case len(args) == 1 && strings.HasPrefix(args[0], "--url="):
		return strings.TrimPrefix(args[0], "--url="), true, true
	default:
		return "", false, false
	}
}

// organizationAddress reads address as an organization's: when its host has three labels or more and its first label
// is shaped like a slug and isn't www, it returns the www server of the rest of the host and the slug. A bare domain,
// two labels such as usecadre.app, names its own www server and no organization. Any other address is returned as
// given, naming no organization.
func organizationAddress(address string) (server, slug string) {
	u, err := url.Parse(address)
	if err != nil {
		return address, ""
	}
	host := strings.ToLower(u.Hostname())
	base, ok := baseDomain(host)
	first, _, _ := strings.Cut(host, ".")
	switch {
	case !ok || first == "www":
		return address, ""
	case !strings.Contains(base, "."):
		return u.Scheme + "://" + withPort("www."+host, u.Port()), ""
	case !shapedSlug(first):
		return address, ""
	}
	return u.Scheme + "://" + withPort("www."+base, u.Port()), first
}

// loginServerURL is the server login signs in on: the one --url gave, else the stored one, else www.usecadre.app.
func loginServerURL(cfg config.Config, given string) string {
	switch {
	case given != "":
		return given
	case cfg.Server != "":
		return cfg.Server
	}
	return defaultServer
}

// legacyDropped reports whether migrate's err says only that it dropped a stored single login whose key or address
// no longer works, which this login replaces.
func legacyDropped(err error, cfg config.Config) bool {
	var pick *pickError
	return errors.As(err, &pick) && cfg.Legacy == nil
}

// defaultPorts is the port each scheme --url accepts implies.
var defaultPorts = map[string]string{"http": "80", "https": "443"}

// parseServerURL accepts an absolute http(s) URL with a host, no credentials, query or fragment, and no path but
// "/". It returns it as scheme://host[:port], lower-cased and without its scheme's default port, so one server is
// always written the same way.
func parseServerURL(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", false
	}
	port, known := defaultPorts[u.Scheme] // url.Parse lower-cases the scheme
	ok := known && u.Host != "" && u.User == nil && u.RawQuery == "" && !u.ForceQuery && u.Fragment == "" &&
		(u.Path == "" || u.Path == "/")
	if !ok {
		return "", false
	}
	host := strings.TrimSuffix(strings.TrimSuffix(strings.ToLower(u.Host), ":"+port), ":")
	return u.Scheme + "://" + host, true
}

func login(ctx context.Context, s *session, org string) int {
	started, err := s.client.StartLogin(ctx, computerName(s.env), org)
	switch {
	case errors.Is(err, api.ErrOrganizationNotFound):
		fmt.Fprintf(s.env.Stderr, "No organization %s at %s.\n", org, s.baseURL)
		return 1
	case err != nil:
		return s.failAPI(err)
	}

	out := s.progress()
	fmt.Fprintf(out, "Opening %s in your browser.\n", printable(started.VerificationURI))
	fmt.Fprintf(out, "Check that the page shows this code: %s\n", printable(started.UserCode))
	s.openBrowser(started.VerificationURI)

	redeemed, err := pollForApproval(ctx, s, started)
	switch {
	case errors.Is(err, api.ErrExpired), errors.Is(err, api.ErrNotFound):
		fmt.Fprintln(s.env.Stderr, expiredLine(org))
		return 1
	case err != nil:
		return s.failAPI(err)
	}

	who, err := acceptedAnswer(s.baseURL, redeemed)
	if err != nil {
		return fail(s.env, err)
	}
	if err := saveLogin(s, config.Login{Organization: who.slug, URL: who.url, APIKey: redeemed.APIKey, Email: redeemed.Email}); err != nil {
		return fail(s.env, err)
	}
	return printSignedIn(s, who)
}

// expiredLine tells how to start again, with the same --org.
func expiredLine(org string) string {
	if org == "" {
		return "The code expired. Run cadre login again."
	}
	return fmt.Sprintf("The code expired. Run cadre login --org %s again.", org)
}

// acceptedAnswer is who redeem signed in, when it names an organization whose address is on server's domain.
func acceptedAnswer(server string, redeemed api.Redeemed) (signedIn, error) {
	organization := redeemed.Organization
	if organization == nil {
		return signedIn{}, fmt.Errorf("%s didn't say which organization this key is for. Nothing was saved.", server)
	}
	address, ok := acceptedURL(server, organization.Slug, organization.URL)
	if !ok {
		return signedIn{}, fmt.Errorf("%s answered an address outside %s: %s. Nothing was saved.", server, baseOf(server), printable(organization.URL))
	}
	return signedIn{email: redeemed.Email, url: address, slug: organization.Slug, name: organization.Name}, nil
}

// saveLogin adds l to the config as it is on disk now, so a login another cadre saved while this one waited stays.
func saveLogin(s *session, l config.Login) error {
	cfg, err := config.Load(s.cfgPath)
	if err != nil {
		return err
	}
	cfg.Put(s.baseURL, l)
	if err := config.Save(s.cfgPath, cfg); err != nil {
		return fmt.Errorf("could not save %s: %w", s.cfgPath, err)
	}
	return nil
}

// openBrowser opens uri only when it points at the server the CLI is talking to,
// so a hostile server cannot make the CLI launch file: or custom-scheme handlers.
// A failure to open is not an error: the URL is already printed for the user.
func (s *session) openBrowser(uri string) {
	if s.env.OpenBrowser == nil {
		return
	}
	if !sameServer(uri, s.baseURL) {
		fmt.Fprintf(s.env.Stderr, "Not opening an unexpected URL: %s\n", printable(uri))
		return
	}
	_ = s.env.OpenBrowser(uri)
}

// sameServer reports whether uri is https (or http when base is http), on base's host and port, without userinfo.
func sameServer(uri, base string) bool {
	u, err := url.Parse(uri)
	if err != nil {
		return false
	}
	b, err := url.Parse(base)
	if err != nil {
		return false
	}
	schemeOK := u.Scheme == "https" || (u.Scheme == "http" && b.Scheme == "http")
	return schemeOK && u.User == nil && u.Host != "" && u.Host == b.Host
}

// pollForApproval redeems the device code every interval until it is approved or gone.
// When the server rate limits it, it waits as long as the server asks, at least one
// interval, and goes on. Once expires_in seconds of waiting are spent it returns api.ErrExpired.
func pollForApproval(ctx context.Context, s *session, started api.Login) (api.Redeemed, error) {
	interval := time.Duration(started.Interval) * time.Second
	if interval <= 0 {
		interval = defaultPollInterval
	}
	remaining := time.Duration(started.ExpiresIn) * time.Second

	for wait := interval; wait <= remaining; {
		s.env.Sleep(wait)
		remaining -= wait

		redeemed, err := s.client.RedeemLogin(ctx, started.DeviceCode)
		var limited *api.RateLimitedError
		switch {
		case errors.Is(err, api.ErrPending):
			wait = interval
		case errors.As(err, &limited):
			wait = max(limited.RetryAfter, interval)
			fmt.Fprintf(s.progress(), "Too many requests from this address. Checking again in %s.\n", wait)
		default:
			return redeemed, err
		}
	}
	return api.Redeemed{}, api.ErrExpired
}

// computerName is this computer's hostname without macOS's .local, or empty when it can't be read.
func computerName(env Env) string {
	if env.Hostname == nil {
		return ""
	}
	name, err := env.Hostname()
	if err != nil {
		return ""
	}
	return strings.TrimSuffix(name, ".local")
}
