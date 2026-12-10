package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"syscall"
	"time"

	"github.com/djeusette/cadre_cli/internal/api"
)

// The Vercel refusals that need nothing from the repo. Their text is printed as it is.
var (
	errVercelNotFound    = errors.New("vercel isn't installed. See https://vercel.com/docs/cli.")
	errVercelNotSignedIn = errors.New("vercel isn't signed in. Run vercel login.")
)

// vercelWhoamiTimeout is how long vercel whoami may take. Signed out under Claude Code, it starts a device-code login
// and waits, so a whoami that outlasts it is a signed-out vercel.
var vercelWhoamiTimeout = 30 * time.Second

// fullSHA is a whole SHA-1 commit name in hex, as cadre's commits are. Only such a name reaches git as a commit to
// compare: any other text could read as a ref or an option.
var fullSHA = regexp.MustCompile(`\A[0-9a-fA-F]{40}\z`)

// vercelApp is one of the repo's Vercel targets, as cadre stores it.
type vercelApp struct {
	name, project, dir, team string
	ref                      string // what --project gets: Vercel's project id when cadre has it, else project
	live                     string // the commit of its last deploy, or empty when there is none to compare
	statusURL                string // the target's, or empty
}

// vercelDeployment is what the Vercel checks learn, in order, and all that the builds need. Its deployment holds the
// repo, the targets it deploys, the checkout and the commit: HEAD, which origin has.
type vercelDeployment struct {
	deployment
	apps   []vercelApp // in name order
	vercel string      // the path to vercel
}

// vercelChecks run in this order. The first to return an error ends the deploy, with that error as the refusal.
var vercelChecks = []func(context.Context, *vercelDeployment) error{
	func(ctx context.Context, v *vercelDeployment) error { return checkCheckout(ctx, &v.deployment) },
	func(ctx context.Context, v *vercelDeployment) error { return checkClean(ctx, &v.deployment) },
	checkPushed,
	findVercelApps,
	findVercel,
}

// vercelDeploy builds every app d holds, all on Vercel, then promotes them all, once every check has passed and the one
// question is settled. Anything else ends here.
func vercelDeploy(ctx context.Context, s *session, d deployment, flags deployFlags) int {
	v := &vercelDeployment{deployment: d}
	for _, check := range vercelChecks {
		if err := check(ctx, v); err != nil {
			return fail(s.env, err)
		}
	}

	next, err := s.client.NextDeploy(ctx, v.repository.Name, flags.app)
	if err != nil {
		return s.nextDeployFailure(err, v.repository.Name, flags.app)
	}
	lacking, err := v.lacking(ctx)
	if err != nil {
		return fail(s.env, err)
	}
	if !s.settleOpenItems(next, lacking, flags.yes) {
		fmt.Fprintln(s.env.Stderr, msgNotDeployed)
		return 1
	}
	if err := v.recheck(ctx); err != nil {
		return fail(s.env, err)
	}
	return s.buildThenPromote(ctx, v)
}

// checkPushed fetches every branch of origin, then holds HEAD to a commit origin has, from any branch, since cadre
// reads a deploy's commit from GitHub. A failed fetch stops here: a stale origin proves nothing.
func checkPushed(ctx context.Context, v *vercelDeployment) error {
	if err := v.checkout.FetchAll(ctx); err != nil {
		return fmt.Errorf("Could not fetch origin: %w", err)
	}
	head, err := v.checkout.Head(ctx)
	if err != nil {
		return err
	}
	pushed, err := v.checkout.OnOrigin(ctx, head)
	if err != nil {
		return err
	}
	if !pushed {
		return fmt.Errorf("%s isn't on origin. Push it, then deploy again.", head[:7])
	}
	v.commit = head
	return nil
}

// findVercelApps reads the apps v deploys, in name order, and checks each in full before the next.
func findVercelApps(_ context.Context, v *vercelDeployment) error {
	for _, t := range v.targets {
		app := vercelAppOf(t)
		if err := v.checkApp(app); err != nil {
			return err
		}
		v.apps = append(v.apps, app)
	}
	return nil
}

func vercelAppOf(t api.Target) vercelApp {
	app := vercelApp{name: t.Name, statusURL: t.StatusURL}
	app.project, _ = t.Settings["project"].(string)
	app.ref = app.project
	if id, _ := t.Settings["project_id"].(string); id != "" {
		app.ref = id
	}
	app.dir, _ = t.Settings["dir"].(string)
	if t.Account != nil {
		app.team = *t.Account
	}
	if t.LastDeploy != nil && t.LastDeploy.Commit != nil {
		app.live = *t.LastDeploy.Commit
	}
	return app
}

// statusURLFlag is what the person passes to repo set, which replaces the target, so it keeps the app's status URL.
// They paste it at the end of the command, so a URL that can't be quoted safely is left for them to fill in.
func (a vercelApp) statusURLFlag() string {
	switch {
	case a.statusURL == "":
		return ""
	case quotable(a.statusURL):
		return " --status-url '" + a.statusURL + "'"
	default:
		return " --status-url <url> (see cadre repo show)"
	}
}

// checkApp refuses an app with no team to build in, a folder that isn't in the checkout, or a folder with no
// .vercelignore: vercel uploads the folder it runs in and doesn't read .gitignore, so that file alone keeps credentials
// and local files off Vercel. The no-team refusal ends with its command, so it pastes without a full stop.
func (v *vercelDeployment) checkApp(app vercelApp) error {
	name, dir := oneLine(app.name), oneLine(app.dir)
	if app.team == "" {
		return fmt.Errorf("%s has no Vercel team in cadre. Connect it again with cadre repo set %s --vercel-project %s --name %s --vercel-dir %s%s",
			name, oneLine(v.repository.Name), oneLine(app.project), name, dir, app.statusURLFlag())
	}
	folder, err := v.isFolder(app.dir)
	if err != nil {
		return err
	}
	if !folder {
		return fmt.Errorf("%s isn't in this checkout.", dir)
	}
	ignoreFile, err := v.inCheckout(filepath.Join(app.dir, ".vercelignore"))
	if err != nil {
		return err
	}
	if !ignoreFile {
		return fmt.Errorf("%s has no .vercelignore. Add one that lets through only what %s's build reads.", folderName(app.dir), name)
	}
	return nil
}

// folderName is how a refusal names an app's folder: the repo's root, or the folder itself.
func folderName(dir string) string {
	if filepath.Clean(dir) == "." {
		return "The repo's root"
	}
	return oneLine(dir)
}

// isFolder reports whether dir, relative to the top level and never above it, is a folder on disk, following links.
// As with inCheckout, a folder that can't be read is an error, not a missing one.
func (d *deployment) isFolder(dir string) (bool, error) {
	if !filepath.IsLocal(dir) {
		return false, nil
	}
	info, err := os.Stat(filepath.Join(d.checkout.Dir, dir))
	switch {
	case err == nil:
		return info.IsDir(), nil
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, syscall.ENOTDIR):
		return false, nil
	default:
		return false, err
	}
}

// findVercel finds vercel and asks it who is signed in, never waiting on a login: a whoami that fails or outlasts
// vercelWhoamiTimeout is signed out.
func findVercel(ctx context.Context, v *vercelDeployment) error {
	vercel, err := exec.LookPath("vercel")
	if err != nil {
		return errVercelNotFound
	}
	ctx, cancel := context.WithTimeout(ctx, vercelWhoamiTimeout)
	defer cancel()
	whoami := exec.CommandContext(ctx, vercel, "whoami", "--non-interactive")
	whoami.WaitDelay = time.Second
	if err := whoami.Run(); err != nil {
		return errVercelNotSignedIn
	}
	v.vercel = vercel
	return nil
}

// lacking is a line for each app, in name order, whose last deploy's commit the commit doesn't contain: deploying would
// take that out. An app whose last deploy has no commit has nothing to compare. A commit that isn't a full SHA, or that
// the checkout doesn't know, counts as missing.
func (v *vercelDeployment) lacking(ctx context.Context) ([]string, error) {
	var lines []string
	for _, app := range v.apps {
		if app.live == "" {
			continue
		}
		contained := false
		if fullSHA.MatchString(app.live) {
			var err error
			if contained, err = v.checkout.Contains(ctx, v.commit, app.live); err != nil {
				return nil, err
			}
		}
		if !contained {
			lines = append(lines, fmt.Sprintf("This commit lacks what %s runs now (%s).", oneLine(app.name), shortCommit(app.live)))
		}
	}
	return lines, nil
}

// shortCommit is a commit's first seven characters, on one line.
func shortCommit(commit string) string {
	runes := []rune(oneLine(commit))
	return string(runes[:min(len(runes), 7)])
}

// recheck repeats the local checks right before the builds. The question can wait for minutes, and vercel uploads the
// working tree, so a commit, a switch or an edit since the checks must not go out as v.commit. It makes no network call.
func (v *vercelDeployment) recheck(ctx context.Context) error {
	if err := checkClean(ctx, &v.deployment); err != nil {
		return err
	}
	head, err := v.checkout.Head(ctx)
	if err != nil {
		return err
	}
	if head != v.commit {
		return fmt.Errorf("HEAD is no longer at %s. Deploy again.", v.commit[:7])
	}
	return nil
}
