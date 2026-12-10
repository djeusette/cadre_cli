package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
)

// signedIn is who a login is: the email, and the organization's slug, name and address.
type signedIn struct {
	email, url, slug, name string
}

// signedInJSON is what login --json and whoami --json print.
type signedInJSON struct {
	Email        string           `json:"email"`
	URL          string           `json:"url"`
	Organization organizationJSON `json:"organization"`
}

type organizationJSON struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
}

// whoami says who the picked login is, naming its organization as the server does, or by its stored slug when the
// server names none.
func whoami(ctx context.Context, s *session, _ []string) int {
	me, err := s.client.Me(ctx)
	if err != nil {
		return s.failAPI(err)
	}
	who := signedIn{email: me.Email, url: s.baseURL, slug: s.login.Organization, name: s.login.Organization}
	if me.Organization != nil {
		who.slug, who.name = me.Organization.Slug, me.Organization.Name
	}
	return printSignedIn(s, who)
}

// printSignedIn says who is signed in, naming an organization the server gave no name by its slug.
func printSignedIn(s *session, who signedIn) int {
	if who.name == "" {
		who.name = who.slug
	}
	if s.asJSON {
		return printJSON(s, signedInJSON{Email: who.email, URL: who.url, Organization: organizationJSON{Slug: who.slug, Name: who.name}})
	}
	fmt.Fprintf(s.env.Stdout, "Signed in to %s (%s) as %s.\n", printable(who.name), hostOf(who.url), printable(who.email))
	return 0
}

// hostOf is address's host and port, or address itself when it can't be read.
func hostOf(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return address
	}
	return u.Host
}

func printJSON(s *session, v any) int {
	data, err := json.Marshal(v)
	if err != nil {
		return fail(s.env, err)
	}
	fmt.Fprintln(s.env.Stdout, string(data))
	return 0
}
