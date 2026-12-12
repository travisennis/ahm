# ahm Commands

This reference covers non-task `ahm` commands and the tree-wide command and
alias inventories. For global flags and output modes, see [the global CLI
contract](global-contract.md). For task lifecycle commands, see [task
commands](task-commands.md).

Exhaustive flag details live in `ahm <command> --help`. This page documents
only compatibility guarantees that generated help cannot express.

Repository-scoped workflow settings live in the committed `.ahm/config.json`,
which is hand-edited: there is no `ahm config` command, by design (see [ADR
026](../../adr/026-keep-workflow-configuration-hand-edited-rather-than-adding-a-config-command.md)).
`ahm status` and `ahm doctor` validate that file and report the effective
`strict_acceptance` setting and the resolved records mode.

## Command Inventory

The blocks below are machine-checked against the Cobra command tree by
`just cli-parity`: every visible top-level command, `adr`, `label`, and `store`
subcommand appears in one of them, and nothing else does. Add or remove a
command in `internal/ahm/cli.go`, `adr_commands.go`, `label_commands.go`, or
`store.go` and update the matching block in the same change. Command aliases
are inventoried here too, so an alias anywhere in the tree belongs on this
page.

```text ahm-inventory commands
adr
completion
doctor
help
index
init
label
prime
status
store
task
version
```

```text ahm-inventory adr-subcommands
accept
create
deprecate
list
next
propose
reject
show
supersede
```

```text ahm-inventory label-subcommands
init
rename
```

```text ahm-inventory store-subcommands
adopt
list
migrate
path
unregister
```

Each alias line reads `<alias path> = <canonical path>`, and the block covers
aliases anywhere in the tree, including the task family.

```text ahm-inventory command-aliases
task close = task complete
task dep rm = task dep remove
task ls = task list
```

`help` and `completion` are Cobra's built-in commands, enabled by default and
documented here because they appear in `ahm --help`. They bring their own
shape with them: `completion`'s shell subcommands (`bash`, `zsh`, `fish`,
`powershell`) are not inventoried here, and a hidden command is neither
documented nor inventoried, because a user cannot reach it from help.

## Compatibility Guarantees

All non-task commands share these guarantees unless stated otherwise:

- **`--dry-run`**: previews the operation without writing files. Supported by
  `init`, `index`, `adr create`, ADR lifecycle commands, `label init`,
  `label rename`, `store path`, `store unregister`, `store adopt`, and
  `store migrate`.
- **`--json` / `--plain`**: structured output mode. Unsupported commands print
  text regardless of the flag.

### `help`

Prints built-in help. Aliases: `--help`, `-h`.

### `version`

Prints the ahm binary version. Alias: `--version`.

The version is the release tag (e.g., `0.3.0`). Dev builds print `dev`.

### `adr create <title> [flags]`

Creates a new MADR-profile ADR under `docs/adr/` and regenerates indexes.

**Guarantees:**

- Next ID is the next zero-padded numeric ID after the highest existing ADR
  filename (`001`, `002`, ...) in the current checkout. `--all-worktrees` and
  `--min` extend that allocation with the same rules as `adr next`.
- `--body-file` provides full body content below the H1; ahm owns ID
  allocation, front matter, heading, location, and index regeneration.
- `--body-file` and `--description` are mutually exclusive.
- `--all-worktrees` scans ADR filenames in every linked Git worktree before
  allocating. A missing or unreadable worktree warns once and is skipped; it
  does not abort the create.
- `--min N` raises the allocation floor to `N` (`0`-`999`). The chosen ID is
  `max(current max + 1, N)`, so a floor at or below the current maximum is a
  no-op. A selected ID that is already claimed by a file in the scanned scope
  fails before any write and names that file; rename or remove the file, or
  rerun with a higher `--min`. The conflict check applies to the default
  allocation too, including a malformed filename that begins with the selected
  three-digit number.
- Allocation fails rather than writing a four-digit filename when the next ID
  would exceed `999`.
- An unreadable `docs/adr` directory, or a non-directory component at or above
  it, exits 1 with the path error. An individual record that cannot be read
  warns with its path error and does not block allocation; unreadable and
  malformed records are excluded from the generated index.
- `--dry-run` prints the target path and ID without creating or writing. The
  printed ID follows the same allocation as a real create, and the same
  validation and conflict checks run first, so a conflicting preview exits 1.

### `adr next [flags]`

Prints the next ADR ID without writing anything. The ID matches what
`adr create` allocates from the same flags.

**Guarantees:**

- Text mode writes only the zero-padded ID to stdout; warnings go to stderr.
- `--json` emits `id`, `max_existing`, `source`, and `warnings`. `--plain`
  emits the same object as compact JSON on one line.
- `source` is `current` when the current checkout held the highest number, the
  path of the linked worktree that held it, or `min` when the floor raised the
  ID above every scanned record.
- `--all-worktrees` reads ADR filenames in every checkout
  `git worktree list --porcelain` reports. The resolved root must hold `.git`;
  outside a Git repository the command exits 1. A missing or unreadable
  worktree produces one warning and is skipped without hiding other
  worktrees.
- `--min N` raises the floor to `N` (`0`-`999`). The allocation is
  `max(current max + 1, N)`; a floor at or below the current maximum is a
  no-op. A selected ID that is already claimed in the scanned scope is
  reported in `warnings`.
- Allocation fails with exit 1 when the next ID would exceed `999`, because
  ADR filenames are three digits.
- The command takes no workflow lock and writes no files.

### `adr list`

Lists ADRs parsed from `docs/adr/`.

**Guarantees:**

- Sorted by ADR ID.
- `--status <status>` filters by one or more statuses (comma-separated list
  or repeated flags). Case-insensitive. Prefix matching: `--status superseded`
  matches `superseded by ADR-009`.
- `--json` emits `id`, `title`, `status`, `date`. `--plain` emits compact JSON.
- An unreadable `docs/adr` directory, or a non-directory component at or above
  it, exits 1 with the path error. An individual record that cannot be read
  warns with its path error and is skipped; a malformed record also warns and
  is skipped.

### `adr show <id>`

Shows one ADR. ID resolution: `9`, `009`, or `009-madr-adr-management`.

**Guarantees:**

- Default prints the raw Markdown file.
- `--json` / `--plain` prints the parsed ADR record.
- An unreadable ADR directory, or a non-directory component at or above it,
  exits 1 with the path error. If the requested record file cannot be read,
  its path error exits 1; an unreadable other record warns. Malformed records
  warn and are skipped, so a malformed requested record reports a not-found
  error (`ADR "<id>" not found`).

### `adr accept|reject|deprecate|propose <id>`

Sets the ADR status, updates `date:` to today, regenerates indexes.

**Guarantees:**

- Idempotent on already-matching status (reports `<id> already <status>`).
- Refuses transitions that violate MADR lifecycle rules (e.g., accepting an
  already-rejected ADR).
- An unreadable ADR directory, or a non-directory component at or above it,
  exits 1 with the path error. If the requested record file cannot be read,
  its path error exits 1; an unreadable other record warns. A malformed
  unrelated record warns and is skipped; a malformed requested record reports
  a not-found error (`ADR "<id>" not found`).
- `--dry-run` prints the target and new status without writing.

### `adr supersede <old-id> --by <new-id>`

Marks `<old-id>` as `superseded by ADR-NNN`, adds a Supersession note to it,
and cross-references the replacement. Regenerates indexes.

**Guarantees:**

- `--by` is required and must resolve to an existing ADR.
- Both ADRs must be MADR-profile records, the replacement must be `accepted`,
  and the old ADR must be `accepted` or already superseded by that same
  replacement. An ADR cannot supersede itself.
- An unreadable ADR directory, or a non-directory component at or above it,
  exits 1 with the path error. If either requested record file cannot be read,
  its path error exits 1; an unreadable other record warns. A malformed
  unrelated record warns and is skipped; a malformed requested record reports
  a not-found error (`ADR "<id>" not found`).
- `--dry-run` prints the target and new status without writing.

### `prime`

Regenerates the generated indexes, runs workflow validation, and prints a
live repository briefing. The ADR index is regenerated only when ADR records
exist. The entry point for agent sessions.

**Guarantees:**

- Fast, offline-tolerant, idempotent.
- Prints validation findings, task counts, and the backlog: `in_progress`,
  `ready` (capped at five with an overflow count), and the blocked queue. Each
  blocked task is named with a reason in text and in `blocked_tasks`: an
  explicit `Blocked` task reports its `blocked_reason` (and `blocked_ref`),
  while a `Pending` task with an unmet dependency reports the dependencies it
  is waiting on. `blocked` carries the total count.
- For an installed home-mode project, text and structured output include
  `store.root`, `store.key`, `store.kind` (`remote` or `path`), and
  `store.location` (`home`). The block is absent in project mode and for an
  uninstalled repository.
- Reports the error-tier `store_key_changed` finding when the derived store key
  moved away from a registry entry that still holds a backlog, without exiting
  nonzero.
- Reports the error-tier `task_record_outside_bucket` finding for a task record
  outside the three buckets in the ahm-owned state directory that contains the
  records root, without exiting nonzero.
- `--dry-run` previews index regeneration and does not write files or create
  store state.

### `status`

Reports workflow health. No scope flag: runs the `workflow` and `links`
validation scopes by default.

**Guarantees:**

- Exit code 1 when validation contains errors.
- For an installed home-mode project, text and structured output include the
  same `store` object as `prime`; the block is absent in project mode and for
  an uninstalled repository.
- Reports the effective `strict_acceptance` boolean and the resolved
  `records_mode` (`project` or `home`). `strict_acceptance` is `none` in text
  and `null` in JSON/plain when the committed configuration was not read — an
  uninstalled or corrupt-metadata project, or a records-only `--project`
  selection. `records_mode` is `none`/`null` only when the project is not
  installed.
- Reports the error-tier `store_key_changed` finding when the derived store key
  moved away from a registry entry that still holds a backlog, and exits 1.
- Reports the error-tier `task_record_outside_bucket` finding for a task record
  outside the three buckets in the ahm-owned state directory that contains the
  records root, and exits 1.
- See `docs/references/workflow-spec.md` for validation scopes and finding codes.
- See `task-file-format.md` for the full validation finding code catalog.

### `doctor`

Reports environment health: workflow metadata, installed version, repository
state.

**Guarantees:**

- Exit code 1 when validation contains errors.
- Shares validation infrastructure with `status`; it does not add a separate
  `store` block. A home-mode store failure appears in its validation findings
  as `store_dir_unreadable`, except when the missing directory is explained by
  the error-tier `store_key_changed` finding, which names both keys, the record
  count, and the `ahm store adopt --from <old-key>` repair. The command exits 1
  for either finding. It also
  reports the error-tier `task_record_outside_bucket` finding for a task record
  outside the three buckets in the ahm-owned state directory that contains the
  records root, and exits 1 for it.
- Reports the effective `strict_acceptance` boolean and the resolved
  `records_mode` (`project` or `home`). `strict_acceptance` is `none` in text
  and `null` in JSON/plain when the committed configuration was not read — an
  uninstalled or corrupt-metadata project, or a records-only `--project`
  selection. `records_mode` is `none`/`null` only when the project is not
  installed.

### `init`

Creates ahm-owned workflow state when it is absent and reconciles it when it
is present.

**Guarantees:**

- A repository with no `.ahm/config.json` is a new project, and a new project
  keeps its task records in the user-level store. The run writes
  `tasks_location: home` into the configuration it creates and prepares the
  store: the record directories, the generated task indexes, and the store's
  managed `.gitignore` under the store's directory for the project, plus the
  store's `project.json` state file, which records the task ID marks the records
  present imply — the next top-level task ID and each parent's highest child
  letter — and its identity in `<store>/registry.json`.
  Neither store file is listed in the result, because they are store state
  rather than reconciled workflow files.
- A new project whose root holds `.git` needs Git to read that repository: an
  unreadable one fails (exit code 1) rather than deriving a different store key,
  because identity comes from the selected Git remote (`origin`, or the only
  remote when there is one). A root with no `.git` uses
  the path rule and reads no Git.
- A repository that already has a configuration keeps the mode it names: a
  configuration without a `tasks_location` key — every repository that predates
  the store — keeps its records in the project, and `init` leaves the file
  byte-identical. In `project` mode it creates the `.ahm/tasks/` record
  directories and the generated indexes under the project root instead of the
  store's.
- In both modes it writes the committed `.ahm/config.json` and the managed
  `.ahm/.gitignore` when they are missing. The committed `.gitignore` lists the
  generated task indexes and the records lock in `project` mode, and only the
  temp-file pattern in `home` mode, where the task indexes and the lock live in
  the store.
- Creates no `docs/adr/` directory or ADR index when the project has no ADR
  records. The first `ahm adr create` creates the directory, and the index is
  generated only when at least one ADR record exists. An index left by an
  earlier release is left untouched.
- There is no `--tasks-project` flag. A new repository that wants its records in
  the project runs `ahm store migrate --to project`, which writes the mode and
  needs no preceding `ahm init`.
- The store must be writable, because the run records the project in the store
  registry: a store that cannot be written exits 1 and names the path, at the
  first write that fails. A store root that cannot be created fails before
  anything is written; a store whose state cannot be written fails after the
  project's own files are installed.
- Rewrites an ahm-owned file only when its bytes differ from what ahm owns, so
  an up-to-date repository is left untouched and a repeated run writes nothing.
- Drops obsolete ahm-owned configuration keys (`taskWork`,
  `default_work_agent`, `projectDocs`, `research`) and discards `files`
  ownership hashes for the retired managed files and generated-index paths it
  knows about. Other unknown metadata, including any other `files` entry, is
  preserved.
- Never creates, overwrites, or removes project-owned `AGENTS.md`.
- Refuses a repository whose metadata is still `.agents/ahm.json` and names
  `v1.1.0`, the final v1 release, as the release to upgrade with first. A
  repository that also holds `.ahm/config.json` is managed: the v1 migration
  wrote the config after moving the records, so the legacy file is stale.
- `--dry-run` previews every write without touching the filesystem, the store
  directory included.

### `label`

Manages the project-owned label catalog at `.ahm/labels.json`. The catalog is
optional, committed, and advisory: task labels remain valid without a
definition, and `ahm init` never creates, rewrites, or removes it. A malformed
catalog is a workflow validation error. See
[ADR 036](../../adr/036-add-an-authored-task-label-catalog.md).

The command group has two operations: `label init` bootstraps or extends the
catalog from current usage, and `label rename` retires a defined label across
every bucket. Both are checkout-scoped and refuse `--project`. Neither performs
a network or Git ref operation.

### `label init`

Creates or extends `.ahm/labels.json` from the labels task records use plus the
defaults `type:task` and `area:unknown`.

**Guarantees:**

- Preserves every existing definition, its description, and its position.
  Missing names are appended in sorted order, so a repeated run is idempotent
  and reports the file unchanged.
- Reads task records from the resolved layout in both project and home modes,
  but always writes the catalog in the project checkout. It never creates a
  catalog in the home store.
- Skips a used label whose name the catalog cannot store and warns with the
  label and its record count. The record is left untouched and the label stays
  used-but-undefined for `doctor` to report.
- A real run takes the record lock while it reads task usage and writes the
  catalog, so the seed cannot change between the scan and the write.
  `--dry-run` takes no lock.
- An unreadable records root or task bucket exits 1 and writes no catalog.
  Individual task files that cannot be parsed warn, are skipped, and leave the
  readable records to seed the catalog.
- Never rewrites a task record, regenerates an index, or calls `ahm init`.
- A malformed catalog is an error: the command exits 1 and leaves the file
  byte-identical.
- `--dry-run` computes the same merge and report without writing the catalog or
  taking the record lock.
- Refuses `--project` with the standard checkout-required usage error (exit 2).
- Text output prints one action line naming the catalog (`created`, `updated`,
  or `unchanged`, or `would ...` under `--dry-run`), one `add <label>` line per
  added definition, and a final `total:` count. `--json` and `--plain` emit
  `path`, `dry_run`, `created`, `added` (always an array), and `total`.

For example:

```text
created .ahm/labels.json
  add area:cli
  add area:unknown
  add type:task
total: 3
```

### `label rename <old> <new>`

Retires a catalog-defined label by rewriting every task record that carries it
and updating `.ahm/labels.json`.

**Guarantees:**

- Requires an existing catalog and a defined `old` label, except for the
  already-renamed no-op below. A missing catalog or a used-but-undefined `old`
  label is a usage error (exit 2) naming `ahm label init`; define or seed the
  label first. Both names must satisfy the catalog name rules, and `old` and
  `new` must differ.
- Rewrites every matching record in the active, completed, and cancelled
  buckets. The first resulting `new` label keeps its position, later `new`
  copies collapse, every other label keeps its order, and records without
  `old` are not rewritten. Each rewritten record receives an `updated`
  timestamp and is written atomically.
- Writes records first, the catalog second, and regenerates indexes last. When
  `new` is not defined, the old definition keeps its position with the new name
  and the old description. When `new` is already defined, its definition and
  description win and the old entry is removed.
- A defined-but-unused label changes only the catalog. A rename with no records
  to change still regenerates indexes, so a retry after an interruption finishes
  the work. The already-renamed state — `old` absent, `new` defined, and no
  record carrying `old` — reports no work and regenerates indexes.
- In home mode the command rewrites the shared store backlog, warns that those
  records are shared across branches, and leaves the catalog in the project
  checkout. It never writes a catalog into the store.
- A malformed catalog exits 1 before any record or catalog write. An
  unreadable records root or any task record that cannot be parsed also exits 1
  before writing, because the command cannot prove it found every record
  carrying `old`. `--dry-run` takes no record lock and writes no records,
  catalog, indexes, or lock directory; it still validates and reports the same
  planned changes.
- Text output prints `rename <old> -> <new>` (or `would rename ...`), one
  `records:` count, one indented line per changed record, and a `catalog:`
  action (`updated`, `unchanged`, or `would update`). `--json` and `--plain`
  emit `old`, `new`, `catalog`, `dry_run`, `changed`, `catalog_changed`, and
  `records` (always an array). `changed` is true when at least one record or the
  catalog changes (or would change under `--dry-run`); it is false for the
  already-renamed no-op.

For example:

```text
rename area:cli -> area:command-line
records: 2
  .ahm/tasks/active/001.md
  .ahm/tasks/completed/002.md
catalog: updated .ahm/labels.json
```

### `store`

Manages the user-level store's location, registry, and records layout; it does
not manage record contents. See
[ADR 029](../../adr/029-scope-ahm-store-to-mapping-and-layout-not-record-contents.md).

**Scope:**

- In scope: observing and recording a project's store location (`store path`),
  moving records between the project and store layouts (`store migrate`),
  moving a named stale home-store entry's records into the current key
  (`store adopt`), removing a registry entry or a recorded path
  (`store unregister`), read-only store inspection (`store list`), and registry
  maintenance that never touches records. A store-scoped check is accepted in
  principle; it is not implemented yet.
- Out of scope: `export`, `import`, `purge`, and anything else whose primary
  effect is on record contents. Moving or backing up a backlog between machines
  is a separate product question (task 256).
- No store command creates, removes, or transforms record content; the only
  change one makes to records is relocating them between two home-store project
  directories (`store adopt`) or between the two layouts (`store migrate`).

### `store list`

Lists every project the store holds. It is read-only and root-optional: it reads
the store root and its registry and writes nothing, so it needs no project and
runs from any directory. This is the deliberate contrast with `store path`:
`path` observes and records the current project, `list` reports what is already
registered.

**Guarantees:**

- The store root is `~/.ahm`, or `AHM_HOME` when it names an absolute path; the
  listing names the root it read. A relative `AHM_HOME` is a usage error (exit
  code 2), and an `AHM_HOME` that exists and is not a directory exits 1.
- Every registry entry is reported by key, sorted: its `kind` (`remote` or
  `path`), the store directory that holds its records, the recorded paths, its
  `created` time (when recorded), and `migrated_from` when a relocation
  recorded one: a layout name after `store migrate`, or the source key after
  `store adopt`.
- Each recorded path is marked `exists` or `missing`, and an entry whose store
  directory is gone is marked the same way, because a stale mapping is the
  failure the command exists to surface. `store unregister` is the remedy.
- Each entry reports the number of task records in its store directory. The
  count is read from the project's buckets on every invocation; an entry with a
  missing or empty store directory reports zero. There is no flag and no cache.
- Paths under the user's home are abbreviated to `~` in text output, matching
  `store path`. Remote spellings are printed in the same credential-free form
  `store path` persists, so a hand-edited registry entry cannot leak a
  credential either.
- The command creates no store, registry, state file, or store directory, and
  takes no store-state lock. A registry with no entry, or a store root that does
  not exist, is an empty listing.
- A registry entry that names an unusable store directory (an empty or `..`
  segment) is refused with an error rather than read, matching how the store
  resolves a project's directory.
- `--root` and `--project` are both refused with a usage error (exit code 2):
  the command reports the whole store from any directory, so a checkout root and
  a single-project selector have no meaning here rather than being ignored.
- `--json` and `--plain` emit `root` and an `entries` array; each entry carries
  `key`, `kind`, `dir`, `dir_exists`, `remotes` (when recorded), `paths` (each
  `path` with `exists`), `created` (when recorded), `migrated_from` (when set),
  and `records`. Absolute paths are emitted verbatim; text output abbreviates
  the home prefix.

### `store adopt --from <key>`

Moves a named stale home-store project key's task records into this checkout's
current key. It is the repair for the error-tier `store_key_changed` finding
when adding, removing, or repointing a remote changes the derived key.

**Guarantees:**

- `--from` is required and must name an exact registered source key. The
  command never infers a source: `ahm store list` is the discovery surface. An
  empty `--from` or an extra argument is a usage error (exit code 2), and the
  current key is refused as a source.
- The command is project-scoped and home-mode only. It refuses `--project` and
  an unmanaged `--root`; a project-mode repository exits 1 with
  `ahm store migrate --to home` as the remediation. A Git checkout without
  `.ahm/config.json` resolves home and may adopt.
- The source entry must claim this checkout's symlink-resolved path. A key that
  does not is refused, so an unrelated backlog is never pulled in.
- The command resolves both store directories, takes both record locks in
  sorted path order, and re-reads the registry, state files, records, and
  conflicts under them. A dry run takes no lock.
- Each record is read, written atomically into the current key's directory, and
  removed from the source only afterwards, never renamed. An interrupted run is
  finished by repeating the same command; an identical destination record is
  left untouched.
- The current key's registry entry survives. A missing destination entry is
  created with the current key's kind and directory and inherits the source
  `created`; an existing entry keeps its `created`. The source `remotes` and
  `paths` are folded in, the current remote spelling and resolved path are
  recorded, `next_id` and `child_suffix_marks` are merged by maximum, and
  `migrated_from` names the source key.
- The destination entry and `migrated_from` are written before destination
  index regeneration. Destination task indexes and the destination store
  `.gitignore` are written, source task indexes are removed, and the source
  entry is deleted last. The source store directory and its `project.json`
  remain. Adoption does not rewrite `.ahm/.gitignore` or `docs/adr/index.md`.
- A destination record with the same relative path and different bytes, or the
  same ID in another bucket, is refused (exit code 1) with both paths named.
  `--force` overwrites the first and moves the second beside its duplicate ID;
  a record is never left in two places. A destination store directory that
  another registry key claims is refused with no override.
- A source entry with no records is finished only when the destination holds
  records, the source has a state file, or the destination's `migrated_from`
  names the source. Otherwise the command reports `no work` and leaves the
  registry alone. A source entry already unregistered, with matching
  `migrated_from` and an empty fallback directory, also reports no work.
- After a successful real run, the command warns when other registry entries
  still claim this checkout and hold records; detection does not report them
  once the current key has records.
- `--dry-run` runs the same planning pipeline, including conflict checks and the
  destination index preview, but writes nothing and creates no store
  directory, state file, index, or lock.
- Unlike other store commands, the report and refusal messages render paths
  relative to the store root (`store:projects/<dir>/tasks/...`) because both
  ends are store project directories. `store migrate` keeps its
  project-directory-relative rendering.
- `--json` and `--plain` emit `from`, `to`, `moved` (source and destination
  pairs), `written`, `removed`, `unregistered` (when this run deleted the entry,
  or would on a preview), and `dry_run` on a preview. Text prints the same
  actions; a run with nothing to do prints `no work: no records remain under
  <key>`, and a source with no records but move evidence prints `adopt no
  records from <from> to <to>` followed by the cleanup and unregister lines.

### `store path`

Prints the resolved home-store location for this project: the store root, the
project key, and the records directory
(`<root>/projects/<dir>/tasks`). The command resolves this location even when
the repository currently keeps records in the project.

**Guarantees:**

- The store root is `~/.ahm`, or `AHM_HOME` when it names an absolute path. A
  relative `AHM_HOME` is a usage error (exit code 2), and an `AHM_HOME` that
  exists and is not a directory exits 1.
- The key is derived per command and never stored in the project. With a Git
  remote it is the canonical form of the selected remote — the lowercased
  `host/owner/repo` form, with scheme, userinfo, default port, trailing `.git`,
  and trailing slash removed, and non-default ports kept. A repository whose
  only remote is not `origin` uses that remote; several remotes without an
  `origin`, a remote that names no URL, a `file://` remote, a local-path remote,
  and no remote at all fall back to the SHA-256 of the symlink-resolved project
  root. Credentials are never included in the key or persisted.
- Identity uses the project root's own `.git`. An accepted root whose own
  directory holds no `.git` — a directory managed by `.ahm/config.json` alone,
  for example — always uses the path rule, so it never inherits the remote of
  an enclosing repository.
- A root that holds neither `.git` nor `.ahm/config.json` exits 1 with an error
  naming the directory and the remediation (`ahm init`), instead of deriving a
  path key and registering a phantom entry and store directory that nothing
  clears. `store path` observes a managed project, so a `--root` at a bare
  repository, or at a subdirectory that holds neither, is refused rather than
  path-keyed. A Git checkout not yet initialized by `ahm init` (a root
  with `.git` but no `.ahm/config.json`) and a directory managed by
  `.ahm/config.json` alone both record normally, and `--dry-run` reports the
  same refusal without writing. Under `--project`, the command reports a
  registered project from the registry and applies no such guard.
- A root that holds `.git` but that Git cannot read (git is missing, or the
  repository is broken or unreadable) exits 1 instead of falling back to the
  path rule, because a silent fallback would resolve a different key.
- Two clones, and a linked path, of one project report the same key and
  directory when they resolve to the same project key. Path-keyed projects at
  different roots resolve to different keys and directories.
- The command records the project in `<store>/registry.json`, and its state in
  `<store>/projects/<dir>/project.json`, unless `--dry-run` is given; both are
  written only when their bytes change, so a repeated run rewrites nothing. An
  unknown store format version is refused with exit code 1. The only other path
  the command touches is the store-state lock at `<store>/.lock/store-state`,
  which it creates and releases, so the store root must be writable even when
  no bytes change.
- The project state file holds the store format version, and the task ID marks
  once recorded: `next_id` for the top-level numbers and `child_suffix_marks`
  for the child letters. The command records the values it read and never lowers
  them.
- `--json` and `--plain` emit `root`, `key`, `kind` (`remote` or `path`), and
  `records`; text output abbreviates the user's home directory to `~`.
- With the global `--project <selector>`, the command reports the selected
  project's store location instead of this checkout's, resolving it from the
  registry alone; `--root` must not be set. See the
  [global contract](global-contract.md) for the selector rules.

### `store unregister`

Removes the current project's entry from the store registry, or one recorded
path from its entry. It edits the registry mapping only.

**Guarantees:**

- By default it removes the whole entry for the current project; `--path <path>`
  removes one recorded path from the entry and leaves the entry and its other
  paths in place. The two are separate modes, because removing a path must not
  drop the project's mapping and removing an entry must not depend on a path.
- `<path>` is matched against the entry's recorded paths, which are absolute and
  symlink-resolved; a trailing separator or a redundant `.` does not hide a
  match.
- The registry is derived data, so removing an entry is recoverable: a later
  `store path` in the same project re-registers the same key and directory.
- The command never deletes a task or ADR record, and never deletes a store
  directory; an orphaned project directory is left for separate cleanup.
- Unregistering a project that is not registered, or a path the entry does not
  record, exits 1 and names it rather than reporting a silent success.
- The registry write holds the same store-state lock as every other store write.
- `--dry-run` reports the entry and paths that would be removed and writes
  nothing; it takes no lock.
- `--json` and `--plain` emit `key`, `kind`, `entry_removed`, `paths_removed`,
  and, for a single-path removal, `remaining_paths`; `dry_run` is set on a
  preview. Text output prints the same removal and abbreviates a path under the
  user's home to `~`. No remote spelling or credential is printed.
- With the global `--project <selector>`, the command unregisters the selected
  project instead of this checkout's, resolving it from the registry alone, so a
  stale entry whose checkout is gone can still be cleared; `--root` must not be
  set. See the [global contract](global-contract.md) for the selector rules.

### `store migrate --to home|project`

Moves this project's task records between the project and the user-level home
store. It is the only command that moves a record between the two layouts;
`store adopt` moves records between two home-store project directories, and
`task status` moves a record between buckets inside one layout.

**Guarantees:**

- `--to` is required and names the destination. The direction is never inferred
  from the current configuration, so repeating the command after an interrupt
  finishes the move it started. A missing or unknown `--to` is a usage error
  (exit code 2).
- A repository with no configuration names no layout, so it takes the full move
  in either direction and writes the mode `--to` asks for: `--to home` sets a new
  project up in the store, and `--to project` keeps a new project's records in
  the project. The configuration is written even though no record moved, because
  the run is what commits the layout.
- Each record is read, written atomically into the destination, and removed from
  the source only afterwards. Nothing is renamed, so the move works when the
  store and the project are on different volumes, and a crash or an interrupt
  leaves the record on both sides; re-running the command completes the move and
  leaves a record that already arrived byte-identical, modification time
  included.
- Every read whose failure would leave the move owing a file it cannot write —
  the committed configuration, and the store state and registry it records —
  happens before the first record moves, so a precondition that cannot be met
  (an unreadable configuration, a store file a newer ahm wrote) fails with the
  records still in their source layout. A failure after that point leaves the
  move finishable by running the same command again.
- The whole move holds the record-mutation lock of the layout the configuration
  currently names, which is the lock every other command serializes on. The
  configuration flips only at the end of the move, so the lock stays the one
  every other command takes for as long as the move writes anything.
- The committed `tasks_location` key names the destination, and is written in
  both directions, so a repository moved back to the project keeps the project
  layout even once a configuration without the key defaults to the store. It is
  written last of all, after the source's derived files are gone: it is the
  move's commit point, and until it lands a repeated command continues the same
  move instead of treating it as finished. A move that stops at that point
  leaves the records in the destination while the configuration still names the
  source, so `status`, `doctor`, and the record commands read a layout the
  records have left and report an empty backlog; `git status` shows the
  deletions or additions, and re-running the same command finishes the move.
- The managed `.gitignore` of the destination layout is rewritten for the new
  mode, and a move into the store writes the store's `.gitignore` beside the
  records. The store's file covers the generated indexes, the lock, the state
  file, and temp files; the committed `.ahm/.gitignore` keeps only the `*.tmp`
  pattern in home mode, because the atomic rewrite of `config.json` is the one
  ahm write that stays in the project.
- Generated indexes are regenerated on the destination side; the committed
  ADR index stays under the project root when the project has ADR records, and
  the source's generated task indexes and the empty records tree they leave are
  removed with the records. Those removals happen before the committed
  `.gitignore` stops ignoring them; a run that finds nothing to move but such
  leftovers still removes them.
- The store's task ID marks are initialized from the records present, so a
  record deleted after the move cannot have its number or letter reissued.
- The move is recorded in the store registry entry as `migrated_from`, naming
  the layout the records came from. A move out of a store this machine has no
  state file for — a fresh clone, say — records nothing: it creates no registry
  entry and no store state file, because it has nothing observed to record.
- Records moving out of the project are refused (exit code 1) when Git reports
  record content only the working tree has: a modified, staged, or untracked task
  record is named, because the move deletes it and only committed content is
  recoverable afterwards. Generated indexes and other files in the records tree
  are not named. `--force` moves such records anyway. A deletion relative to
  `HEAD` is not such a change: the deleted content is in Git's history or already
  in the destination, and a half-finished move leaves exactly that behind.
- A destination that already holds the arriving record's identity is refused
  (exit code 1) in both directions, with both paths named: a record with
  different bytes under the same name, or a record wearing the same ID in
  another bucket, which would survive the move as a duplicate. The resume case
  is always byte-identical, so neither is one. `--force` moves the source record
  anyway, overwriting the first and duplicating the second.
- A destination store directory that `registry.json` registers to a different
  project key is refused (exit code 1) with both paths named, so two projects'
  records never share one directory. This refusal has no override: a store
  directory registered to another key is a misregistration to repair, not a risk
  to accept.
- A root whose own directory holds no `.git` is moved without the Git check:
  there is no project history to protect and no Git to ask.
- `ahm` never stages, commits, or moves `HEAD`. The project-side deletions or
  additions the move leaves are printed as the commit list for the user to
  review.
- `--dry-run` previews the record moves, the committed configuration and
  `.gitignore` writes, the destination indexes, the source index removals, and
  the commit list. It writes nothing, takes no lock, creates no store
  directory, and does not list the store's own `project.json` and
  `registry.json` bookkeeping. It reports the refusals a real run would hit.
- `--json` and `--plain` emit `to`, `moved` (source and destination pairs),
  `written`, `removed`, `dry_run` (dry runs only), and the `deletions` or
  `additions` commit list. Text output prints the same actions, one per line,
  and abbreviates no path: a store path renders relative to the store project
  directory, such as `store:tasks/active/001.md`. This differs from
  `store adopt`, whose paths are relative to the store root because both sides
  are store project directories.
- A repeated run whose records already live in the destination — a repository
  whose configuration names it — reports no work
  and writes nothing, unless it finds the source's generated indexes or empty
  records directories still there, which it removes and reports.

### `index`

Regenerates all generated indexes from source records: the task index and its
bucket indexes, plus `docs/adr/index.md` when `docs/adr/` holds at least one
ADR record. With no ADR records, `ahm` creates no ADR index and leaves any
existing one untouched. Also removes stale
`.tmp` files older than five minutes from the project's `.ahm/` state
directory and, in home mode, the store project's state directory, including
leftovers from an interrupted write; a cleanup failure warns instead of
failing the command. It never scans the whole repository or store root.

**Guarantees:**

- Deterministic sort order.
- Never edits source records.
- `--dry-run` previews index writes and removes nothing, including stale
  `.tmp` files.
