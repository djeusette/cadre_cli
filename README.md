# cadre CLI

`cadre` is the command-line client for [Cadre](https://www.usecadre.app), which shows where every milestone stands, on every repo, in deploy order. People and Claude Code (through the `cadre` skill) use it for signing in, registering projects, pulling and pushing milestone specs, connecting Fly orgs and Vercel teams, saying which platform each repo deploys to, and deploying.

## Install

macOS (arm64, x86_64) and Linux (x86_64, aarch64):

```bash
mkdir -p ~/.local/bin
gh release download -R djeusette/cadre_cli --pattern "cadre_$(uname -s)_$(uname -m).tar.gz" -O - | tar -xz -C ~/.local/bin cadre
```

Make sure `~/.local/bin` is on your `PATH`, then run `cadre version`. From 0.5.0 on, `cadre upgrade` updates it.

## Quick start

```bash
cadre login --org colette   # approve the code in your browser; without --org, the browser asks
cadre whoami
cadre project create project.json
cadre spec pull wish-reminders/2 -o spec.md --json   # note the "version"
cadre spec push wish-reminders/2 spec.md --base <version>
```

## Commands

`cadre help` lists every command, and `cadre help <command>` or `cadre <command> --help` gives its arguments, flags and examples.

| Command | What it does |
| --- | --- |
| `cadre login [--org <slug>]` | Signs in to an organization on usecadre.app from the browser, and stores its login with a personal API key. The key is named after this computer, as Cadre's Keys page lists it. `cadre orgs` lists your logins, and `(this folder)` marks the one a command run here uses. `cadre logout [--org <slug>]` removes one from this computer; its key stays on the organization's Keys page until it is revoked or expires |
| `cadre whoami` | Shows the organization, its address and the account you're signed in as |
| `cadre status [<project>]` | Prints what can deploy now and each active project's current milestone and next step. With a project, prints its milestones, each with its state, its PRs in deploy order and its next step. Both say when a project's design isn't validated. With `--json`, prints the answer as received |
| `cadre project create <file>` | Registers a project, its milestones and their deploy order, with each milestone's spec and design link and the project's design canvas link when the file has them |
| `cadre project pull <slug> [-o <file>]` | Prints the project as the file `project update` takes (its `version` and each milestone's `number` included), or writes it to `<file>`. With `--json`, prints the answer as received |
| `cadre project update <file>` | Sends a pulled and edited file, unchanged, to the project named by its `slug`, and prints the new version and the project's page. Refused when someone updated the project since you pulled it, or when it is archived |
| `cadre project archive <slug>` | Archives a project: it leaves the Overview until it is unarchived |
| `cadre project unarchive <slug>` | Brings an archived project back and prints its page |
| `cadre spec pull <project>/<n> [-o <file>]` | Prints the newest version of milestone `<n>`'s spec exactly as stored, or writes it to `<file>`. With `--json`, prints the answer, whose `version` names that version |
| `cadre spec push <project>/<n> <file> [--base <version>]` | Uploads a markdown file, unchanged, as the newest version of milestone `<n>`'s spec, and prints the project's page. With `--base`, the push is refused when someone pushed a newer version since that one: pull again |
| `cadre pr link <pr-url> <project>/<n> [--app <name>]` | Links a pull request to a milestone, to one app's step with `--app`; `--none` unlinks it |
| `cadre repo set <repo> (--fly-app <app> [--name <app>] [--fly-config <file>] [--status-url <url>\|--no-status-url]\|--vercel-project <id> [--name <app>] --vercel-dir <folder> [--status-url <url>\|--no-status-url]\|--platform <name>\|[--app-store-app <id>] [--play-package <name>] [--name <app>])` | Sets where a repo deploys: `--fly-app` connects it to a Fly app, which cadre then tracks, under its own name unless `--name` gives another (a repo can have several Fly apps: `--fly-app` with another name adds one, and says so), and `--fly-config` names the Fly config file it deploys with, for the whole team, and `--status-url` names an https URL cadre checks to tell whether the app is live, `--no-status-url` sets none; with neither, an app takes its platform's default (a Vercel project's production domain when it answers, none on Fly, whose health checks count), and `repo set` prints the URL it kept, or why it kept none (setting a Vercel app with no status URL can take a few seconds while cadre calls its domain); `--vercel-project` connects it to a Vercel project, `--name` names that app (a repo can have several; a new app needs it, and left out, the app that already has that project keeps its name) and `--vercel-dir` the folder it deploys from; `--app-store-app` and `--play-package` connect a mobile app to its App Store app, its Google Play package or both (at least one of the two; `--name` names it), and cadre then asks each store every 15 minutes which build is public, through the keys and accounts connected with `cadre app-store key add` and `cadre google-play account add`, and `repo set` lists the stores; a mobile app takes no status URL; `--platform` names any other platform, which shows as not tracked. Setting an app again (the same name) replaces its settings, so pass `--fly-app`, `--fly-config` and `--status-url` each time, and `--name` when the app's name isn't its Fly app's |
| `cadre repo unset <repo> (--name <app>\|--platform <name> [--name <app>])` | Removes a repo's app: `--name` alone, whatever its platform; `--platform` alone when the repo has one app there |
| `cadre repo rename <repo> <app> <new-name>` | Renames a repo's app in Cadre, keeping its deploys, PRs and steps; the old name becomes a former name that `Cadre:` lines and `--app` still find, `<app>` may be its name, a former name or its Fly app or Vercel project, and nothing is renamed on Fly or Vercel |
| `cadre repo show <repo>` | Lists a repo's deploy targets, the Fly org or Vercel team each is read through (a Vercel target starts with its name, and so does a Fly app whose name isn't its Fly app's), whether cadre can track each, and each tracked target's last deploy (date in UTC and commit). A line under the target gives its status URL, if it has one, and whether the app is live: live, not live since when, or not checked yet. Under a mobile app, a line per store gives the build that is public there, since when (UTC) and the commit it was built from when cadre knows it, and the key or service account that reads it |
| `cadre fly org add <org>` | Connects a Fly org with a read-only token (`fly tokens create readonly -o <org> -n cadre \| cadre fly org add <org>`), piped in or typed when asked with echo off. Adding it again replaces the token. A key or a token is sent over https only (a loopback address excepted). |
| `cadre fly org remove <org>` | Disconnects a Fly org, unless a repo's target still reads it |
| `cadre vercel team add <team>` | Connects a Vercel team with a token that reads it, piped in or typed when asked with echo off. A Vercel token is made in Vercel's dashboard (Account Settings, Tokens, scoped to the team): the Vercel CLI can't make one. Adding the team again replaces the token. A key or a token is sent over https only (a loopback address excepted). |
| `cadre vercel team remove <team>` | Disconnects a Vercel team, unless a repo's target still reads it |
| `cadre app-store key add <key-id> --issuer <issuer-id>` | Connects an App Store Connect API key. Cadre asks for the path of its `.p8` file, or reads the file's text from stdin; the key is never an argument. The key ID is upper-cased. A new key has a new ID: after adding it, set each app again with `cadre repo set`, then remove the old key. A key or a token is sent over https only (a loopback address excepted). |
| `cadre app-store key remove <key-id>` | Disconnects an App Store Connect key, unless a repo's target still reads it: the refusal lists those repos and says to add the new key, set each app again, then remove this one |
| `cadre google-play account add` | Connects a Google Play service account. Cadre asks for the path of its JSON key file, or reads the file from stdin; the account is named by the file's `client_email`. Adding it again with a new JSON key replaces the old key. A key or a token is sent over https only (a loopback address excepted). |
| `cadre google-play account remove <email>` | Disconnects a Google Play service account, unless a repo's target still reads it: the refusal lists those repos and says to add the replacing account, set each app again, then remove this one |
| `cadre link` | Remembers this checkout's folder for you, so the repo's Deploy button in cadre opens Claude Desktop there. Run it anywhere in a checkout of a repo cadre knows: its origin names the repo. It stores the main checkout's folder, even when run from a linked worktree or a subfolder; in a worktree of a bare repository, it stores that worktree itself. Running it again replaces the folder. A repo cadre doesn't know is refused. When that folder's `AGENTS.md` has no `## Skills` section, it says so and points to the Skills part of cadre's Setup page |
| `cadre deploy <repo> [--app <name>\|--all] [--yes]` | Deploys a repo's apps from a checkout of the repo. A repo with one app needs no flag. A repo with several needs `--app <name>` for one of them, or `--all` for every one. `--app` takes the app's name, a name it had before it was renamed, or its Fly app or Vercel project. `--all` refuses a repo with apps on more than one platform. For a Fly app, it runs `fly deploy` at the checkout's top level, with the commit as the image label. Refused unless the checkout is on `main`, clean, and equal to `origin/main` after a fetch, and the repo has a Fly app. With `--all`, the Fly apps deploy one at a time, in the order Cadre's release queue lists them, and the first that fails stops the ones after it. A signal such as Ctrl-C also stops them, before the next app. A run that stops part-way names each app after the one it stopped at. The config file is the one set with `--fly-config`, else `fly.production.toml` if it's committed, else `fly.toml`. That file must be committed and on disk, or it is refused. Every app's file is checked before the first app deploys. Needs `fly` installed and signed in. For Vercel apps, it deploys the commit the checkout is on, from any branch, once `origin` has it after a fetch. The tree must be clean, and each app's folder must be in the checkout and hold a `.vercelignore`, as `vercel` uploads the folder and doesn't read `.gitignore`. Every app builds at once, each in its folder, with `vercel deploy --prod --skip-domain`. Once every build is ready, it runs `vercel promote` for each, so they go live together. It says which commit it builds for which apps, then that it promotes them. A failed build promotes nothing and shows what `vercel` printed, and a failed promotion stops the ones after it and says which apps went live. `--app` builds and promotes that app alone. Needs `vercel` installed and signed in. A mobile app deploys nothing, as its releases go through the stores: for a repo whose apps are all mobile, or with `--app` naming a mobile app, it says so and exits 1 before it looks at git. Open Before deploying items are listed, and so are the pull requests it would ship that Cadre's release queue shows Blocked, each with what should deploy first. With `--app`, only that app's are listed. They are asked about once, before the first app deploys, and so is each Vercel app whose live commit the commit lacks, in one question; with nothing to read the answer is no, and `--yes` goes on without asking. Right before `fly` or `vercel` runs, the commit and the working tree are checked again, and for Fly the branch, so a change made in the meantime stops the deploy |
| `cadre upgrade` | Replaces this `cadre` with the latest release on GitHub once the download matches the release's checksums, and prints both versions. It changes nothing when this is already the latest, and refuses a development build. Needs no sign-in |
| `cadre version` | Prints the version |
| `cadre help [<command>]` | Prints help for a command or a group such as `project`, or every command with none. Needs no sign-in |

Add `--json` to any command for machine-readable output.

## Configuration

`~/.config/cadre/config.json` (mode 0600) holds one login per organization, on `usecadre.app` or a dev server (see Development). A command uses, in order: `--org <slug>`, `CADRE_ORG`, the only login, the organization of the repo the folder's git `origin` names (each login's server is asked whether its organization follows that repo), else it fails listing yours. `CADRE_CONFIG_DIR` moves the config folder, as `GH_CONFIG_DIR` does for `gh`. `CADRE_URL` is ignored: a command talks to its login's server only.

## Development

GoReleaser builds releases when a `v*` tag is pushed. The first line runs the checks; the second signs in to a dev server, the only one that needs `--url`, with its own config folder:
```bash
test -z "$(gofmt -l .)" && go vet ./... && go test ./...
CADRE_CONFIG_DIR=~/.config/cadre-dev cadre login --url http://www.cadre.localhost:4000
```
