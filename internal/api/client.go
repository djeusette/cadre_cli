// Package api is the client for Cadre's JSON API.
package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

var (
	// ErrPending means the login has not been approved yet.
	ErrPending = errors.New("login is pending")
	// ErrExpired means the login code expired or was already redeemed.
	ErrExpired = errors.New("login code expired")
	// ErrNotFound means the server does not know the login code.
	ErrNotFound = errors.New("login code not found")
	// ErrOrganizationNotFound means the server has no organization with the slug a login named.
	ErrOrganizationNotFound = errors.New("organization not found")
	// ErrUnauthorized means the API key is missing, expired or revoked.
	ErrUnauthorized = errors.New("unauthorized")
	// ErrMilestoneNotFound means no project has the slug, or it has no milestone with the number.
	ErrMilestoneNotFound = errors.New("milestone not found")
	// ErrSpecChanged means a push named a base that is no longer the newest version of the spec.
	ErrSpecChanged = errors.New("spec changed since the base version")
	// ErrProjectNotFound means no project has the slug.
	ErrProjectNotFound = errors.New("project not found")
	// ErrProjectArchived means an update named a project that is archived.
	ErrProjectArchived = errors.New("project is archived")
	// ErrPullRequestNotFound means GitHub has no pull request at the URL a link named.
	ErrPullRequestNotFound = errors.New("pull request not found")
	// ErrGitHubNotConnected means the server has no GitHub App set up yet.
	ErrGitHubNotConnected = errors.New("github is not connected")
	// ErrGitHubUnreachable means the server could not reach GitHub.
	ErrGitHubUnreachable = errors.New("github is unreachable")
	// ErrRepositoryNotFound means the server has no such repo.
	ErrRepositoryNotFound = errors.New("repository not found")
	// ErrTargetNotFound means the repo has no target on that platform.
	ErrTargetNotFound = errors.New("target not found")
	// ErrPlatformNotConnected means the server has no access to the platform yet.
	ErrPlatformNotConnected = errors.New("platform is not connected")
	// ErrPlatformUnreachable means the server could not reach the platform.
	ErrPlatformUnreachable = errors.New("platform is unreachable")
	// ErrPlatformNotFound means the server has no such platform.
	ErrPlatformNotFound = errors.New("platform not found")
	// ErrTokenRefused means the platform refused the token an account was added with.
	ErrTokenRefused = errors.New("token refused")
	// ErrOrgNotFound means the platform has no org the token can read under that name.
	ErrOrgNotFound = errors.New("org not found")
	// ErrAccountNotFound means the platform has no such account.
	ErrAccountNotFound = errors.New("account not found")
)

// AccountInUseError is the server's 409 for removing an account that targets still read. Repos names them.
type AccountInUseError struct{ Repos []string }

func (e *AccountInUseError) Error() string {
	return "account is in use by " + strings.Join(e.Repos, ", ")
}

// ForbiddenError is the server's 403 for a change only an owner of the organization may make. Message is the
// server's own words, naming the organization; an answer without one reads as a general sentence.
type ForbiddenError struct{ Message string }

func (e *ForbiddenError) Error() string {
	if e.Message == "" {
		return "only an owner of the organization can do this"
	}
	return e.Message
}

// ProjectChangedError is the server's 409 for an update of a project that changed since it was pulled.
// Version is the project's current version.
type ProjectChangedError struct{ Version int }

func (e *ProjectChangedError) Error() string {
	return fmt.Sprintf("project changed since you pulled it; it is now at version %d", e.Version)
}

// StatusError is an HTTP status the API contract does not define for the call.
type StatusError struct{ Status int }

func (e *StatusError) Error() string {
	return fmt.Sprintf("the server answered with an unexpected status %d", e.Status)
}

// RateLimitedError is the server's 429: this address sent too many requests.
// RetryAfter is how long the server asks to wait, or zero when it did not say.
type RateLimitedError struct{ RetryAfter time.Duration }

func (e *RateLimitedError) Error() string {
	if e.RetryAfter <= 0 {
		return "too many requests"
	}
	return fmt.Sprintf("too many requests; retry after %s", e.RetryAfter)
}

// FieldError is one rejected field of a request.
type FieldError struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

// ValidationError is the server's 422 answer.
type ValidationError struct {
	Errors []FieldError `json:"errors"`
}

func (e *ValidationError) Error() string {
	lines := make([]string, len(e.Errors))
	for i, fe := range e.Errors {
		lines[i] = fe.Path + ": " + fe.Message
	}
	return strings.Join(lines, "\n")
}

// Login is a started device login.
type Login struct {
	UserCode        string `json:"user_code"`
	DeviceCode      string `json:"device_code"`
	VerificationURI string `json:"verification_uri"`
	ExpiresIn       int    `json:"expires_in"`
	Interval        int    `json:"interval"`
}

// Organization is the organization a key is in, and its address.
type Organization struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
	URL  string `json:"url"`
}

// Redeemed is an approved login. Organization is nil when the server names none.
type Redeemed struct {
	APIKey       string        `json:"api_key"`
	Email        string        `json:"email"`
	ExpiresAt    string        `json:"expires_at"`
	Organization *Organization `json:"organization"`
}

// Me is the signed-in user. Organization is nil when the server names none.
type Me struct {
	Email        string        `json:"email"`
	Organization *Organization `json:"organization"`
}

// Created is a registered project. Raw holds the response body as received.
type Created struct {
	Slug       string `json:"slug"`
	Milestones int    `json:"milestones"`
	URL        string `json:"url"`
	Raw        []byte `json:"-"`
}

// Pushed is a stored spec. Raw holds the response body as received.
type Pushed struct {
	Slug      string `json:"slug"`
	Milestone int    `json:"milestone"`
	URL       string `json:"url"`
	Raw       []byte `json:"-"`
}

// Pulled is a milestone's newest spec version. Spec, Version, UpdatedBy and UpdatedAt are nil when the
// milestone has no spec. Raw holds the response body as received.
type Pulled struct {
	Slug      string  `json:"slug"`
	Milestone int     `json:"milestone"`
	URL       string  `json:"url"`
	Spec      *string `json:"spec"`
	Version   *string `json:"version"`
	UpdatedBy *string `json:"updated_by"`
	UpdatedAt *string `json:"updated_at"`
	Raw       []byte  `json:"-"`
}

// FileMilestone is a milestone as the project file lists it. Field order is the file's key order.
type FileMilestone struct {
	Number    int      `json:"number"`
	Title     string   `json:"title"`
	Repos     []string `json:"repos"`
	DesignURL *string  `json:"design_url"`
}

// ProjectFile is the file `project pull` writes and `project update` reads. Field order is the file's key order.
type ProjectFile struct {
	Slug       string          `json:"slug"`
	Name       string          `json:"name"`
	EndGoal    string          `json:"end_goal"`
	HomeRepo   string          `json:"home_repo"`
	CanvasURL  *string         `json:"canvas_url"`
	Version    int             `json:"version"`
	Milestones []FileMilestone `json:"milestones"`
}

// PulledProject is a project as the server has it. Raw holds the response body as received.
type PulledProject struct {
	File     ProjectFile
	Archived bool
	URL      string
	Raw      []byte
}

// UpdatedProject is an updated project. Raw holds the response body as received.
type UpdatedProject struct {
	Slug    string `json:"slug"`
	Version int    `json:"version"`
	URL     string `json:"url"`
	Raw     []byte `json:"-"`
}

// ArchivedProject is a project after archive or unarchive. Raw holds the response body as received.
type ArchivedProject struct {
	Slug     string `json:"slug"`
	Archived bool   `json:"archived"`
	URL      string `json:"url"`
	Raw      []byte `json:"-"`
}

// Linked is a pull request after a link or an unlink. Milestone and ProjectURL are nil once it is unlinked.
// App is nil when the pull request names no app.
// Raw holds the response body as received.
type Linked struct {
	Repo       string  `json:"repo"`
	Number     int     `json:"number"`
	URL        string  `json:"url"`
	Milestone  *string `json:"milestone"`
	App        *string `json:"app"`
	ProjectURL *string `json:"project_url"`
	Raw        []byte  `json:"-"`
}

const (
	maxResponseBytes = 1 << 20
	maxRetryAfter    = 24 * time.Hour
)

// Timeouts of the client's own http.Client. They are variables so tests can shorten them.
var (
	defaultTimeout = 15 * time.Second
	// setTargetTimeout is longer because cadre may be waking from zero, and a Vercel app set with no status URL has
	// the server read the project's domains and call one, which it gives up on after 10 seconds. Timing out sooner
	// would report a failure for a set cadre may have saved.
	setTargetTimeout = 30 * time.Second
)

// Client talks to one Cadre server. APIKey may be empty for the login calls.
type Client struct {
	BaseURL   string
	APIKey    string
	UserAgent string
	HTTP      *http.Client
}

// StartLogin begins a device login. name, this computer's, is what the server names the API key after; organization
// is the slug of the organization the login is for. Each is sent only when it isn't empty; with neither there is no
// body, as older CLIs sent. It returns ErrOrganizationNotFound when the server has no such organization.
func (c *Client) StartLogin(ctx context.Context, name, organization string) (Login, error) {
	var login Login
	payload, err := loginBody(name, organization)
	if err != nil {
		return login, err
	}
	status, body, err := c.do(ctx, http.MethodPost, "/api/cli/logins", payload)
	if err != nil {
		return login, err
	}
	if status != http.StatusCreated {
		return login, startLoginError(status, body)
	}
	return login, c.decode(status, body, &login)
}

func loginBody(name, organization string) ([]byte, error) {
	fields := map[string]string{}
	if name != "" {
		fields["name"] = name
	}
	if organization != "" {
		fields["organization"] = organization
	}
	if len(fields) == 0 {
		return nil, nil
	}
	return json.Marshal(fields)
}

// startLoginError tells a 404 for an unknown organization from any other status.
func startLoginError(status int, body []byte) error {
	var answer struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(body, &answer)
	if status == http.StatusNotFound && answer.Error == "organization_not_found" {
		return ErrOrganizationNotFound
	}
	return &StatusError{Status: status}
}

// RedeemLogin exchanges an approved device code for an API key.
// It returns ErrPending, ErrExpired or ErrNotFound while there is no key to give.
func (c *Client) RedeemLogin(ctx context.Context, deviceCode string) (Redeemed, error) {
	var redeemed Redeemed
	payload, err := json.Marshal(map[string]string{"device_code": deviceCode})
	if err != nil {
		return redeemed, err
	}
	status, body, err := c.do(ctx, http.MethodPost, "/api/cli/logins/redeem", payload)
	if err != nil {
		return redeemed, err
	}
	switch status {
	case http.StatusOK:
		if err := c.decode(status, body, &redeemed); err != nil {
			return Redeemed{}, err
		}
		if redeemed.APIKey == "" || redeemed.Email == "" {
			return Redeemed{}, c.unexpected(status, errors.New("the answer has no api_key or email"))
		}
		return redeemed, nil
	case http.StatusAccepted:
		return redeemed, ErrPending
	case http.StatusGone:
		return redeemed, ErrExpired
	case http.StatusNotFound:
		return redeemed, ErrNotFound
	default:
		return redeemed, &StatusError{Status: status}
	}
}

// Me returns the user the API key belongs to, or ErrUnauthorized.
func (c *Client) Me(ctx context.Context) (Me, error) {
	var me Me
	status, body, err := c.do(ctx, http.MethodGet, "/api/me", nil)
	if err != nil {
		return me, err
	}
	switch status {
	case http.StatusOK:
		return me, c.decode(status, body, &me)
	case http.StatusUnauthorized:
		return me, ErrUnauthorized
	default:
		return me, &StatusError{Status: status}
	}
}

// CreateProject posts body unchanged to the projects endpoint.
// It returns ErrUnauthorized or a *ValidationError when the server refuses it.
func (c *Client) CreateProject(ctx context.Context, body []byte) (Created, error) {
	var created Created
	status, resp, err := c.do(ctx, http.MethodPost, "/api/projects", body)
	if err != nil {
		return created, err
	}
	switch status {
	case http.StatusCreated:
		created.Raw = resp
		return created, c.decode(status, resp, &created)
	case http.StatusUnauthorized:
		return created, ErrUnauthorized
	case http.StatusUnprocessableEntity:
		return created, validationError(status, resp)
	default:
		return created, &StatusError{Status: status}
	}
}

// PushSpec stores spec, unchanged, as the newest version of the spec of milestone number in the project slug.
// A non-empty base is the version the spec was edited from: the server refuses the push with ErrSpecChanged
// when it is no longer the newest. It returns ErrMilestoneNotFound, ErrUnauthorized or a *ValidationError
// when the server refuses it.
func (c *Client) PushSpec(ctx context.Context, slug string, number int, spec, base string) (Pushed, error) {
	var pushed Pushed
	payload, err := json.Marshal(pushBody(spec, base))
	if err != nil {
		return pushed, err
	}
	status, resp, err := c.do(ctx, http.MethodPut, specPath(slug, number), payload)
	if err != nil {
		return pushed, err
	}
	switch status {
	case http.StatusOK:
		pushed.Raw = resp
		return pushed, c.decode(status, resp, &pushed)
	case http.StatusUnauthorized:
		return pushed, ErrUnauthorized
	case http.StatusNotFound:
		return pushed, ErrMilestoneNotFound
	case http.StatusConflict:
		return pushed, ErrSpecChanged
	case http.StatusUnprocessableEntity:
		return pushed, validationError(status, resp)
	default:
		return pushed, &StatusError{Status: status}
	}
}

// PullSpec returns the newest version of the spec of milestone number in the project slug.
// It returns ErrMilestoneNotFound or ErrUnauthorized when the server refuses it.
func (c *Client) PullSpec(ctx context.Context, slug string, number int) (Pulled, error) {
	var pulled Pulled
	status, resp, err := c.do(ctx, http.MethodGet, specPath(slug, number), nil)
	if err != nil {
		return pulled, err
	}
	switch status {
	case http.StatusOK:
		pulled.Raw = resp
		return pulled, c.decode(status, resp, &pulled)
	case http.StatusUnauthorized:
		return pulled, ErrUnauthorized
	case http.StatusNotFound:
		return pulled, ErrMilestoneNotFound
	default:
		return pulled, &StatusError{Status: status}
	}
}

// PullProject returns the project slug as the file `project update` takes.
// It returns ErrProjectNotFound or ErrUnauthorized when the server refuses it.
func (c *Client) PullProject(ctx context.Context, slug string) (PulledProject, error) {
	var pulled PulledProject
	status, resp, err := c.do(ctx, http.MethodGet, projectPath(slug, ""), nil)
	if err != nil {
		return pulled, err
	}
	if status != http.StatusOK {
		return pulled, projectStatusError(status, resp)
	}
	var meta struct {
		Archived bool   `json:"archived"`
		URL      string `json:"url"`
	}
	if err := c.decode(status, resp, &pulled.File); err != nil {
		return PulledProject{}, err
	}
	if err := c.decode(status, resp, &meta); err != nil {
		return PulledProject{}, err
	}
	pulled.Archived, pulled.URL, pulled.Raw = meta.Archived, meta.URL, resp
	return pulled, nil
}

// UpdateProject puts body, unchanged, to the project slug. It returns ErrProjectNotFound, ErrUnauthorized,
// ErrProjectArchived, a *ProjectChangedError or a *ValidationError when the server refuses it.
func (c *Client) UpdateProject(ctx context.Context, slug string, body []byte) (UpdatedProject, error) {
	var updated UpdatedProject
	status, resp, err := c.do(ctx, http.MethodPut, projectPath(slug, ""), body)
	if err != nil {
		return updated, err
	}
	if status != http.StatusOK {
		return updated, projectStatusError(status, resp)
	}
	updated.Raw = resp
	return updated, c.decode(status, resp, &updated)
}

// ArchiveProject archives the project slug.
func (c *Client) ArchiveProject(ctx context.Context, slug string) (ArchivedProject, error) {
	return c.setArchived(ctx, slug, "/archive")
}

// UnarchiveProject brings the project slug back.
func (c *Client) UnarchiveProject(ctx context.Context, slug string) (ArchivedProject, error) {
	return c.setArchived(ctx, slug, "/unarchive")
}

func (c *Client) setArchived(ctx context.Context, slug, action string) (ArchivedProject, error) {
	var archived ArchivedProject
	status, resp, err := c.do(ctx, http.MethodPost, projectPath(slug, action), nil)
	if err != nil {
		return archived, err
	}
	if status != http.StatusOK {
		return archived, projectStatusError(status, resp)
	}
	archived.Raw = resp
	return archived, c.decode(status, resp, &archived)
}

// LinkPullRequest links the pull request at prURL to milestone, written <project>/<n>, or unlinks it when milestone
// is nil. A non-empty app names the step of the milestone's repo the pull request is for. The server reads the pull
// request from GitHub first. It returns ErrMilestoneNotFound, ErrPullRequestNotFound, ErrGitHubNotConnected,
// ErrGitHubUnreachable, ErrUnauthorized or a *ValidationError when the server refuses it.
func (c *Client) LinkPullRequest(ctx context.Context, prURL string, milestone *string, app string) (Linked, error) {
	var linked Linked
	payload, err := json.Marshal(linkBody{URL: prURL, Milestone: milestone, App: app})
	if err != nil {
		return linked, err
	}
	status, resp, err := c.do(ctx, http.MethodPost, "/api/pull-requests/link", payload)
	if err != nil {
		return linked, err
	}
	switch status {
	case http.StatusOK:
		linked.Raw = resp
		return linked, c.decode(status, resp, &linked)
	case http.StatusUnauthorized:
		return linked, ErrUnauthorized
	case http.StatusNotFound:
		return linked, linkNotFound(status, resp)
	case http.StatusServiceUnavailable:
		return linked, ErrGitHubNotConnected
	case http.StatusBadGateway:
		return linked, ErrGitHubUnreachable
	case http.StatusUnprocessableEntity:
		return linked, validationError(status, resp)
	default:
		return linked, &StatusError{Status: status}
	}
}

// linkBody is a link call's JSON body. A nil Milestone is sent as null, which unlinks; an empty App is left out.
type linkBody struct {
	URL       string  `json:"url"`
	Milestone *string `json:"milestone"`
	App       string  `json:"app,omitempty"`
}

// linkNotFound tells a missing milestone from a pull request GitHub does not have.
func linkNotFound(status int, body []byte) error {
	var answer struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(body, &answer)
	switch answer.Error {
	case "milestone_not_found":
		return ErrMilestoneNotFound
	case "pull_request_not_found":
		return ErrPullRequestNotFound
	}
	return &StatusError{Status: status}
}

// LinkedCheckout is a repo's checkout after a link: the repo's name in cadre and the folder it is checked out in.
// Raw holds the response body as received.
type LinkedCheckout struct {
	Repository string `json:"repository"`
	Path       string `json:"path"`
	Raw        []byte `json:"-"`
}

// LinkCheckout tells the server that the repo named githubFullName, written <owner>/<name>, is checked out at path, an
// absolute folder. It returns ErrRepositoryNotFound, ErrUnauthorized or a *ValidationError when the server refuses it.
func (c *Client) LinkCheckout(ctx context.Context, githubFullName, path string) (LinkedCheckout, error) {
	var linked LinkedCheckout
	payload, err := json.Marshal(checkoutBody{GitHubFullName: githubFullName, Path: path})
	if err != nil {
		return linked, err
	}
	status, resp, err := c.do(ctx, http.MethodPut, "/api/local-checkouts", payload)
	if err != nil {
		return linked, err
	}
	if status != http.StatusOK {
		return linked, repositoryStatusError(status, resp)
	}
	linked.Raw = resp
	return linked, c.decode(status, resp, &linked)
}

// checkoutBody is a link checkout call's JSON body.
type checkoutBody struct {
	GitHubFullName string `json:"github_full_name"`
	Path           string `json:"path"`
}

// Repository is a repo with its deploy targets. App is the Cadre name of the app that the name asked for with
// ShowRepository's app argument finds, empty when none or several do, and when the server is older than that answer.
// Raw holds the response body as received.
type Repository struct {
	Name           string   `json:"name"`
	GitHubFullName string   `json:"github_full_name"`
	Targets        []Target `json:"targets"`
	App            string   `json:"app"`
	Raw            []byte   `json:"-"`
}

// Target is a repo's deploy target on one platform. Repo is empty in a Repository's targets.
// Tracked is whether cadre can read that platform's deploys. Raw holds the response body as received.
type Target struct {
	Repo     string         `json:"repo"`
	Platform string         `json:"platform"`
	Name     string         `json:"name"` // the app's name, unique in its repo; a cadre older than increment 23 may answer null on Fly
	Settings map[string]any `json:"settings"`
	Tracked  bool           `json:"tracked"`
	Account  *string        `json:"account"` // the platform account that reads it, or nil
	// LastDeploy is the latest deploy cadre saw, or nil when it saw none (or the server predates deploys).
	LastDeploy *LastDeploy `json:"last_deploy"`
	// StatusURL is the URL cadre checks to tell whether the app is live, or empty. Live is "live", "not_live",
	// "not_checked" or empty when the target has no live state. NotLiveSince is set while Live is "not_live".
	StatusURL string `json:"status_url"`
	// StatusURLNote says why a default that was asked for kept no status URL, as the answer to a PUT does; it is empty
	// otherwise.
	StatusURLNote string     `json:"status_url_note"`
	Live          string     `json:"live"`
	NotLiveSince  *time.Time `json:"not_live_since"`
	// Stores are a mobile app's stores, each with the build that is public there; empty on other platforms.
	Stores []TargetStore `json:"stores"`
	// FormerNames are the names it had before it was renamed; empty when never, or on an older server.
	FormerNames []string `json:"former_names"`
	Raw         []byte   `json:"-"`
}

// TargetStore is one store a mobile app is sold on. PublicBuild is nil until cadre has seen a build there.
type TargetStore struct {
	Store       string      `json:"store"` // app_store or google_play
	Label       string      `json:"label"`
	App         string      `json:"app"`     // the app's id in that store
	Account     string      `json:"account"` // the key or service account that reads it
	PublicBuild *StoreBuild `json:"public_build"`
}

// StoreBuild is a build that is public in a store. Version is nil when the store gave none. Commit is nil when no
// prod tag names the build, and when the server is older than the tags (it sends no key).
type StoreBuild struct {
	Version     *string   `json:"version"`
	BuildNumber int       `json:"build_number"`
	Since       time.Time `json:"since"`
	Commit      *string   `json:"commit"`
}

// LastDeploy is a target's latest deploy. Commit is nil when cadre could not tie the deploy to a commit.
type LastDeploy struct {
	Commit     *string   `json:"commit"`
	DeployedAt time.Time `json:"deployed_at"`
}

// Unset is a removed deploy target. Raw holds the response body as received.
type Unset struct {
	Repo     string `json:"repo"`
	Platform string `json:"platform"`
	Raw      []byte `json:"-"`
}

// RenamedApp is an app after its rename: its new Name and the FormerNames that still find it. Raw holds the response
// body as received.
type RenamedApp struct {
	Repo        string   `json:"repo"`
	Platform    string   `json:"platform"`
	Name        string   `json:"name"`
	FormerNames []string `json:"former_names"`
	Raw         []byte   `json:"-"`
}

// ShowRepository returns the repo and its deploy targets, and, when app is not empty, the app that name finds in
// Repository.App. It returns ErrRepositoryNotFound or ErrUnauthorized when the server refuses it.
func (c *Client) ShowRepository(ctx context.Context, repo, app string) (Repository, error) {
	var shown Repository
	path := repositoryPath(repo, "")
	if app != "" {
		path += "?app=" + url.QueryEscape(app)
	}
	status, resp, err := c.do(ctx, http.MethodGet, path, nil)
	if err != nil {
		return shown, err
	}
	if status != http.StatusOK {
		return shown, repositoryStatusError(status, resp)
	}
	shown.Raw = resp
	return shown, c.decode(status, resp, &shown)
}

// RepositoryRef is a repository an organization follows, as GET /api/repositories lists it.
type RepositoryRef struct {
	FullName string `json:"full_name"`
}

// RepositoriesByFullName lists the organization's repositories whose "owner/name" is fullName: one when it follows
// the repo, none when it doesn't. It returns ErrUnauthorized when the server refuses the key.
func (c *Client) RepositoriesByFullName(ctx context.Context, fullName string) ([]RepositoryRef, error) {
	status, body, err := c.do(ctx, http.MethodGet, "/api/repositories?full_name="+url.QueryEscape(fullName), nil)
	if err != nil {
		return nil, err
	}
	switch status {
	case http.StatusOK:
		var listed struct {
			Repositories []RepositoryRef `json:"repositories"`
		}
		err := c.decode(status, body, &listed)
		return listed.Repositories, err
	case http.StatusUnauthorized:
		return nil, ErrUnauthorized
	default:
		return nil, &StatusError{Status: status}
	}
}

// Status is what GET /api/status answers: what can deploy now, the names of the apps with nothing to ship or that
// cadre does not track, and where each active project stands. Raw holds the response body as received.
type Status struct {
	CanDeploy     []QueueCard  `json:"can_deploy"`
	NothingToShip []string     `json:"nothing_to_ship"`
	NotTracked    []string     `json:"not_tracked"`
	Projects      []ProjectRow `json:"projects"`
	Raw           []byte       `json:"-"`
}

// QueueCard is an app, or a repo, with pull requests to ship. LastDeployedAt is nil before a first deploy.
type QueueCard struct {
	Name           string     `json:"name"`
	Ships          []Ship     `json:"ships"`
	Unblocks       []PullRef  `json:"unblocks"`
	LastDeployedAt *time.Time `json:"last_deployed_at"`
}

// Ship is a pull request a deploy ships. Project, Slug and Milestone are nil when no milestone links it.
type Ship struct {
	Number    int      `json:"number"`
	URL       string   `json:"url"`
	Project   *string  `json:"project"`
	Slug      *string  `json:"slug"`
	Milestone *string  `json:"milestone"` // the milestone's number over the project's highest, as 2/4
	Held      bool     `json:"held"`
	BlockedBy *PullRef `json:"blocked_by"`
}

// PullRef names the app or repo of a pull request, and its number, which is nil when that step has none yet.
type PullRef struct {
	Name   string `json:"name"`
	Number *int   `json:"number"`
}

// ProjectRow is an active project as `cadre status` lists it. Current and NextStep are nil when there is none.
type ProjectRow struct {
	Slug     string          `json:"slug"`
	Name     string          `json:"name"`
	Deployed int             `json:"deployed"`
	Total    int             `json:"total"`
	Current  *MilestoneState `json:"current"`
	NextStep *NextStep       `json:"next_step"`
	Design   *Design         `json:"design"`
}

// MilestoneState is a milestone's number, title and state, with the label the Overview shows for it.
type MilestoneState struct {
	Number     int    `json:"number"`
	Title      string `json:"title"`
	State      string `json:"state"`
	StateLabel string `json:"state_label"`
}

// NextStep is the sentence the Overview shows for what to do next. Each pull request it names is written #n in Text
// and Meta, and listed once in PullRequests.
type NextStep struct {
	Text         string     `json:"text"`
	Meta         string     `json:"meta"`
	PullRequests []PullLink `json:"pull_requests"`
}

// Design is where a project's design stands: State is pending while it waits for Required approvals of its current
// design, validated once it has them, and none otherwise. A server that doesn't report it leaves the field nil.
type Design struct {
	State      string  `json:"state"`
	Approvals  int     `json:"approvals"`
	Required   int     `json:"required"`
	CanvasURL  *string `json:"canvas_url"`
	ProjectURL string  `json:"project_url"`
}

// PullLink is a pull request a next step names.
type PullLink struct {
	Number int    `json:"number"`
	URL    string `json:"url"`
}

// ProjectStatus is what GET /api/projects/<slug>/status answers. Group is active, finished or archived. NextStep is
// nil unless the project is active. Raw holds the response body as received.
type ProjectStatus struct {
	Slug       string            `json:"slug"`
	Name       string            `json:"name"`
	Group      string            `json:"group"`
	Deployed   int               `json:"deployed"`
	Total      int               `json:"total"`
	NextStep   *NextStep         `json:"next_step"`
	Design     *Design           `json:"design"`
	Milestones []MilestoneStatus `json:"milestones"`
	Raw        []byte            `json:"-"`
}

// MilestoneStatus is a milestone with its steps in deploy order. NextStep is nil once the milestone is done.
type MilestoneStatus struct {
	MilestoneState
	Current  bool         `json:"current"` // the first milestone not done
	Steps    []StepStatus `json:"steps"`
	NextStep *NextStep    `json:"next_step"`
}

// StepStatus is a deploy step: a repo, or one app of it (nil App for the whole repo), and the pull requests on it.
type StepStatus struct {
	Repo         string     `json:"repo"`
	App          *string    `json:"app"`
	PullRequests []StepPull `json:"pull_requests"`
}

// StepPull is a pull request as it reads on a step: Status is deployed, merged or the like, and StatusLabel its words.
type StepPull struct {
	Number      int    `json:"number"`
	URL         string `json:"url"`
	Title       string `json:"title"`
	Status      string `json:"status"`
	StatusLabel string `json:"status_label"`
}

// Status returns what can deploy now and where each active project stands. It returns ErrUnauthorized when the
// server refuses the key. Any other non-200 answer, a 404 included, is a *StatusError: the route is not there, so
// the server is older than the command or BaseURL is wrong.
func (c *Client) Status(ctx context.Context) (Status, error) {
	var shown Status
	status, resp, err := c.do(ctx, http.MethodGet, "/api/status", nil)
	if err != nil {
		return shown, err
	}
	if status == http.StatusUnauthorized {
		return shown, ErrUnauthorized
	}
	if status != http.StatusOK {
		return shown, &StatusError{Status: status}
	}
	shown.Raw = resp
	return shown, c.decode(status, resp, &shown)
}

// ProjectStatus returns one project's milestones step by step. It returns ErrProjectNotFound for a slug no project
// has, and ErrUnauthorized when the server refuses the key.
func (c *Client) ProjectStatus(ctx context.Context, slug string) (ProjectStatus, error) {
	var shown ProjectStatus
	status, resp, err := c.do(ctx, http.MethodGet, projectPath(slug, "/status"), nil)
	if err != nil {
		return shown, err
	}
	if status != http.StatusOK {
		return shown, projectStatusError(status, resp)
	}
	shown.Raw = resp
	return shown, c.decode(status, resp, &shown)
}

// BeforeDeployingItem is an open item of a pull request a deploy would ship.
type BeforeDeployingItem struct {
	Number int    `json:"number"`
	URL    string `json:"url"`
	Text   string `json:"text"`
}

// BlockedPullRequest is a pull request a deploy would ship that the release queue shows Blocked: WaitsFor should go
// first.
type BlockedPullRequest struct {
	Number   int        `json:"number"`
	URL      string     `json:"url"`
	WaitsFor WaitedStep `json:"waits_for"`
}

// WaitedStep is the earlier step a Blocked pull request waits for: the app or repo it names, and its pull request, or
// nil when that step has none yet.
type WaitedStep struct {
	Name   string `json:"name"`
	Number *int   `json:"number"`
}

// NextDeploy is what deploying a repo, or one app of it, now needs first. Apps are the apps that deploy covers, in
// the release queue's order.
type NextDeploy struct {
	Repo            string                `json:"repo"`
	Apps            []string              `json:"apps"`
	BeforeDeploying []BeforeDeployingItem `json:"before_deploying"`
	Blocked         []BlockedPullRequest  `json:"blocked"`
}

// NextDeploy asks about the app of that name, or the whole repo when app is empty. It returns ErrRepositoryNotFound,
// ErrTargetNotFound or ErrUnauthorized when the server refuses it. An answer with no before_deploying or blocked list
// is an error: only an empty list means that nothing is open, or nothing Blocked.
func (c *Client) NextDeploy(ctx context.Context, repo, app string) (NextDeploy, error) {
	var next NextDeploy
	path := repositoryPath(repo, "/next-deploy")
	if app != "" {
		path += "?app=" + url.QueryEscape(app)
	}
	status, resp, err := c.do(ctx, http.MethodGet, path, nil)
	if err != nil {
		return next, err
	}
	if status != http.StatusOK {
		return next, repositoryStatusError(status, resp)
	}
	if err := c.decode(status, resp, &next); err != nil {
		return next, err
	}
	switch {
	case next.BeforeDeploying == nil:
		return next, c.unexpected(status, errors.New("no before_deploying list"))
	case next.Blocked == nil:
		return next, c.unexpected(status, errors.New("no blocked list"))
	}
	return next, nil
}

// StatusURL is what a set says about a target's status URL: a non-empty URL sets it, None sets none, and the zero
// value leaves the choice to the server, which takes the platform's default.
type StatusURL struct {
	URL  string
	None bool
}

// SetTarget sets the repo's target on platform, replacing its settings. statusURL goes out as the top-level
// status_url: the URL as a string, none as null, and the platform's default as no key at all. A non-empty name is
// sent as the top-level name; an empty one leaves its key out. The server reads the platform first. It returns
// ErrRepositoryNotFound, ErrPlatformNotConnected, ErrPlatformUnreachable, ErrUnauthorized or a *ValidationError when
// the server refuses it.
func (c *Client) SetTarget(ctx context.Context, repo, platform, name string, settings map[string]string, statusURL StatusURL) (Target, error) {
	var target Target
	if settings == nil {
		settings = map[string]string{}
	}
	body := map[string]any{"settings": settings}
	if name != "" {
		body["name"] = name
	}
	switch {
	case statusURL.URL != "":
		body["status_url"] = statusURL.URL
	case statusURL.None:
		body["status_url"] = nil
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return target, err
	}
	status, resp, err := c.send(ctx, setTargetTimeout, http.MethodPut, targetPath(repo, platform), payload)
	if err != nil {
		return target, err
	}
	switch status {
	case http.StatusOK:
		target.Raw = resp
		return target, c.decode(status, resp, &target)
	case http.StatusServiceUnavailable:
		return target, ErrPlatformNotConnected
	case http.StatusBadGateway:
		return target, ErrPlatformUnreachable
	default:
		return target, repositoryStatusError(status, resp)
	}
}

// UnsetTarget removes the repo's target on platform; a non-empty name picks one of several, as on Vercel. It
// returns ErrRepositoryNotFound, ErrTargetNotFound or ErrUnauthorized when the server refuses it.
func (c *Client) UnsetTarget(ctx context.Context, repo, platform, name string) (Unset, error) {
	var removed Unset
	path := targetPath(repo, platform)
	if name != "" {
		path += "?name=" + url.QueryEscape(name)
	}
	status, resp, err := c.do(ctx, http.MethodDelete, path, nil)
	if err != nil {
		return removed, err
	}
	if status != http.StatusOK {
		return removed, repositoryStatusError(status, resp)
	}
	removed.Raw = resp
	return removed, c.decode(status, resp, &removed)
}

// UnsetApp removes the repo's app called name, whatever its platform. It returns ErrRepositoryNotFound,
// ErrTargetNotFound or ErrUnauthorized when the server refuses it.
func (c *Client) UnsetApp(ctx context.Context, repo, name string) (Unset, error) {
	var removed Unset
	status, resp, err := c.do(ctx, http.MethodDelete, repositoryPath(repo, "/apps/"+url.PathEscape(name)), nil)
	if err != nil {
		return removed, err
	}
	if status != http.StatusOK {
		return removed, repositoryStatusError(status, resp)
	}
	removed.Raw = resp
	return removed, c.decode(status, resp, &removed)
}

// RenameApp gives the repo's app the new name, keeping its deploys; app is its name, a former name or its platform
// name. It returns ErrRepositoryNotFound, ErrTargetNotFound, a *ValidationError or ErrUnauthorized when the server
// refuses it.
func (c *Client) RenameApp(ctx context.Context, repo, app, name string) (RenamedApp, error) {
	var renamed RenamedApp
	payload, err := json.Marshal(map[string]string{"name": name})
	if err != nil {
		return renamed, err
	}
	status, resp, err := c.do(ctx, http.MethodPut, repositoryPath(repo, "/apps/"+url.PathEscape(app)+"/name"), payload)
	if err != nil {
		return renamed, err
	}
	if status != http.StatusOK {
		return renamed, repositoryStatusError(status, resp)
	}
	renamed.Raw = resp
	return renamed, c.decode(status, resp, &renamed)
}

// Account is a platform account added with its token; Apps is how many apps the token reads. The token is never
// returned. Raw holds the response body as received.
type Account struct {
	Platform string `json:"platform"`
	Name     string `json:"name"`
	Apps     int    `json:"apps"`
	Raw      []byte `json:"-"`
}

// RemovedAccount is a removed platform account. Raw holds the response body as received.
type RemovedAccount struct {
	Platform string `json:"platform"`
	Name     string `json:"name"`
	Raw      []byte `json:"-"`
}

// AddAccount connects the platform's account name with its token, or replaces the token. The server checks the
// token against the platform first. It returns ErrPlatformNotFound, ErrTokenRefused, ErrOrgNotFound,
// ErrPlatformUnreachable, ErrUnauthorized or a *ValidationError when the server refuses it.
func (c *Client) AddAccount(ctx context.Context, platform, name, token string) (Account, error) {
	var account Account
	payload, err := json.Marshal(map[string]string{"token": token})
	if err != nil {
		return account, err
	}
	status, resp, err := c.do(ctx, http.MethodPut, accountPath(platform, name), payload)
	if err != nil {
		return account, err
	}
	if status != http.StatusOK {
		return account, accountStatusError(status, resp)
	}
	account.Raw = resp
	return account, c.decode(status, resp, &account)
}

// RemoveAccount removes the platform's account name. It returns ErrPlatformNotFound, ErrAccountNotFound,
// *AccountInUseError or ErrUnauthorized when the server refuses it.
func (c *Client) RemoveAccount(ctx context.Context, platform, name string) (RemovedAccount, error) {
	var removed RemovedAccount
	status, resp, err := c.do(ctx, http.MethodDelete, accountPath(platform, name), nil)
	if err != nil {
		return removed, err
	}
	if status != http.StatusOK {
		return removed, accountStatusError(status, resp)
	}
	removed.Raw = resp
	return removed, c.decode(status, resp, &removed)
}

// accountStatusError maps an account call's non-200 answer to its error. Both 422 shapes are told apart by body:
// one with an error code, one with validation errors.
func accountStatusError(status int, body []byte) error {
	var answer struct {
		Error   string   `json:"error"`
		Message string   `json:"message"`
		Repos   []string `json:"repos"`
	}
	_ = json.Unmarshal(body, &answer)
	switch {
	case status == http.StatusUnauthorized:
		return ErrUnauthorized
	case status == http.StatusForbidden && answer.Error == "forbidden":
		return &ForbiddenError{Message: answer.Message}
	case status == http.StatusNotFound && answer.Error == "platform_not_found":
		return ErrPlatformNotFound
	case status == http.StatusNotFound && answer.Error == "account_not_found":
		return ErrAccountNotFound
	case status == http.StatusConflict && answer.Error == "account_in_use":
		return &AccountInUseError{Repos: answer.Repos}
	case status == http.StatusBadGateway:
		return ErrPlatformUnreachable
	case status == http.StatusUnprocessableEntity && answer.Error == "token_refused":
		return ErrTokenRefused
	case status == http.StatusUnprocessableEntity && answer.Error == "org_not_found":
		return ErrOrgNotFound
	case status == http.StatusUnprocessableEntity:
		return validationError(status, body)
	}
	return &StatusError{Status: status}
}

func accountPath(platform, name string) string {
	return "/api/platforms/" + url.PathEscape(platform) + "/accounts/" + url.PathEscape(name)
}

// repositoryStatusError maps a repository call's non-200 answer to its error, telling the 404s apart by code.
func repositoryStatusError(status int, body []byte) error {
	switch status {
	case http.StatusUnauthorized:
		return ErrUnauthorized
	case http.StatusNotFound:
		var answer struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(body, &answer)
		switch answer.Error {
		case "repository_not_found":
			return ErrRepositoryNotFound
		case "target_not_found":
			return ErrTargetNotFound
		}
	case http.StatusUnprocessableEntity:
		return validationError(status, body)
	}
	return &StatusError{Status: status}
}

func repositoryPath(repo, suffix string) string {
	return "/api/repositories/" + url.PathEscape(repo) + suffix
}

func targetPath(repo, platform string) string {
	return repositoryPath(repo, "/targets/"+url.PathEscape(platform))
}

// projectStatusError maps a project call's non-200 answer to its error.
func projectStatusError(status int, body []byte) error {
	switch status {
	case http.StatusUnauthorized:
		return ErrUnauthorized
	case http.StatusNotFound:
		return ErrProjectNotFound
	case http.StatusConflict:
		var conflict struct {
			Error   string `json:"error"`
			Version int    `json:"version"`
		}
		_ = json.Unmarshal(body, &conflict)
		switch conflict.Error {
		case "project_changed":
			return &ProjectChangedError{Version: conflict.Version}
		case "project_archived":
			return ErrProjectArchived
		}
	case http.StatusUnprocessableEntity:
		return validationError(status, body)
	}
	return &StatusError{Status: status}
}

func projectPath(slug, suffix string) string {
	return "/api/projects/" + url.PathEscape(slug) + suffix
}

// pushBody is a push's JSON body: the spec, and the base only when there is one.
func pushBody(spec, base string) map[string]string {
	if base == "" {
		return map[string]string{"spec": spec}
	}
	return map[string]string{"spec": spec, "base_version": base}
}

func specPath(slug string, number int) string {
	return fmt.Sprintf("/api/projects/%s/milestones/%d/spec", url.PathEscape(slug), number)
}

// validationError reads a 422 body. One with no errors is an unexpected status.
func validationError(status int, body []byte) error {
	verr := &ValidationError{}
	if err := json.Unmarshal(body, verr); err != nil || len(verr.Errors) == 0 {
		return &StatusError{Status: status}
	}
	return verr
}

// do sends one request and returns the status and body. The key goes only in the Authorization header.
// A 429 also returns a *RateLimitedError, whatever the call.
func (c *Client) do(ctx context.Context, method, path string, payload []byte) (int, []byte, error) {
	return c.send(ctx, defaultTimeout, method, path, payload)
}

// send is do with the timeout an http.Client of ours waits for the answer; a Client whose HTTP is set keeps its own.
func (c *Client) send(ctx context.Context, timeout time.Duration, method, path string, payload []byte) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.BaseURL, "/")+path, bytes.NewReader(payload))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.UserAgent)
	if c.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
	}

	resp, err := c.httpClient(timeout).Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err == nil && resp.StatusCode == http.StatusTooManyRequests {
		err = &RateLimitedError{RetryAfter: retryAfter(resp.Header.Get("Retry-After"))}
	}
	return resp.StatusCode, body, err
}

// retryAfter reads a Retry-After given in seconds, capped at a day. Any other form is zero.
func retryAfter(header string) time.Duration {
	seconds, err := strconv.ParseInt(strings.TrimSpace(header), 10, 64)
	if err != nil || seconds < 0 {
		return 0
	}
	return time.Duration(min(seconds, int64(maxRetryAfter/time.Second))) * time.Second
}

// decode parses a JSON body, naming the server and status when it is not JSON.
func (c *Client) decode(status int, body []byte, v any) error {
	if err := json.Unmarshal(body, v); err != nil {
		return c.unexpected(status, err)
	}
	return nil
}

func (c *Client) unexpected(status int, err error) error {
	return fmt.Errorf("unexpected response from %s (status %d): %w", c.BaseURL, status, err)
}

// httpClient is a copy of HTTP, or a client that waits timeout, that follows no redirect: a 3xx comes back as the
// answer, so the key in the Authorization header never reaches an address the server points at.
func (c *Client) httpClient(timeout time.Duration) *http.Client {
	client := http.Client{Timeout: timeout}
	if c.HTTP != nil {
		client = *c.HTTP
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &client
}
