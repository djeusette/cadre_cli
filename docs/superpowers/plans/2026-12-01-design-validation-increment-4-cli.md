# Design validation, increment 4, cadre_cli's part — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

Not tracked in Cadre: the person chose not to register design validation, so the pull request has no `Cadre:` line. Cadre's part shipped as djeusette/cadre#180 (deployed v160, 2026-12-01); the plugin's part is its own pull request in djeusette/cadre_marketplace, in either order with this one.

**Goal:** `cadre status <slug>` prints "Design not validated · 1 of 2 approvals" under its header line, and `cadre status` adds " · design not validated" after such a project's next step.

**Architecture:** `internal/api` decodes the `design` object the server added to each project row of `GET /api/status` and to `GET /api/projects/<slug>/status`, as a pointer (nil from a server before v160). `internal/cli/status.go` prints the two texts when `state` is `pending`, and nothing new otherwise. `--json` already prints the body as received.

**Tech Stack:** Go, `testing`, `httptest`.

**Spec:** `docs/superpowers/specs/2026-11-20-design-validation-design.md` in djeusette/cadre, increment 4.

**Base:** branch `design-validation-4`, worktree `.worktrees/design-validation-4`, cut from `main` at `70b613d`. PR base: `main`.

## Global Constraints

- `design` is `{"state", "approvals", "required", "canvas_url", "project_url"}`; `state` is `pending`, `validated` or `none`. The CLI never works the state out: only `state == "pending"` prints.
- Exact text: `Design not validated · <approvals> of <required> approvals` on its own line, right after the header line and before `Next:`; ` · design not validated` appended to the projects table's last column.
- A validated design, a `none` one, or no `design` field prints exactly what it prints today.
- `--json` is unchanged (the raw body).
- No new command or flag. The `about` of `status` in `internal/cli/help_commands.go` and the README's `cadre status` row both gain, after "its next step.": "Both say when a project's design isn't validated." (The row mirrors the `about` word for word today; keep it so.)
- Skills: `engineering-review:engineering-principles`, `engineering-review:break-check`, `mattpocock-skills:tdd`.
- Before the commit: `test -z "$(gofmt -l .)" && go vet ./... && go test ./...` (CI's checks).

## Review Focus

1. **A server before v160** sends no `design`: both texts print exactly as today. → Task 1 test, `no design` case.
2. **A finished or archived project** reads `none`: no line. → Task 1 test, `none` case.
3. **A pending project with no next step** in the table: the cell reads `design not validated`, not `- · design not validated`. → Task 1 test.
4. **Column padding** stays right when one row's last cell grows: the last column is never padded, so no other row moves. → Task 1 table test compares the whole output.
5. **Zero approvals** reads `0 of 2 approvals`. → Task 1 test.

---

### Task 1: The design in `cadre status`

**Files:**
- Modify: `internal/api/client.go` (`ProjectRow`, `ProjectStatus`, a new `Design` type beside `NextStep`)
- Modify: `internal/cli/status.go` (`projectsText`, `projectStatusText`)
- Modify: `internal/cli/help_commands.go` (the `about` of `status`), `README.md` (the `cadre status` row)
- Test: `internal/cli/status_test.go`

**Interfaces:**
- Produces: `api.Design{State string; Approvals int; Required int; CanvasURL *string; ProjectURL string}` with json tags `state`, `approvals`, `required`, `canvas_url`, `project_url`; `Design *Design \`json:"design"\`` on `api.ProjectRow` and `api.ProjectStatus`; in `internal/cli`, `func designPending(d *api.Design) bool`.

- [ ] **Step 1: Write the failing tests** in `internal/cli/status_test.go`, through `cli.Run` and `statusServer` as the file does:
  - Build each body with a `design` by `strings.Replace(body, "\"milestones\":[", "\"design\":{…},\"milestones\":[", 1)` (for a row, before `"next_step"`), and `t.Fatal` when the result equals the input, so no case passes with no `design` sent.
  - `TestStatusSaysWhichProjectsDesignIsNotValidated`: `/api/status` with four rows, each with a current milestone and next step — `pending` (1 of 2), `validated`, `none`, and no `design` — and a fifth `pending` row with `"current":null,"next_step":null`. Whole-output compare: only the pending rows' last cell changes, `<next step> · design not validated` and `design not validated`.
  - `TestProjectStatusSaysTheDesignIsNotValidated`: `projectStatusBody` with `"design":{"state":"pending","approvals":1,"required":2,"canvas_url":"https://claude.ai/design/x","project_url":"https://cadre.test/projects/wish-reminders"}` → `"Wish reminders · 1 of 4 deployed\nDesign not validated · 1 of 2 approvals\nNext: …"`, the rest as `TestProjectStatusPrintsMilestones`. A second case with `"approvals":0` → `0 of 2 approvals`.
  - `TestProjectStatusSaysNothingOfAValidatedOrAbsentDesign`: table over `validated`, `none` (with `"canvas_url":null`) and no field → output equals `TestProjectStatusPrintsMilestones`'s `want`; lift that `want` into a package-level `const projectStatusWant` shared by both tests. This test is green before the code: only the break check proves it.
- [ ] **Step 2: Run, expect red** — `go test ./internal/cli -run 'Design'`: the pending texts are missing.
- [ ] **Step 3: Implement.** The `Design` type and fields; `designPending` returns `d != nil && d.State == "pending"`; in `projectsText`, a pending row's last cell becomes `cell + " · design not validated"`, or `"design not validated"` when `p.NextStep == nil` (branch on the data, not on the `"-"` display text); in `projectStatusText`, after the header's `\n`, `fmt.Fprintf(&b, "Design not validated · %d of %d approvals\n", …)` when pending. README row.
- [ ] **Step 4: Run** `gofmt`, `go vet`, `go test ./...` → green.
- [ ] **Step 5: Break check** — by hand, the repo has no `.break-check.json`: swap each new condition (`== "pending"` → `!= "pending"`; `d != nil` dropped, a panic counts as a failure; the `p.NextStep == nil` case's two results; the header line's condition) one at a time, run `go test ./internal/cli`, confirm a test fails, restore. Record the rows in the PR.
- [ ] **Step 6: Commit** — `feat: cadre status says when a project's design isn't validated`, with this plan.

After merge: tag the next minor (`v0.24.0`) on the person's word; the release workflow builds it.
