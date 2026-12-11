# Architecture

`ahm` is a single-binary Go CLI. It manages a repository's project workflow
state and its optional user-level home store. The project root owns committed
configuration at `.ahm/config.json` and ADRs under `docs/adr/`; the resolved
records root owns task records and their generated indexes. In project mode
those records are ordinary tracked files under `.ahm/`; in home mode they are
machine-local files in the store. `ahm` reports live repository state,
validates workflow health, and regenerates deterministic indexes. A repository
still on the retired `.agents/ahm.json` layout is refused by root detection
rather than half-adopted.

## System Boundaries

- `ahm` owns workflow installation and reconciliation, validation, task/ADR
  lifecycle commands, and generated indexes.
- Target repositories own their source code and project-specific `AGENTS.md`.
  `ahm` does not patch source files, commit, create PRs, or run implicit git
  operations. Workflow commands read and write task records and generated
  indexes under the resolved records root, and ADRs under `docs/adr/`, without
  moving `HEAD`, staging files, writing the project index, or modifying
  project-owned files. `store migrate` is the command that moves task records
  between the project and the store — as files, never as a Git operation: it
  reads Git only to derive identity and to check for uncommitted record
  changes. `store adopt` moves records between two home-store project
  directories after a derived key changes; it is store-only and also uses no
  network or ref operation.

## Compatibility Surfaces

- CLI command names, flags, aliases, exit codes, help text, and output modes.
- Text, JSON, and plain output shapes, including validation finding codes.
- `.ahm/config.json` metadata fields and compatibility.
- Task and ADR record formats and generated index formats.
- Install reconciliation behavior, including project-owned `AGENTS.md`
  behavior and the retired-file ownership boundary.
- Atomic write guarantees and stale temp-file cleanup.
- Home-store resolution: the `tasks_location` mode, the derived project key and
  registry mapping, the `store path`, `store list`, `store unregister`,
  `store adopt`, and `store migrate` command surface with its exit codes and
  refusals, the `store:<path-relative-to-store-project-directory>` display
  convention (for example, `store:tasks/active/001.md`), and adoption's
  store-root-relative report and refusal paths
  (`store:projects/<dir>/tasks/...`).
- The label catalog at `.ahm/labels.json`: its path and versioned JSON schema,
  strict decoding, the advisory `task_label_unknown`,
  `label_catalog_malformed`, and `label_description_missing` findings, the
  catalog fields on `task labels`, `label init` merge and dry-run behavior,
  and `label rename`'s records-first, catalog-second, indexes-last rewrite
  with its retry guarantees.
- The read-only cross-store task view (`task list --all-projects`, `task ready
  --all-projects`): project-qualified IDs, `--fields`, deterministic ordering,
  and warning behavior for missing or unreadable stores.
- Go module version, local tool versions, CI, and release packaging.

## Module Map

Files are grouped by responsibility. The source tree is the authoritative
location map; this section describes what each group does.

| Group | Location | Responsibility |
| --- | --- | --- |
| Entrypoint | `cmd/ahm/main.go` | Binary entrypoint. |
| CLI wiring | `internal/ahm/cli.go` | Cobra root command, global flags, command registration. |
| Root detection | `internal/ahm/root.go` | Repository root discovery from `.git` or `.ahm/config.json`, and refusal of the retired `.agents/ahm.json` layout. |
| Infrastructure | `internal/ahm/lock.go`, `write.go`, `fsync_unix.go`, `fsync_windows.go`, `git.go`, `identity.go`, `store.go`, `path.go`, `output.go`, `workflow_paths.go`, `recordcache.go`, `metadatacache.go`, `markdown_sections.go` | Atomic writes, write containment, and their directory sync, repo-local locks, Git environment isolation, remote and worktree reads, project identity derivation and home-store resolution, path helpers, shared output emitters, resolution of the project and records roots, per-command record and configuration read reuse, and Markdown heading-section lookup. |
| Store migration | `internal/ahm/store_migrate.go` | `store migrate`, the one command that moves task records between the project and the store: the resumable read-write-remove move, the precondition reads that precede it, the destination-key, divergent-record, and uncommitted-change refusals, and the configuration, `.gitignore`, index, task ID mark, and registry writes the move owes. Its shared helpers also serve adoption. |
| Store adoption | `internal/ahm/store_adopt.go` | `store adopt --from <key>`: the project-scoped repair for a changed derived key. It validates home mode, the exact source key, the source path claim, and the destination collision; holds both record locks in sorted order; moves records copy-before-remove; merges the destination registry entry and task ID marks; writes destination task indexes and the store `.gitignore`; removes source indexes; and deletes the source entry last. The source directory and `project.json` remain. |
| Store registry | `internal/ahm/store_unregister.go` | `store unregister`: the whole-entry and single-path registry removals, the read-modify-write under the store-state lock, and the report the change prints. It edits the registry mapping only, never a record or a store directory. |
| Store listing | `internal/ahm/store_list.go` | `store list`: the read-only registry inventory — each project's store directory, recorded paths with existence marks, and record counts read from its buckets — and the text, JSON, and plain report it prints. It takes no lock, writes nothing, and needs no project root. |
| Install | `internal/ahm/install.go` | `init` create-or-reconcile, metadata (including the `tasks_location` mode, which a new project writes as `home`), the managed `.gitignore` of every layout the mode owns, the store observation a new project records, and generated index writes. |
| Status & prime | `internal/ahm/status.go`, `prime.go` | `status`, `doctor`, and the `prime` state report. |
| Validation | `internal/ahm/validation.go`, `validation_report.go`, `validation_storage.go`, `validation_tasks.go`, `validation_buckets.go`, `validation_deps.go`, `validation_adrs.go`, `validation_indexes.go`, `validation_links.go` | Workflow validation: the check scopes and entry points, the shared report type and findings rendering, and the per-concern validators for storage and metadata, task records, buckets, duplicate IDs and titles, dependencies, ADRs, generated indexes, and Markdown links. |
| Tasks | `internal/ahm/tasks.go`, `task_commands.go`, `task_create.go`, `task_import.go`, `task_edit.go`, `task_edit_acceptance.go`, `task_id_counter.go`, `task_list.go`, `task_all_projects.go`, `task_status.go`, `task_find.go`, `task_enum.go`, `task_comment.go`, `task_deps.go`, `task_acceptance.go` | Task model, parsing, rendering, all lifecycle commands, dependency management, acceptance checking, the store's task ID marks, and the read-only cross-store listing over the store registry. |
| Labels | `internal/ahm/label_catalog.go`, `label_commands.go`, `validation_labels.go` | The project-owned label catalog: strict model and name validation, atomic reads and writes, the `label init` bootstrap and merge, the `label rename` record/catalog/index rewrite and retry behavior, and the unknown-label, malformed-catalog, and missing-description findings. |
| ADRs | `internal/ahm/adrs.go`, `adr_commands.go` | ADR model, parsing, lifecycle commands. |
| Indexes | `internal/ahm/indexes.go` | Task and ADR generated index rendering. |
| Version | `internal/version/version.go` | Binary version injected by release builds. |

## Architectural Invariants

- Writes are explicit and use the atomic temp-file-then-rename path in
  `internal/ahm/write.go`, which syncs the temp file and then its parent
  directory.
- Every workflow record, index, and configuration write goes through
  `writeOwned`, which refuses a target outside the owned roots (the project
  root, and the store's project directory when records live in the store).
  `writeFileAtomic` guarantees atomicity only; containment lives in
  `writeOwned`. Two writers stay outside it by design: the lock protocol writes
  its owner token inside the lock it just created, and `store path`,
  `store unregister`, `store migrate`, `store adopt`, and a home-mode `ahm init`
  write the store's registry directly — all but `store unregister` also record
  their own observation of `project.json` — because the registry always sits at
  the store root, outside every owned root, and a resolved `storePaths` is what
  names it.
  The state file is inside an owned root only when the records live in the
  store. The task ID marks in that same state file are written by
  `task create`, `task import`, `ahm init`, `store migrate`, and `store adopt`,
  which do hold the resolved paths, so they go through `writeOwned`. The lock
  protocol also owns the lock directories it creates: the record lock's
  directory beside the records root, and the store-state lock's directory at
  the store root, beside the registry that lock serializes.
- The label catalog at `.ahm/labels.json` is project-owned and checkout-scoped
  in both record layouts. It is advisory, is not managed by `ahm init`, and is
  never written into the home store. `label rename` writes every affected task
  record atomically first, the catalog second, and regenerated indexes last;
  that order leaves the old definition available when record writes are
  interrupted and makes a rerun after the catalog update a no-op plus index
  regeneration. A malformed catalog is refused before any record write.
- Records move between the project and home layouts only through `store
  migrate`, and only in the direction `--to` names: the layout the configuration
  currently names is never the evidence for a direction. Home-to-home
  relocation after a key change happens only through `store adopt`, which names
  the exact source key and requires the source entry to claim this checkout.
  Each record is read, written atomically into the destination through
  `writeOwned`, and removed from the source only
  afterwards, because the store and the project may not share a filesystem, so
  the move is resumable and idempotent by construction. Every read whose failure
  would leave the move owing a file it cannot write — the committed
  configuration, and the store state and registry it records — happens before
  the first record moves, so a precondition that cannot be met leaves the
  records where they are; a failure after that point (an unreadable ADR tree,
  say) leaves the move finishable by running the same command again. The
  committed `tasks_location` key is written last of all, after the records and
  the source's derived files are gone: it is the move's one commit point, so
  until it lands the configuration still names the source layout, a repeated
  command takes the same path again, and the lock this run holds stays the lock
  every other command takes. The source deletions are direct `os.Remove` calls
  on paths built from the source layout's own accessors — the task scan's record
  paths, its generated index paths, and the records directories the move emptied
  — which confines them by construction. Every write the move makes still goes
  through `writeOwned`, including the managed `.gitignore` of either layout and
  the task ID marks in the store's state file; the migration's own observation
  of that state file and of the registry stays the direct `writeFileAtomic` the
  bullet above describes. The move refuses a destination store directory the
  registry registers to another project key, refuses a destination that already
  holds the arriving record's identity — different bytes under the same name, or
  the same ID in another bucket — and refuses to delete records whose content
  exists only in the working tree, asking Git through one read-only
  `git status --porcelain` on the records root. The store-directory refusal is
  a misregistration to repair rather than to force past; the other two apply to
  both directions and to a move out of the project respectively, and `--force`
  overrides them. Adoption follows the same copy-before-remove and conflict
  rules. It acquires both store directories' record locks in sorted path order,
  writes the destination entry before destination index regeneration, deletes
  the source entry only after the destination indexes and source cleanup are
  written, and retains the source directory and `project.json`. Its only
  store-root write is the registry, and it never touches the project worktree;
  a missing source entry is accepted only when the destination's
  `migrated_from` names it and the fallback source directory is empty.
- A repository has two roots: a project root that owns `.ahm/config.json` and
  `docs/adr/`, and a records root that owns task records and their generated
  indexes. `docs/adr/` is created by the first ADR write; `init` and `prime`
  do not create an empty one. `workflow_paths.go` is the single definition of
  both, and every task record path is derived from it rather than joined onto a
  root at the call site.
- The committed `tasks_location` key selects the layout: `project` keeps the
  records in the project, `home` resolves the store and puts the records, their
  generated indexes, the managed `.gitignore`, and the lock in the store's
  directory for the project. A missing key means `project`, so every repository
  that predates the store keeps its records in the project. A repository with no
  configuration at all is a new project: it resolves as `home`, and `init`
  writes that key. The store is resolved only when the configuration resolves
  to `home`, so a project-mode repository never reads Git and never fails
  because the store is unavailable. A home-mode project whose root holds `.git`
  needs Git to read that repository, because its key comes from the remote Git
  selects (`origin` when present, otherwise the only remote); a root with no
  `.git` uses the path rule and reads no Git.
- Record paths in findings, error messages, index listings, directory labels,
  and lock errors render through `displayPath`
  (`store:<path-relative-to-store-project-directory>` in home mode, such as
  `store:tasks/active/001.md`, and repository-relative in project mode).
  Two cases render through `storePaths.displayPath` instead, relative to the
  store root: `store adopt`'s report and refusal messages
  (`store:projects/<dir>/tasks/...`), because both sides are store project
  directories; and a non-directory component at or above the store project
  directory that blocks the records root (for example, `store:projects` or
  `store:projects/<dir>`). The JSON record path and the dry-run previews render
  through `recordPath`: the same store-relative display in home mode, and the
  record's own absolute path with forward slashes in project mode on every
  platform, so one payload never mixes separators. This is the one project-mode
  payload canonicalized rather than byte-identical for existing repositories
  (ADR 031). An operating-system message keeps its own text.
- Cross-store task listings (`task list --all-projects`, `task ready
  --all-projects`) are read-only projections over the store registry. They
  resolve each registered project's store directory and read its records
  without a checkout, Git command, lock, write, or index regeneration. Missing
  or unreadable stores warn and are skipped; relationships (`depends_on`,
  `parent`, children) are resolved inside one project only. See ADR 033.
- Home mode never reissues a task ID while the store's state file survives:
  the store persists high-water marks in its project state file, beside the
  records — `next_id` for the top-level numbers, and `child_suffix_marks`, one
  highest letter per parent, for the child letters — and allocation follows the
  higher of the mark and the records present, so a hand-deleted record does not
  return its number or letter to the pool. The marks only ever move up: the
  store-state lock serializes the writers — `task create` under the record lock
  and the `store path` observation — so neither can compute its write from a
  mark the other has already raised, and both still re-read the file and keep
  the higher value, which holds the line against a writer that does not take the
  lock. The residual hole is the state file being lost, which leaves the records
  present as the only evidence. `ahm init` records the marks the records present
  imply. Project mode keeps the number and letter scans and does return a
  hand-deleted record's ID to the pool: Git history is the evidence that the ID
  was spent, not something ahm reads before allocating.
- Cross-process workflow mutations that require read-compute-write consistency
  use repository-local locks beside the records root (`.ahm/.lock/` in project
  mode), so two clones that share a store serialize on one lock. The store's
  registry and project state writes serialize on a second lock,
  `<store>/.lock/store-state`, at the store root, because the registry is
  machine-wide and a per-project lock cannot serialize it. The record lock is
  always acquired first, and no command takes the record lock while holding the
  store-state lock, so the two never deadlock. Adoption is the one command that
  holds two record locks: it acquires the source and destination locks in
  sorted path order and releases them in reverse, so concurrent adoptions
  cannot deadlock. Read-only commands and `--dry-run` take no lock, so a preview
  still creates no store.
- Generated indexes are deterministic; sort output consistently and keep index
  generation centralized.
- Post-mutation index generation and workflow validation may reuse a complete
  freshly parsed task set. Partial task parses and standalone `status`/`doctor`
  validation retain independent disk reads so validation findings stay intact.
- Record reuse across steps goes through an explicitly passed `recordCache`
  scoped to one command, never a process-lifetime cache. Every command still
  reads each record from disk, so standalone `status`/`doctor` keep detecting
  out-of-band edits and stale indexes. Any write made while a cache is live must
  be reported to it, or a later read in the same command sees pre-write bytes.
- Committed configuration is memoized the same way, through a `metadataCache`
  keyed by root on the `app` for one command, so every reader and validator in
  one run observes a single `.ahm/config.json` even if the file changes
  mid-run. A command that writes the configuration invalidates the entry, so a
  later read in the same run observes the write rather than the value read
  before it.
- `AGENTS.md` is project-owned. Never treat a project `AGENTS.md` as a managed
  file that `init` or `--force` can create, replace, or remove.
- Validation is read-only. It reports workflow drift and structured-record
  link-integrity findings without mutating files. Link integrity resolves both
  the relative paths records have always used and the `ahm:` identity
  references of ADR 027 (`ahm:task/<id>`, `ahm:adr/<ref>`,
  `ahm:doc/<path>`).
- Ahm-owned Git subprocesses use an explicit repository root and ignore
  inherited Git repository-location variables that could redirect metadata,
  the worktree, or the index. ADR 018 defines this boundary.
- ADR ID allocation reads filenames from the current checkout. With
  `--all-worktrees` it reads each checkout named by `git worktree list
  --porcelain` through the same read-only Git boundary, and `--min` supplies a
  floor a project wrapper computes. The allocator never reads project prose,
  writes no files, and takes no lock; `adr create` performs the conflict check
  and write under the record lock.
- Command handlers should stay thin: parse args, validate boundaries, delegate
  to focused helpers, then emit output.
- File-format parsers should validate at the boundary and return explicit
  errors; renderers should preserve unknown fields where the format promises it.
- Dry-run behavior must not mutate disk or in-memory state in ways that affect
  later operations.

## Reference Docs

- Documentation index: `docs/README.md`.
- CLI contract: `docs/cli.md` and `docs/references/cli/`.
- Workflow state, file ownership, formats, and atomic writes:
  `docs/references/workflow-spec.md`.
- Upgrade and version behavior: `docs/guides/workflow-upgrades.md`.
- Task, ADR, and ExecPlan procedures: `docs/workflow/`; decision history:
  `docs/adr/`.
- Contributor commands and handoff expectations: `CONTRIBUTING.md`.

## Bulk Task Import

`task_import.go` owns the offline JSON boundary, batch allocation and reference
resolution, refusal report, and restoration of affected files on ordinary write
failure. It reuses task allocators and rendering, holds the record lock once,
and holds the store-state lock across home-mode writes and rollback. Import
never modifies the registry or existing records. Individual writes remain
atomic; abrupt termination can interrupt the batch. See
[ADR 025](docs/adr/025-import-task-batches-with-prevalidation-and-rollback.md).
