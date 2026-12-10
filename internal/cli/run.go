// Package cli dispatches cadre's commands.
package cli

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Env carries everything a command touches outside its arguments, so tests can fake it.
type Env struct {
	Stdout, Stderr io.Writer
	Getenv         func(string) string
	OpenBrowser    func(string) error
	Sleep          func(time.Duration)
	HTTP           *http.Client
	GitHubURL      string                 // GitHub's API, where upgrade finds the latest release
	Executable     func() (string, error) // the running binary, which upgrade replaces
	Version        string
	Stdin          io.Reader              // where a piped token comes from; the process's stdin when nil
	Terminal       func() bool            // whether stdin is a terminal; the process's stdin mode when nil
	ReadSecret     func() (string, error) // one line typed on the terminal with echo off; the terminal device when nil
	ReadPath       func() (string, error) // one line typed on the terminal, echoed, a file's path; the terminal device when nil
	Hostname       func() (string, error) // this computer's name, which login gives the API key; none when nil
}

// Run executes the command in args and returns the exit code: 0 ok, 1 failure, 2 usage error.
func Run(args []string, env Env) int {
	args, asJSON := splitBoolFlag(args, "--json")
	org, rest, orgOK := takeFlag(args, "--org")
	if orgOK {
		args = rest
	} else {
		args = withoutOrg(args)
	}
	args, wantsHelp := helpRequest(args)
	if wantsHelp || len(args) == 0 {
		return showHelp(env, args)
	}

	switch args[0] {
	case "version":
		fmt.Fprintf(env.Stdout, "cadre %s\n", env.Version)
		return 0
	case "upgrade":
		return runUpgrade(env, asJSON, args[1:])
	}
	if !orgOK {
		return failPick(env, badOrg("--org"))
	}

	switch args[0] {
	case "login":
		return runLogin(env, asJSON, org, args[1:])
	case "whoami":
		return runCommand(env, asJSON, org, "whoami", args[1:], 0, whoami)
	case "orgs":
		return runOrgs(env, asJSON, org, args[1:])
	case "logout":
		return runLogout(env, org, args[1:])
	case "status":
		return runStatus(env, asJSON, org, args[1:])
	case "project":
		return runProject(env, asJSON, org, args[1:])
	case "spec":
		return runSpec(env, asJSON, org, args[1:])
	case "pr":
		return runPr(env, asJSON, org, args[1:])
	case "repo":
		return runRepo(env, asJSON, org, args[1:])
	case "fly":
		return runFly(env, asJSON, org, args[1:])
	case "vercel":
		return runVercel(env, asJSON, org, args[1:])
	case "app-store":
		return runAppStore(env, asJSON, org, args[1:])
	case "google-play":
		return runGooglePlay(env, asJSON, org, args[1:])
	case "link":
		return runCommand(env, asJSON, org, "link", args[1:], 0, runCheckoutLink)
	case "deploy":
		return runDeploy(env, asJSON, org, args[1:])
	default:
		return unknownCommand(env, "", args[0])
	}
}

// withoutOrg removes every --org, with its value when it has one, from args, for the commands that ignore a --org
// takeFlag refused.
func withoutOrg(args []string) []string {
	rest := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--org" && i+1 < len(args) && flagValue(args[i+1]):
			i++
		case args[i] == "--org" || strings.HasPrefix(args[i], "--org="):
		default:
			rest = append(rest, args[i])
		}
	}
	return rest
}

// splitBoolFlag removes the boolean flag name, such as the global --json, from args wherever it appears,
// and reports whether it was there.
func splitBoolFlag(args []string, name string) ([]string, bool) {
	rest := make([]string, 0, len(args))
	found := false
	for _, a := range args {
		if a == name {
			found = true
			continue
		}
		rest = append(rest, a)
	}
	return rest, found
}
