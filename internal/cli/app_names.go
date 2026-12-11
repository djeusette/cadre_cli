package cli

import (
	"slices"

	"github.com/djeusette/cadre_cli/internal/api"
)

// resolveApp finds the target a name stands for, by the rule of the server's Cadre.Deploys.AppNames: the Cadre name
// first; only when no target has it, a former name; only when no target had that, a platform name. When two or more
// targets answer at one level, nothing matches, and the next level is not tried.
func resolveApp(targets []api.Target, name string) (api.Target, bool) {
	if name == "" {
		return api.Target{}, false
	}
	levels := []func(api.Target) []string{
		func(t api.Target) []string { return []string{appName(t)} },
		func(t api.Target) []string { return t.FormerNames },
		platformNames,
	}
	for _, namesOf := range levels {
		var found []api.Target
		for _, t := range targets {
			if slices.Contains(namesOf(t), name) {
				found = append(found, t)
			}
		}
		switch len(found) {
		case 0:
		case 1:
			return found[0], true
		default:
			return api.Target{}, false
		}
	}
	return api.Target{}, false
}

// platformNames are the names the target's platform knows it by: a Fly app's name, a Vercel project's id and name.
// A mobile app has none.
func platformNames(t api.Target) []string {
	var keys []string
	switch t.Platform {
	case "fly":
		keys = []string{"app"}
	case "vercel":
		keys = []string{"project", "project_name", "project_id"}
	}
	var names []string
	for _, key := range keys {
		if name, _ := t.Settings[key].(string); name != "" {
			names = append(names, name)
		}
	}
	return names
}
