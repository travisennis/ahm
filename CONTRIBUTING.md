# Contributing

## Local Setup

Install Go 1.27.5 and the repository verification tools:

```bash
just install-tools
```

Install a development build from this checkout:

```bash
just install
```

This repository uses `prek` with a pre-commit-compatible config:

```bash
prek install
prek install --hook-type commit-msg
```

## Command Catalog

```bash
just build          # build bin/ahm
just install        # install ahm from this checkout
just branch <type>/<slug>
                    # create a task branch from up-to-date master
just integrate <type>/<slug>
                    # rebase a branch onto master and fast-forward
just test           # go test ./...
                    # or: go test github.com/travisennis/ahm/internal/...
just smoke-adr-unreadable
                    # exercise ADR mutations against an unreadable record
just cli-parity     # check the documented CLI command, flag, and alias
                    # inventories against the Cobra command tree
just test-race      # go test -race -cover ./...
                    # or: go test -race -cover github.com/travisennis/ahm/internal/...
just vet            # go vet ./...
                    # or: go vet github.com/travisennis/ahm/internal/...
just fmt            # go fmt ./...
just fmt-check      # fail if gofmt would change files
just tidy           # go mod tidy
just tidy-check     # fail if go mod tidy would change files
just lint           # golangci-lint
just vuln           # govulncheck ./...
just release-check  # goreleaser check and snapshot build
just prepare-release  # calculate version, update changelog, and run release checks
just quick          # go test ./... plus go vet ./...
just ci             # full read-only CI suite
just fix            # mutating tidy plus fmt
just docs-md-lint   # lint markdown structure (npx markdownlint-cli2); part of just ci
```

## Project-Specific Guidance

**Repo root is not the Go package.** Do not use `go build .` or `go run .`.
Always build with `go build ./cmd/ahm` or the `just build` recipe.

**Go package paths.** When `go test ./...` is unavailable (restricted shells,
sandboxed agents), use the full module path from `go.mod`:
`go test github.com/travisennis/ahm/internal/...`

**Final verification.** Prefer `just ci` (or its alias `just verify`) for the
full read-only CI suite before handoff.

**Test sandbox.** A test may only resolve workflow paths inside the temporary
directory it runs in; the test binary pins the store root and fails the run
when any root resolves outside it. See
[docs/guides/testing.md](docs/guides/testing.md) before writing a test that
reaches a store, a home directory, or a fixed repository root.

**Task inspection.** Use `ahm task show <id>` to inspect a single task. For
queue views, use `ahm task list --status <status>` with one or more of:
`Open`, `Pending`, `In Progress`, `Blocked`, `Tracking`, `Completed`,
`Cancelled`. Do not pass `--status All` — it is not a valid status; the
`--status` flag accepts only the status names listed above.

**Multiline commit messages.** When writing a commit message that spans
multiple lines, use `git commit -F - <<'EOF'` with a heredoc. Do not use
command substitution inside `git commit -m` — it behaves inconsistently
across shells and is difficult to read.

## Verification Expectations

Run the narrowest useful check first. For Go edits, start with a focused
`go test` package or test name, then run `just fmt` after edits, and run
`just ci` before handoff for code, test, config, fixture, template, or
dependency changes.

If `just ci` cannot be run, state the exact reason and list the narrower
checks that were run instead.

## Code Style

- Keep changes narrow and match the existing style.
- Prefer small, focused functions over broad command handlers.
- Use concrete structs at command and file-format boundaries.
- Validate file formats at the boundary and return explicit errors.
- Preserve dry-run behavior for write commands.
- Keep generated indexes deterministic by sorting output consistently.
- Avoid global state except constants.
- Do not add implicit git operations.

## Documentation

Update documentation when a change affects user-visible behavior, commands,
configuration, file formats, workflow semantics, architecture, release
behavior, setup, security, or compatibility.

- CLI behavior changes usually require `docs/cli.md` and the affected
  `docs/references/cli/` page.
- CLI wiring changes — a command, a subcommand, an alias, or a global (root
  persistent) flag — must also update the matching `ahm-inventory` block on
  those pages. Run
  `just cli-parity` to check the blocks against the Cobra tree; it fails when a
  registered command is undocumented or a documented one no longer exists.
  Prose, examples, and per-command flag detail stay human-maintained, and
  `ahm <command> --help` remains authoritative for flags.
- Durable workflow semantics usually require
  `docs/references/workflow-spec.md` or `docs/guides/workflow-upgrades.md`.
- Implementation moves require `ARCHITECTURE.md` updates when the module map or
  boundary descriptions change.
- ADR lifecycle and format changes must stay aligned with
  [the ADR workflow](docs/workflow/adrs.md) and [the task
  workflow](docs/workflow/tasks.md), which are project-owned prose.

Before auditing or changing docs, read
[the documentation guardrail](docs/guardrails/documentation.md). `ahm` does not
own general project documentation.

## Commit Workflow

Work happens on a feature branch cut from an up-to-date `master`. One branch
holds one task; read-only work (audits, research, backlog grooming) stays on
the current branch. There is no pull-request flow: the maintainer merges the
branch into `master` and pushes `master`. Release prep is the exception and
runs on `master` (see [Release Workflow](#release-workflow)).

The standard sequence:

1. Create the branch: `just branch <type>/<slug>`, which syncs `master` first.
   Use a linked worktree instead when two streams of work run in parallel.
2. Run `ahm prime` before any work and after any checkout; it regenerates the
   resolved workflow indexes and prints the briefing.
3. Implement, committing freely on the branch.
4. Do not push, merge, or delete the branch unless explicitly asked. Hand off
   the fully committed branch for review; merging into `master`, pushing
   `master`, and branch cleanup happen only with explicit permission (see
   [Integrating A Branch](#integrating-a-branch)).
5. Hand off with the branch name, the commit hashes, the worktree status, and
   any remaining modified, deleted, or untracked files.

Commit messages must use Conventional Commits:

```text
<type>[(scope)]: <description>
```

Types: `feat`, `fix`, `docs`, `style`, `refactor`, `perf`, `test`, `build`,
`ci`, `chore`, `revert`.

Recommended scopes:

| Scope | Description |
| --- | --- |
| `cli` | Command-line interface and argument parsing |
| `workflow` | Managed workflow files and `.ahm/` state |
| `tasks` | Task commands, parsing, indexes, and state moves |
| `adr` | ADR commands, records, and the generated ADR index |
| `docs` | Human-facing docs under `docs/` |
| `release` | Build, release, and versioning changes |

After any commit, run `git status --short` and hand off with the branch name,
the commit hashes, worktree cleanliness, and any remaining modified, deleted,
or untracked files.

## Integrating A Branch

Integration is local; there is no pull request. From a clean `master`,
`just integrate <type>/<slug>` rebases the branch onto `master` and
fast-forwards, so `master` stays linear with no merge commits:

```bash
git switch master
just integrate feat/task-timeouts
just ci
git push origin master           # push only with explicit permission
git branch -d feat/task-timeouts  # delete only with explicit permission
```

Integrate one branch at a time. Each run rebases its branch onto the current
`master`, so overlapping work surfaces as a conflict to resolve in that branch
rather than a merge to untangle.

The recipe preserves the branch's commits. To land a task as a single commit,
tidy the branch first with `git switch <branch> && git rebase -i master`,
squashing the work-in-progress commits, then run `just integrate`. Prefer this
for agent branches, which commit freely while working.

The recipe refuses to run unless you are on `master`, the worktree is clean,
the branch exists, and the branch still has commits to integrate. It syncs
`master` with `git pull --ff-only` before rebasing. A rebase conflict stops it
mid-rebase on a detached HEAD: resolve each conflict, `git add` the files, run
`git rebase --continue` (which returns you to the branch), then switch back to
`master` and rerun `just integrate`. `git rebase --abort` backs the rebase out.

Pushing `master` and deleting the branch are explicit-permission actions.

## Release Workflow

Releases are tag-driven GitHub Releases built by GoReleaser, prepared on
`master`. The changelog commit lands on `master` like any other commit, and
the tag is created on `master` and pushed directly. To prepare a release,
install `svu` and `git-cliff`, then run:

```bash
just prepare-release
```

The script uses `svu` to calculate the next SemVer tag, updates
`CHANGELOG.md`, runs the release checks, and prints the exact commit and tag
commands. Follow [`docs/release.md`](docs/release.md) for the full checklist:
review the changelog diff, commit it on `master`, push, wait for CI, then
create and push the tag.
