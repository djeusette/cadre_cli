package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"

	"github.com/djeusette/cadre_cli/internal/api"
	"github.com/djeusette/cadre_cli/internal/config"
)

// session is what a command needs once the config is loaded and a login picked.
type session struct {
	env     Env
	asJSON  bool
	cfgPath string
	cfg     config.Config
	login   config.Login
	baseURL string
	client  *api.Client
}

type command func(ctx context.Context, s *session, args []string) int

// runCommand checks the argument count of the named command, loads the config, picks the login that org names or
// the resolver finds, and runs cmd against that login's address with its key.
func runCommand(env Env, asJSON bool, org, name string, args []string, wantArgs int, cmd command) int {
	if len(args) != wantArgs {
		return usageError(env, name)
	}
	cfgPath, cfg, err := loadConfig(env)
	if err != nil {
		return fail(env, err)
	}

	ctx := context.Background()
	login, from, err := resolve(ctx, env, &cfg, cfgPath, org)
	if err != nil {
		return failPick(env, err)
	}
	if len(cfg.Logins) > 1 {
		announce(ctx, env, login, from)
	}
	return cmd(ctx, newSession(env, asJSON, cfgPath, cfg, login), args)
}

// announce says on stderr which login a command uses when --org didn't name it and it isn't the only one.
func announce(ctx context.Context, env Env, login config.Login, from source) {
	switch from {
	case fromEnv:
		fmt.Fprintf(env.Stderr, "Using %s (CADRE_ORG).\n", login.Organization)
	case fromRepo:
		repo, _ := checkoutRepository(ctx)
		fmt.Fprintf(env.Stderr, "Using %s: it follows %s.\n", login.Organization, repo)
	}
}

func loadConfig(env Env) (string, config.Config, error) {
	cfgPath, err := config.Path(env.Getenv)
	if err != nil {
		return "", config.Config{}, err
	}
	cfg, err := config.Load(cfgPath)
	return cfgPath, cfg, err
}

// newSession talks to login's address with login's key, and to no other address.
func newSession(env Env, asJSON bool, cfgPath string, cfg config.Config, login config.Login) *session {
	return &session{
		env:     env,
		asJSON:  asJSON,
		cfgPath: cfgPath,
		cfg:     cfg,
		login:   login,
		baseURL: strings.TrimRight(login.URL, "/"),
		client:  loginClient(env, login),
	}
}

// loginClient talks to login's address with login's key, and to no other address.
func loginClient(env Env, login config.Login) *api.Client {
	return &api.Client{
		BaseURL:   strings.TrimRight(login.URL, "/"),
		APIKey:    login.APIKey,
		UserAgent: "cadre-cli/" + env.Version,
		HTTP:      env.HTTP,
	}
}

// failPick prints why no login was picked and returns 2 for a wrong call, else 1.
func failPick(env Env, err error) int {
	fmt.Fprintln(env.Stderr, err)
	var pick *pickError
	if errors.As(err, &pick) && pick.usage {
		return 2
	}
	return 1
}

// progress is where status lines go: stdout, or stderr when stdout carries JSON.
func (s *session) progress() io.Writer {
	if s.asJSON {
		return s.env.Stderr
	}
	return s.env.Stdout
}

// failAPI prints a failed API call to stderr and returns exit code 1.
func (s *session) failAPI(err error) int {
	var verr *api.ValidationError
	var limited *api.RateLimitedError
	switch {
	case errors.Is(err, api.ErrUnauthorized):
		fmt.Fprintln(s.env.Stderr, keyRefused(s.login.Organization))
	case errors.As(err, &limited):
		fmt.Fprintf(s.env.Stderr, "Too many requests to %s from this address. %s\n", s.baseURL, tryAgain(limited.RetryAfter))
	case errors.As(err, &verr):
		for _, fe := range verr.Errors {
			fmt.Fprintf(s.env.Stderr, "%s: %s\n", fe.Path, fe.Message)
		}
	default:
		fmt.Fprintf(s.env.Stderr, "Could not complete the request to %s: %s\n", s.baseURL, printable(err.Error()))
	}
	return 1
}

// printable is text without control or format characters, such as an escape sequence's ESC or a bidi override, so
// text a server sent can't drive the terminal or reorder what it shows.
func printable(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, text)
}

// tryAgain says when to retry, or only that it can be retried when the server did not say.
func tryAgain(after time.Duration) string {
	if after <= 0 {
		return "Try again later."
	}
	return fmt.Sprintf("Try again in %s.", after)
}

func fail(env Env, err error) int {
	fmt.Fprintln(env.Stderr, err)
	return 1
}
