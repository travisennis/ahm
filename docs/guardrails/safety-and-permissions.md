# Safety And Permissions

## Scope

Read this guardrail for filesystem writes, path handling, root detection,
permission assumptions, command execution, source-code safety boundaries,
atomic writes, and dry-run behavior.

## Compatibility Surfaces

- No implicit source-code patching by `ahm`.
- No implicit git commits, pushes, PRs, or branch operations: this is a
  boundary of the `ahm` binary, not a prohibition on the human or agent
  working in the repository, whose commit and branch behavior is governed by
  `AGENTS.md` and `CONTRIBUTING.md`.
- Root detection from `.git` and `.ahm/config.json`, including refusal of the
  retired `.agents/ahm.json` layout.
- Git subprocess isolation from inherited repository-location environment.
- Atomic write and stale temp-file cleanup behavior.
- Dry-run no-write guarantees.
- Managed versus project-owned file boundaries.

## Required Checks

- Add or update tests for write paths, dry-run paths, and root/path edge cases.
- Treat `writeFileAtomic` as an atomicity primitive, not a containment check:
  it requires canonical path spelling, while callers must scope targets to an
  owned repository or workflow directory. Route every workflow record, index,
  and configuration write through `writeOwned`, which refuses a target outside
  an owned root and then writes atomically. A direct `writeFileAtomic` call is
  reserved for the store state that `ahm store path`, `ahm store migrate`,
  `ahm store unregister`, `ahm store adopt`, and a home-mode `ahm init` write,
  which they build from a resolved `storePaths`: the store's own
  `registry.json`, which always sits at the store root, and `project.json`,
  which is inside an owned root in `home` mode and outside one in `project`
  mode (`store unregister` writes only the registry). The task ID marks in that
  same `project.json` are written by `task create`, `task import`, `ahm init`,
  `ahm store migrate`, and `ahm store adopt`, which do hold the resolved paths,
  so they go through `writeOwned`. A direct
  `os.Remove` is reserved for ahm-owned scratch and derived paths, never a path
  that came from user input: paths under a resolved records root built from that
  layout's own accessors (the task scan's record paths, its generated index
  paths, and the records directories a move emptied), the stale temp files
  `cleanupStaleTemps` reaps, the temp file an atomic write removes beside its
  target when a step fails, and the lock protocol's own directories — the
  quarantine a reclaimed lock moves through, the lock a failed acquire rolls
  back, and the lock directories the protocol creates: the record lock's beside
  the records root, and the store-state lock's at the store root, which every
  store write creates even when the records live in the project. `store migrate`
  and `store adopt` are the only commands that remove records on purpose, and a
  removal is not a write, so it has no containment counterpart (see the
  migration and adoption invariants in `ARCHITECTURE.md`). A direct
  `os.WriteFile` is reserved for the lock protocol's owner token inside the
  lock it just created.
- Route ahm-owned Git subprocesses through the shared environment filter; do
  not rely on `git -C` alone when hook-provided `GIT_*` variables may exist.
  The commands ahm runs stay read-only: the remote reads identity resolution
  needs, `prime`'s `git status --short --branch` worktree summary, the
  `git worktree list --porcelain` that worktree-aware ADR allocation reads,
  and the `git status --porcelain` that `store migrate --to home` uses to find
  record content that exists only in the working tree. Read-only has to be
  enforced rather than assumed: the shared environment sets
  `GIT_OPTIONAL_LOCKS=0`, because both `git status` reads otherwise claim
  Git's optional lock to refresh its own index stat cache and so rewrite
  `.git/index`.
- Re-read ADR 001 before changing atomic write behavior.
- Re-read `docs/references/workflow-spec.md` before changing ownership
  boundaries or validation side effects.
- Keep the test suite inside its temporary directory, and keep the guard that
  enforces it: `resolveWorkflowPaths` and `storeRoot` report every root they
  resolve to `resolvedRootHook`, which the test binary points at
  `assertResolvedRootWithinTempDir`. A new root source — an environment-derived
  store location, a second configuration file — must report through the same
  hook, and a test whose subject is a real root uses the helper that keeps the
  environment as set. See `docs/guides/testing.md`.
- Run focused tests first, then the verification expected by `CONTRIBUTING.md`.

## Common Failure Modes

- Writing during dry-run through shared helper state.
- Following a path outside the target repository without explicit intent, in
  the code or in a test: every path `ahm` resolves derives from a detected root,
  so a test that resolves one outside its temporary directory can reach the
  developer's real workflow records.
- Inheriting `GIT_DIR`, `GIT_WORK_TREE`, `GIT_INDEX_FILE`,
  `GIT_OBJECT_DIRECTORY`, or `GIT_COMMON_DIR` in a Git subprocess.
- Making validation mutate files.
- Letting `--force` overwrite project-owned `AGENTS.md`.
- Adding command execution beyond the Git subprocesses `runGit` runs.

## Related Docs

- `docs/references/workflow-spec.md`
- `docs/adr/001-atomic-writes-and-concurrency.md`
- `docs/adr/018-scrub-inherited-git-repository-location-environment.md`
- `docs/guides/testing.md`
- `docs/cli.md`
- `ARCHITECTURE.md`
