# ahm CLI Reference

This is the stable entrypoint for the `ahm` command contract. The detailed
reference is split by surface so agents and contributors can load only the part
they need.

## Start Here

- [Global contract](references/cli/global-contract.md): usage, root selection,
  global flags, output modes, and exit codes.
- [Commands](references/cli/commands.md): non-task commands including ADR,
  init, status, doctor, index, and home-store commands.
- [Task commands](references/cli/task-commands.md): bulk JSON import, task lifecycle,
  dependencies, completion, blocking, cancellation, and reopening.
- [Task file and validation formats](references/cli/task-file-format.md): task
  Markdown format and validation finding codes.

## Compatibility Contract

CLI command names, flags, aliases, exit codes, help text, text output, JSON
output, plain output, dry-run behavior, and validation finding codes are
compatibility surfaces. Preserve them unless a task explicitly changes the CLI
contract.

Structured `init` summaries have a stable set of array-valued keys:
`created`, `updated`, `directories`, and `indexes`. Every key remains present as
an empty array when a reconcile pass changed nothing. `status` and `prime`
add a `store` object with `root`, `key`, `kind`, and `location` when an
installed project keeps task records in the home store; the field is absent in
project mode. `status` and `doctor` also report the resolved `records_mode`
(`project` or `home`) and the effective `strict_acceptance` boolean; both are
`none`/`null` when the project is not installed, and `strict_acceptance` is
also unknown when the committed configuration was not read.

The global `--project <selector>` flag targets another project's task records
through the home store, resolving the selector from the store registry without
reading a checkout or running Git. It overrides task record resolution only and
is mutually exclusive with `--root`; see the
[global contract](references/cli/global-contract.md) for the accepted commands,
the selector matching rules, and the exit codes.

`task list --all-projects` and `task ready --all-projects` provide the
read-only complement: one invocation over every project in the store registry,
with project-qualified IDs and optional `--fields` projection. The command
does not detect a checkout, run Git, write records, or regenerate indexes. It
is mutually exclusive with `--project` and refuses `--root`; `--fields`
requires `--all-projects`. See the
[cross-store listing contract](references/cli/task-commands.md#cross-store-listings).

The `store` family manages the store's location, registry, and records layout.
`ahm store list` is its read-only inventory: it reports every registered project
with its store directory, recorded paths, and record count, works from any
directory without writing, and refuses `--project`. `ahm store path` is the
recording counterpart: it observes a managed project and refuses a root that
holds neither `.git` nor `.ahm/config.json`, so it cannot register a phantom
entry for a directory that is not a project. `ahm store adopt --from <key>`
repairs a project whose derived key changed by moving the named stale entry's
records into the current key; it requires home mode and a checkout, and it
merges the surviving registry entry and task ID marks. See the
[commands reference](references/cli/commands.md) for their output and
guarantees.

The optional project-owned catalog at `.ahm/labels.json` documents the label
vocabulary. `ahm label init` seeds it from current usage plus `type:task` and
`area:unknown`, preserves existing definitions and descriptions, and never
rewrites task records. `ahm label rename <old> <new>` retires a defined label
across every task bucket, moves the old description to a new definition or
keeps an existing new definition, removes the old entry, and regenerates
indexes; its records-first/catalog-second order makes an interrupted run safe to
repeat. With a catalog, `task labels` adds descriptions and defined-but-unused
rows, `doctor` warns about used-but-undefined labels, and `task edit --add-label`
accepts every defined label. A malformed catalog is a validation error. The
catalog is advisory and checkout-scoped; the `label` commands refuse
`--project`, and no command moves the catalog into the home store. See the
[commands reference](references/cli/commands.md#label).

`task list`, `task ready`, `task blocked`, and `task search` share configurable
deterministic ordering through `--sort` and `--reverse`; for `task search`,
`--sort` replaces the title/body grouping and `--reverse` requires `--sort`.
The supported fields and rank rules are documented in the task command
reference.

`task search` matches every whitespace-separated query term (AND) against the
title or body, with a double-quoted span matching as one adjacent literal
phrase; a query that misuses the quote delimiter is a usage error (exit 2). It
defaults to active records (`Open`, `Pending`, `In Progress`, `Blocked`,
`Tracking`) and widens to every status with `--all`; `--status` replaces that
default, and combining it with `--all` is a usage error (exit 2). `task list`
keeps its all-records default, so the two commands differ on purpose. The
`--status`, `--label`, `--priority`, and `--effort` filters scope the results.
The default text output marks a body-only match with a trailing `[body]`;
`--plain` drops the marker, keeping its lines byte-identical to the
`task list` line, and `--json` is unchanged.
See the [task command reference](references/cli/task-commands.md#task-search-query).

`task edit <id>` replaces a task field when its flag is supplied and leaves the
field alone when the flag is omitted. It refuses to write the `## Comments` and
`## Cancellation Reason` body sections, which `task comment` and `task cancel`
own, and it never writes `status` or `depends_on`. Without a catalog,
`--add-label` accepts only labels some record already carries (see `task
labels`), and a new label enters through `task create --labels`. With
`.ahm/labels.json`, it also accepts every defined label and refuses a label
that is neither defined nor in use. Targeted acceptance edits are available too:
`--check <item>` and `--check-all` mark unchecked acceptance items, and
`--acceptance-note`/`--acceptance-note-file` append a one-line note. These edit
only the acceptance section on an acceptance-only invocation; `--check`
prefers exact trimmed item text and falls back to a unique substring, with no
match or an ambiguous match reported as a usage error. See the
[task command reference](references/cli/task-commands.md#task-edit-id-flags).

`ahm adr next [--all-worktrees] [--min N]` previews the ID `ahm adr create`
would allocate, and `create` accepts the same allocation flags. The default is
still the next number in the current checkout. `--all-worktrees` reads ADR
filenames from every linked Git worktree and warns once for each missing or
unreadable worktree. `--min N` raises the floor as
`max(current max + 1, N)`, so a project wrapper can pass a number reserved in
project prose without `ahm` reading that prose. A selected ID already claimed
in the scanned scope is refused before writing. Text output of `adr next` is
only the zero-padded ID; `--json` and `--plain` report `id`, `max_existing`,
`source`, and warnings. See the
[commands reference](references/cli/commands.md#adr-next-flags).

The lifecycle verbs (`task accept`, `task start`, `task complete`,
`task cancel`, `task reopen`, `task block`, `task unblock`) apply only from the
statuses their contract accepts. A verb invoked when the task already holds its
target status is a no-op (exit 0); any other unaccepted status is a usage error
(exit 2). Reopening targets `Open`, not `Pending`, so a reopened task must be
accepted again. See the
[task command reference](references/cli/task-commands.md#status-transitions).

`task create`, `task edit --title`, and each record `task import` writes warn on
stderr when a title matches an existing active task case-insensitively (import
also compares against earlier records in the same batch); the command proceeds,
writing the record or, in `--dry-run`, writing nothing. The warning names the
colliding task's ID, status, and title; `Completed` and `Cancelled` records are
not compared. The match is exact, not fuzzy. A duplicate pair that already
exists on disk is reported by `status`, `doctor`, and `prime` as the
warning-tier `task_duplicate_title` finding.

For implementation boundaries and invariants, see
[`ARCHITECTURE.md`](../ARCHITECTURE.md). For workflow state, store identity,
and file-format semantics, see
[the workflow specification](references/workflow-spec.md).

`task import --from-file tasks.json` creates a batch from an offline JSON array.
Use `--dry-run` to preview IDs, paths, parents, dependencies, and all refusals.
The [bulk import contract](references/cli/task-commands.md#bulk-import) defines
fields, `@ref` batch references, output, and failure recovery.
