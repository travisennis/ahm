---
status: accepted
date: 2026-12-09
---
# Add a cross-store task view across registered projects

## Context and Problem Statement

Task records are split across independent home-store projects. The existing
`--project` selector reaches one project's records at a time, and `ahm store
list` enumerates stores but not their work. There is no single command that
answers "what is ready across all of my projects?" with status, priority,
effort, dependencies, and a project-qualified ID.

ADR 023 deliberately kept relationships inside one project and stated that
there was no cross-project task listing. That boundary is still right for
mutation and dependencies, but it no longer fits read-only backlog grooming
across a workspace of related repositories. The missing view is the reason a
workspace needs a separate queue or initiative document today.

## Decision Drivers

- One read-only invocation must show ready and filtered work from every
  registered project.
- Output must make the project part of each task's identity; a bare `001` is
  ambiguous across stores.
- Existing status, label, priority, effort, sort, and output-mode behavior
  should be reused rather than reimplemented.
- The command must not read a checkout, run Git, write records, regenerate
  indexes, or mutate another store.
- A missing or unreadable project must warn without hiding healthy results.
- Cross-project dependencies and mutations remain out of scope.

## Considered Options

- Extend `task list` and `task ready` with `--all-projects` and a field
  projection. This reuses the existing listing family and filters.
- Add a new `task across` command. This avoids changing existing commands but
  duplicates their filters, sorting, output, and tests.
- Add the backlog to `ahm status`. This conflates workflow health with a
  potentially large listing.
- Introduce a shared cross-project store or import/export. This changes the
  storage model and does not solve the read-only view.

## Decision Outcome

Chosen option: extend `task list` and `task ready` with `--all-projects` and
`--fields`.

`--all-projects` enumerates the projects in the store registry, sorted by
project key. Each project's records are read from its store directory. The
command is read-only and works from any directory, including one outside a
managed repository. It is mutually exclusive with `--project`, and combining
it with `--root` is a usage error because `--root` selects a checkout rather
than the store. `--fields` requires `--all-projects`.

Text output prefixes each ID with the project key: `project-key/id`. JSON
output carries an explicit `project` field. `--fields` accepts
`project,id,status,priority,effort,title,depends_on,updated`, preserves the
requested order, and always includes `project` first so no row loses its
identity. Text output renders the selected fields as stable aligned columns;
`--plain` renders the same values as one tab-separated line per task without a
header; `--json` emits an array of objects in the selected field order.

Without `--fields`, text and `--plain` keep the existing task line shape with
a project-qualified ID, and `--json` emits the full task objects with a
`project` field. The default cross-store order is project key, then priority,
then task ID. An explicit `--sort` replaces that grouping while retaining the
project key as the final tie-breaker; `--reverse` reverses the complete order.

`task ready --all-projects` computes readiness inside each project before
applying its label filter, because dependencies and child tasks are
store-local. `task list --all-projects` applies the existing status,
label, priority, and effort filters across the selected stores.

A registered project whose directory is missing, unreadable, or not a
directory produces one warning and is skipped. A directory under
`<store>/projects/` that no registry entry names also produces one warning.
Malformed task files warn per project and do not discard that project's valid
tasks. The command exits 0 when the registry is empty or at least one store was
readable; a registry read failure, or a run in which the registry names a
project and none could be read, is a runtime failure. An empty registry is an
empty view, not a failure.

The command does not add cross-store dependencies, mutation, export, import,
or store pruning. It does not change `task blocked`, `task search`, or
`task next`.

### Consequences

- Good, because a workspace backlog can be groomed with one command without
  introducing a second task system.
- Good, because project records remain the single source of truth for each
  slice, and the cross-store view is only a projection.
- Good, because the feature preserves the read-only store boundary: no lock,
  no index regeneration, no Git, and no network.
- Bad, because cross-project ordering and readiness are not modeled; a tracker
  must record cross-project waits in text and block the dependent slice.
- Bad, because project keys can be long, especially the path-derived key for a
  workspace root with no Git remote.
- Bad, because warnings are the only signal for stale or orphaned store
  directories; the view does not repair them.

## More Information

- Implements task 305.
- Partially supersedes the sentence in ADR 023 that says there is "no
  cross-project task listing." The mutation and dependency boundaries in ADR
  023 still apply.
- The command family and filters are documented in
  `docs/references/cli/task-commands.md`; the global flag interaction is in
  `docs/references/cli/global-contract.md`.
