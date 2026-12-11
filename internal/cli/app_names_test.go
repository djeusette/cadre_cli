package cli

import (
	"testing"

	"github.com/djeusette/cadre_cli/internal/api"
)

// flyNamed is a Fly target named name, whose Fly app is app, with the former names given.
func flyNamed(name, app string, former ...string) api.Target {
	return api.Target{Platform: "fly", Name: name, Settings: map[string]any{"app": app}, FormerNames: former}
}

// vercelNamed is a Vercel target named name, with the settings that name its project.
func vercelNamed(name, project, projectName, projectID string) api.Target {
	return api.Target{Platform: "vercel", Name: name, Settings: map[string]any{
		"project": project, "project_name": projectName, "project_id": projectID,
	}}
}

func TestResolveApp(t *testing.T) {
	mobile := api.Target{Platform: "mobile", Name: "club", FormerNames: []string{"club-app"},
		Settings: map[string]any{"app": "ignored", "project": "ignored"}}
	tests := []struct {
		name    string
		targets []api.Target
		given   string
		want    string // the found target's name, or "" for not found
	}{
		{"the Cadre name", []api.Target{flyNamed("kinfield", "kinfield")}, "kinfield", "kinfield"},
		{"a former name", []api.Target{flyNamed("kinfield", "kinfield", "linear")}, "linear", "kinfield"},
		{"a Fly app", []api.Target{flyNamed("api", "colette-api-prod")}, "colette-api-prod", "api"},
		{"a Vercel project", []api.Target{vercelNamed("rooms", "prj_J0Tv", "rooms-app", "prj_J0Tv")}, "prj_J0Tv", "rooms"},
		{"a Vercel project name", []api.Target{vercelNamed("rooms", "prj_J0Tv", "rooms-app", "prj_J0Tv")}, "rooms-app", "rooms"},
		{"a Cadre name beats another's Fly app", []api.Target{flyNamed("web", "api"), flyNamed("api", "api-prod")}, "api", "api"},
		{"a former name beats another's Fly app", []api.Target{flyNamed("b", "x"), flyNamed("a", "a-prod", "x")}, "x", "a"},
		{"two Vercel project names", []api.Target{vercelNamed("a", "p1", "site", ""), vercelNamed("b", "p2", "site", "")}, "site", ""},
		{"two former names, no fall-through", []api.Target{flyNamed("a", "a", "old"), flyNamed("b", "b", "old"), flyNamed("c", "old")}, "old", ""},
		{"a mobile app's Cadre name", []api.Target{mobile}, "club", "club"},
		{"a mobile app's former name", []api.Target{mobile}, "club-app", "club"},
		{"a mobile app's settings", []api.Target{mobile}, "ignored", ""},
		{"an unknown name", []api.Target{flyNamed("api", "api")}, "nope", ""},
		{"an empty name", []api.Target{flyNamed("api", "api"), {Platform: "fly"}}, "", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, found := resolveApp(tc.targets, tc.given)
			if found != (tc.want != "") || (found && appName(got) != tc.want) {
				t.Errorf("resolveApp(%q) = %q, %v; want %q", tc.given, appName(got), found, tc.want)
			}
		})
	}
}

func TestResolveAppFindsAVercelAppByEachOfItsNames(t *testing.T) {
	target := vercelNamed("rooms", "the-project", "the-project-name", "the-project-id")
	for _, given := range []string{"the-project", "the-project-name", "the-project-id"} {
		if got, found := resolveApp([]api.Target{target}, given); !found || appName(got) != "rooms" {
			t.Errorf("resolveApp(%q) = %q, %v; want rooms", given, appName(got), found)
		}
	}
}

func TestPlatformNamesSkipsSettingsThatAreBlankOrMissing(t *testing.T) {
	for _, target := range []api.Target{vercelNamed("a", "", "", ""), flyNamed("b", ""), {Platform: "vercel"}} {
		if names := platformNames(target); len(names) != 0 {
			t.Errorf("platformNames(%+v) = %q, want none", target, names)
		}
	}
}
