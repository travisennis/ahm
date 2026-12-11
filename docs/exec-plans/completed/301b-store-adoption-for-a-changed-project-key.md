# Add store adoption for a changed project key

This ExecPlan is a living document. The sections `Progress`, `Surprises & Discoveries`, `Decision Log`, and `Outcomes & Retrospective` must be kept up to date as work proceeds. It is maintained in accordance with `docs/workflow/exec-plans.md`.

## Purpose / Big Picture

A project that keeps its task records in the home store is identified by a key derived on every command. When the key changes, the old key's store directory keeps the records while the new key resolves an empty directory, so the backlog disappears. Task 301a makes that split visible as the error-tier `store_key_changed` finding; it does not repair it. This plan adds the repair.

After this change a person can run one command from the checkout whose key changed and move the named stale entry's records into the current key's directory:

    ahm store list
    ahm --dry-run store adopt --from 5952498870cf...
    ahm store adopt --from 5952498870cf...
    ahm doctor

The preview prints the records and derived files the run would move. The real run moves the records, merges the old registry observations and task ID marks into the current key, regenerates indexes, and unregisters the old entry. Repeating the command after an interrupt finishes the move. A conflicting destination record is refused unless `--force` is given. The `store_key_changed` finding disappears once the records are under the current key and the stale entry is gone. If another stale entry still claims the checkout and holds records, the command warns about it after the repair.

The decision of record is `docs/adr/035-allow-store-adoption-to-repair-a-changed-project-key.md`. This plan implements it.

## Progress

- [x] (2026-12-10) Draft and accept ADR 035.
- [x] (2026-12-10) Write this ExecPlan and accept task 301b.
- [x] (2026-12-11) Address the first review round: lock ordering, path rendering, state merging, dry-run reporting, zero-record safety, project-file writes, remaining-stale warnings, and documentation gaps.
- [x] (2026-12-11) Address the second review round: split the destination entry write from the source deletion, extend store-root-relative rendering to refusals, name the dry-run index mechanism and the store `.gitignore` source, and pin the finding text.
- [x] (2026-12-11) Add the `store adopt --from <key>` command surface, help text, report, and CLI inventories.
- [x] (2026-12-11) Add path resolution, source validation, home-mode and managed-root validation, and destination collision checks.
- [x] (2026-12-11) Acquire both record locks, run the authoritative plan and conflict checks under them, and move the records.
- [x] (2026-12-11) Merge the destination state and registry entry, regenerate destination task indexes, write the destination store `.gitignore`, clean up the source indexes, and delete the source entry last.
- [x] (2026-12-11) Make a second run after every interruption point finish the adoption, including the point after the source entry is unregistered.
- [x] (2026-12-11) Change the `store_key_changed` finding to name `ahm store adopt --from <old-key>` and warn about remaining stale entries.
- [x] (2026-12-11) Add focused tests for path-to-remote, remote repoint, remote removal, multiple candidate sources, zero-record sources, conflicts, `--force`, an existing destination, merged marks, dry run, output modes, and a resumed run.
- [x] (2026-12-11) Update `docs/references/cli/commands.md`, `docs/references/cli/global-contract.md`, `docs/references/cli/task-file-format.md`, `docs/references/workflow-spec.md`, `docs/references/glossary.md`, `docs/cli.md`, `docs/guides/workflow-upgrades.md`, and `ARCHITECTURE.md`.
- [x] (2026-12-11) Update the stale code comments in `internal/ahm/store.go`, `internal/ahm/store_migrate.go`, and `internal/ahm/store_list.go`.
- [x] (2026-12-11) Run focused tests, `just fmt`, `just cli-parity`, `just docs-md-lint`, a subagent review, preflight, and `just ci` (with the Go 1.27.5 toolchain because the local 1.27.4 stdlib carries GO-2026-7038).

## Surprises & Discoveries

- Observation: `workflowPaths.displayPath` renders store paths relative to the store project directory, so both sides of a home-to-home adoption would print the same string, such as `store:tasks/active/001.md`.
  Evidence: `internal/ahm/workflow_paths.go`, `displayPath`, and the `store migrate` guarantee in `docs/references/cli/commands.md`.
  Consequence: adoption renders paths through `storePaths.displayPath` instead, which yields `store:projects/<dir>/tasks/...`. `writeMigratedFile`, `removeSourceIndexes`, and `refuseRecordConflicts` need a renderer parameter; `store migrate` passes its current project-relative renderer and adoption passes the store-root-relative one.

- Observation: the conflict refusal and the destination-collision refusal are separate from the report helpers. `refuseRecordConflicts` formats both sides with `workflowPaths.displayPath`, so a home-to-home conflict would read as the same `store:tasks/...` path twice.
  Evidence: `internal/ahm/store_migrate.go`, `refuseRecordConflicts`, and the destination-key check in `checkMigrationDestination`.
  Consequence: both refusals take the same renderer parameter as the report helpers, and a test asserts a conflicting adoption prints two distinct `store:projects/<dir>/...` paths.

- Observation: `storeMigrateReport` has no `skipped` or `conflicting` fields. It carries `to`, `dry_run`, `moved`, `written`, `removed`, `deletions`, and `additions`; conflicts are returned as errors.
  Evidence: `internal/ahm/store_migrate.go`, the `storeMigrateReport` type and `refuseRecordConflicts`.
  Consequence: adoption reuses the `moved`, `written`, and `removed` shape and reports conflicts as errors, exactly as `store migrate` does. The task's phrase "moved/skipped/conflicting structure" is read as that existing structure, not as a new report schema.

- Observation: `migrated_from` currently names a layout (`project` or `home`) written by `store migrate`, while task 301b asks adoption to record the old key.
  Evidence: `internal/ahm/store.go` (`projectEntry.MigratedFrom`, `recordStoreMigration`) and `internal/ahm/store_list.go`.
  Consequence: ADR 035 defines `migrated_from` as the latest relocation provenance: a layout name after `store migrate`, the source key after `store adopt`. No registry format version changes; an earlier layout name is overwritten by a later adoption.

- Observation: `updateStoreProject` can only create or update one key's entry. It cannot write the destination entry and delete a second key as two separately resumable steps.
  Evidence: `internal/ahm/store.go`, `updateStoreProject`.
  Consequence: adoption writes the destination entry and `migrated_from` first, then deletes the source entry after index regeneration and source cleanup. Both registry writes are dedicated helpers under the store-state lock.

- Observation: `writeProjectState` merges only the ID marks. It does not set the store format version and it writes through `writeFileAtomic`, not `writeOwned`.
  Evidence: `internal/ahm/store.go`, `writeProjectState`, and `internal/ahm/task_id_counter.go`, `mutateProjectStateLocked`.
  Consequence: adoption merges marks with `mutateProjectStateLocked`, which sets the version, uses `writeOwned`, and skips an unchanged write.

- Observation: `store migrate` holds only the source layout's record lock because the configuration names the source layout and every other command resolves that same lock until the move commits. Adoption is different: the current key's checkout can already mutate the destination directory, and a second checkout under the old key can mutate the source directory.
  Evidence: `internal/ahm/lock.go`, `withWorkflowRecordLock`, and `storeMigrate` in `internal/ahm/store_migrate.go`.
  Consequence: adoption acquires both record locks in deterministic order, then plans and moves under them.

- Observation: a destination registry entry may not exist because read-only commands do not write observations.
  Evidence: `validateStoreKeyChanged` reads the registry but writes nothing; registry entries are written by `store path`, `store migrate`, `store unregister`, and install.
  Consequence: adoption must create the destination entry when absent and carry the source entry's `created` time, rather than assuming the current key is already registered.

- Observation: `pruneEmptyRecordsDirs` removes only the empty task buckets and records root. It leaves the project directory and `project.json` in place.
  Evidence: `internal/ahm/store_migrate.go`, `pruneEmptyRecordsDirs`.
  Consequence: adoption can reuse it and leave the old key's task ID marks on disk, matching `store unregister`'s behavior.

- Observation: `writeMigratedGitignores` writes the project's committed `.ahm/.gitignore` as well as the store's, and `regenerateMigratedIndexes` may rewrite the committed `docs/adr/index.md`.
  Evidence: `internal/ahm/store_migrate.go`, `managedGitignores`, `writeMigratedGitignores`, and `regenerateMigratedIndexes`.
  Consequence: adoption must write only inside the destination store directory; a store repair must not dirty the project worktree.

- Observation: `validateStoreKeyChanged` only fires when the current key holds zero records. After one adoption, a second stale entry becomes invisible.
  Evidence: `internal/ahm/validation_storage.go`, `validateStoreKeyChanged`.
  Consequence: adoption warns about remaining stale entries after a successful repair. Task 301a's trigger stays unchanged; reporting them as findings is a separate question.

- Observation: the current detection message and several tests pin the manual repair (`ahm store list`, move the records, `ahm index`, `ahm store unregister`).
  Evidence: `internal/ahm/validation_storage.go`, `validateStoreKeyChanged`, and `internal/ahm/validation_store_key_test.go`.
  Consequence: the message, its tests, and the finding catalog must change in the same implementation change.

- Observation: the shared migration helpers took `*storeMigrateReport`, so adoption's own report type could not reuse them without either duplicating the helpers or copying its payload into the migration report.
  Evidence: `internal/ahm/store_migrate.go`, `writeMigratedFile` and `removeSourceIndexes` before implementation.
  Consequence: a narrow `migratedFileReport` interface (`addWritten`, `addRemoved`) now serves both report types, and the helpers take that interface. The renderer remains a separate parameter.

- Observation: the pinned `unregisterAdoptedSource` signature returns only `error`, but the caller must distinguish "deleted the source entry" from "the entry was already gone and verification passed."
  Evidence: `internal/ahm/store_adopt.go`, `unregisterAdoptedSource` and `errAdoptionSourceAlreadyUnregistered`.
  Consequence: the helper returns a sentinel error for the verified already-gone case; `applyStoreAdoption` treats it as success and leaves `unregistered` empty.

- Observation: a dry run with a zero-record source must not cache an empty source task slice, because the destination's existing records are what the previewed indexes should describe.
  Evidence: `internal/ahm/store_adopt.go`, `planStoreAdoption`; the cache is populated only when the source scan found records.
  Consequence: a zero-record dry run switches to the destination and invalidates the task cache, while a source with records preloads the cache with exactly the arriving set.

## Decision Log

- Decision: Add `ahm store adopt --from <key>` to the existing `store` family.
  Rationale: Adoption resolves the same store root, registry, and locks as the other store commands and serves the same inspect-then-repair sitting. ADR 029 rejected splitting the family for the same reason.
  Date/Author: 2026-12-10, Travis Ennis.

- Decision: Require an exact source key and a checkout whose resolved path the source entry claims.
  Rationale: A renamed remote can mean a fork or a second project. The path claim is the same closed condition task 301a uses, so adoption cannot pull an unrelated backlog into this key.
  Date/Author: 2026-12-10, Travis Ennis.

- Decision: Make adoption project-scoped and home-mode only; refuse `--project`, refuse a project-mode repository with a pointer to `store migrate --to home`, and refuse an unmanaged `--root`.
  Rationale: The destination key is derived from a checkout, adoption must not move records into a store the configuration does not read, and ADR 029's recording commands must not create phantom entries. A Git checkout with no `.ahm/config.json` resolves home and may adopt.
  Date/Author: 2026-12-10, Travis Ennis.

- Decision: Resolve the two store paths first, acquire both record locks in sorted lock-path order, then plan and move under the locks.
  Rationale: Both directories can be mutated by a checkout resolving their key. A fixed order prevents two concurrent adoptions from deadlocking, and re-reading the registry, states, and records under the locks closes the race between preflight and the first copy.
  Date/Author: 2026-12-11, Travis Ennis.

- Decision: Move records; do not re-point the source registry entry.
  Rationale: The key is derived again on every command, so re-pointing the old entry would not make the records visible under the current key. The move reuses `store migrate`'s read, atomic-write, remove, and regenerate protocol.
  Date/Author: 2026-12-10, Travis Ennis.

- Decision: The current key's entry survives. If it exists, keep its `created`; if it does not, create it and inherit the source entry's `created`. Fold the source's unique `remotes` and `paths`, then record the current remote spelling and resolved path. Merge `next_id` and `child_suffix_marks` by maximum through `mutateProjectStateLocked`.
  Rationale: The current key is the key the checkout now derives, the task ID marks only ever move up, and an inherited `created` avoids claiming the project began at adoption time. Recording the current observation makes a repointed remote visible without a later `store path`.
  Date/Author: 2026-12-11, Travis Ennis.

- Decision: Record the source key in `migrated_from`; define the field as the latest relocation provenance.
  Rationale: The task and parent task name `migrated_from`, and one string keeps the registry format and `store list` output stable. The cost is that an earlier layout name is overwritten by a later adoption, which is recorded in ADR 035.
  Date/Author: 2026-12-10, Travis Ennis.

- Decision: Refuse a destination with the same relative path and different bytes, or the same ID in another bucket, unless `--force` is given. With `--force`, overwrite the first and move the second beside its duplicate ID, matching `store migrate`.
  Rationale: The store copy has no history to recover from, and silently overwriting or duplicating would hide a conflict. The force behavior stays consistent with the existing migration command and leaves duplicate-ID validation to report the residual problem.
  Date/Author: 2026-12-10, Travis Ennis.

- Decision: A source entry with no records is finished only when the destination holds records, the source has a state file, or the destination's `migrated_from` names the source. Otherwise report no work and leave the registry alone.
  Rationale: A mistyped but registered key must not be silently deleted, and a source with no records and no move evidence is not an adoption.
  Date/Author: 2026-12-11, Travis Ennis.

- Decision: Write the destination entry and `migrated_from` first, then regenerate indexes and clean the source, then delete the source entry as the last durable step. Treat a missing source entry plus a destination `migrated_from` naming it, with an empty default source directory, as an already-completed adoption and report no work.
  Rationale: The registry entry is the evidence that adoption still has work to finish. Removing it last means every earlier interruption, including the window between the destination entry write and index regeneration, is resumable. Recognizing a missing entry with matching provenance makes the point after that write harmless too. A custom source directory name is no longer recoverable once the entry is gone, so a non-empty default directory fails rather than guessing.
  Date/Author: 2026-12-11, Travis Ennis.

- Decision: Adoption's record and derived-file writes stay inside the destination store project directory; the only store-root write is the registry. It writes the store `.gitignore` and destination task indexes, not the committed `.ahm/.gitignore` or `docs/adr/index.md`.
  Rationale: Adoption changes no project or ADR record, so a store-only repair must not dirty the worktree with opportunistic project-file rewrites.
  Date/Author: 2026-12-11, Travis Ennis.

- Decision: A dry run runs the same report-building pipeline without locks or writes. It parses the source records with `collectTasksForPaths(sourcePaths)`, switches to the destination layout, preloads `a.tasksCache` with that slice, and then generates the destination task indexes.
  Rationale: A preview that computed indexes from the empty destination would describe the wrong result. The cached source set is exactly what the destination will hold, and the real run still regenerates the indexes after the move.
  Date/Author: 2026-12-11, Travis Ennis.

- Decision: Render adoption report paths and its conflict and destination-collision refusals store-root-relative, through `storePaths.displayPath`, while `store migrate` keeps project-directory-relative rendering.
  Rationale: Both ends of an adoption are store project directories. Store-root-relative paths are the only way a moved pair, a written versus removed index, or two conflicting records are distinguishable in text.
  Date/Author: 2026-12-11, Travis Ennis.

- Decision: Pass the path renderer as a parameter to `writeMigratedFile`, `removeSourceIndexes`, `regenerateMigratedIndexes`, and `refuseRecordConflicts` instead of storing it on `storeMigrateReport`.
  Rationale: A func field would make the report struct non-comparable and would serve only one caller. A parameter keeps the shared report a plain data type and makes each call site's rendering explicit.
  Date/Author: 2026-12-11, Travis Ennis.

- Decision: Reuse the `moved`, `written`, and `removed` report fields, add `from`, `to`, and `unregistered`, and report conflicts as errors. Do not add `deletions` or `additions`.
  Rationale: This preserves the `store migrate` output contract while naming the two keys. Adoption changes no project files, so commit lists have no meaning. A separate `skipped` list would describe resume cases that the move already handles as ordinary moves.
  Date/Author: 2026-12-10, Travis Ennis.

- Decision: Change the `store_key_changed` remediation to `ahm store adopt --from <old-key>` and warn after a successful adoption when other stale entries remain.
  Rationale: Task 301b's acceptance criterion requires detection to point at the repair. Task 301a's finding does not re-fire once the current key holds records, so a warning is the only way to keep a second stranded backlog visible without changing 301a's trigger.
  Date/Author: 2026-12-11, Travis Ennis.

- Decision: Do not add automatic adoption, store-wide adoption, export/import, or cleanup of the old store directory.
  Rationale: ADR 029 leaves store-wide repair and record-content operations out of scope. Automatic adoption would erase the identity ambiguity the explicit source resolves.
  Date/Author: 2026-12-10, Travis Ennis.

## Context and Orientation

`ahm` keeps task records under a records root selected by the committed `tasks_location` key in `.ahm/config.json`. In `project` mode the records live under the repository's `.ahm/tasks/`; in `home` mode they live in the user-level home store, by default `~/.ahm`, overridable with `AHM_HOME` (an absolute path). This plan concerns `home` mode only.

A project's store key is derived by `projectKeyFor` in `internal/ahm/identity.go`. With a usable `origin` remote, or exactly one remote, the key is the canonical lowercased `host/owner/repo` form. Otherwise it is the SHA-256 of the symlink-resolved project root. `resolveStore` in `internal/ahm/store.go` derives the key, reads `<store>/registry.json`, and resolves the project directory `<store>/projects/<slug>-<hash8>/`. The registry wins over a recomputed directory name, so a mapping survives a naming-rule change.

The registry is `registry.json`. It maps each key to a `projectEntry` with `key`, `kind` (`remote` or `path`), `dir`, observed `remotes`, observed `paths`, `created`, and optional `migrated_from`. It is derived data and never the authority for record contents. Each project directory holds `tasks/{active,completed,cancelled}/`, generated indexes, a managed `.gitignore`, and `project.json`. `project.json` holds the store format version and the non-decrementing task ID marks: `next_id` for top-level numbers and `child_suffix_marks`, one highest allocated letter per parent. `readProjectState` and `writeProjectState` in `internal/ahm/store.go` read and merge those marks.

Task 301a's detection lives in `validateStoreKeyChanged` in `internal/ahm/validation_storage.go`. It reports one `store_key_changed` error for each registry entry that is not the current key, claims the checkout's symlink-resolved path, holds at least one task record, and whose current key holds none. It suppresses `store_dir_unreadable` for an empty current directory the key change explains. The implemented message names both keys and the old record count and points at `ahm store adopt --from <old-key>`; the old and current directory names are no longer needed because the command resolves them itself.

`store migrate` in `internal/ahm/store_migrate.go` is the existing record mover. The reusable pieces are `taskFilePathsFor` (the task scan), `refuseRecordConflicts` (same-name different bytes and same-ID another bucket), `moveTaskRecords` (read, `copyRecord` into the destination, remove the source), `migratedRecordPath` (bucket and filename carry over unchanged), `removeSourceIndexes`, `pruneEmptyRecordsDirs`, `regenerateMigratedIndexes`, and `initializeTaskIDMarks`. `storeMigrateRecordHook` runs after each record is copied and removed, which lets a test interrupt a move deterministically. `writeMigratedFile`, `removeSourceIndexes`, `regenerateMigratedIndexes`, and `refuseRecordConflicts` render paths through `workflowPaths.displayPath`; adoption passes a store-root-relative renderer to those helpers without changing `store migrate`'s output. The destination store `.gitignore` comes from `destinationPaths.managedGitignores()`, filtered to the entry whose path is inside `destination.store.ProjectDir` and written through `writeMigratedFile`.

`store path` records a project observation with `recordStoreProject`; `store unregister` removes a registry entry or one path with `unregisterStoreProject`. Registry and project-state read-modify-writes take the store-state lock at `<store>/.lock/store-state`, through `withStoreStateLock`. Record mutations take the per-project record lock beside the records root, through `withWorkflowRecordLock` or `acquireWorkflowRecordLock`. The record lock is always acquired before the store-state lock. Read-only commands and `--dry-run` take no lock.

The adoption command needs both record locks because the source and destination are two home-store project directories with independent lock files. A helper will acquire them in sorted path order and release them in reverse. The move itself is a home-to-home relocation; the project configuration does not change, so there is no commit point analogous to `store migrate`'s `tasks_location` write. The destination entry and `migrated_from` are written after the move and state merge; the source entry is deleted only after the destination indexes and store `.gitignore` are written and the source indexes are removed. The registry deletion is the last durable step.

No part of this work adds a network operation, a ref operation, or an implicit Git operation. Identity resolution keeps using the existing read-only Git reads, and adoption reads only the checkout, the registry, the two store directories, and the records.

## Plan of Work

### Milestone 1: Command surface and report

Create `internal/ahm/store_adopt.go`. Define `storeAdoptReport` with `from`, `to`, `dry_run` (omitempty), `moved`, `written`, `removed`, and `unregistered` (omitempty). `Moved` uses the existing `storeMoveReport` type, so every element has `from` and `to`. Make `storeAdoptReport` implement `RenderText` so text output names the source and destination keys and the moved count, then prints one line per moved record, one line per written and removed file, and an unregister line when `unregistered` is set. Under `--dry-run` every action line uses the word `would` as a prefix. When there is nothing to move and no entry to unregister, print `no work: no records remain under <key>`.

Adoption's paths are store-root-relative. Build each moved pair with `source.store.displayPath(src)` and `destination.store.displayPath(dst)`, which produces `store:projects/<dir>/tasks/...`. The existing `store migrate` output keeps `workflowPaths.displayPath`, which produces `store:tasks/...`. Pass a renderer function as a parameter to `writeMigratedFile`, `removeSourceIndexes`, `regenerateMigratedIndexes`, and `refuseRecordConflicts`. `store migrate` passes `func(paths workflowPaths, path string) string { return paths.displayPath(path) }`; adoption passes `func(paths workflowPaths, path string) string { return paths.store.displayPath(path) }`. The destination-collision refusal formats its paths the same way. Do not put the renderer on `storeMigrateReport`; the report stays a comparable plain data type.

Define `storeAdoptCommand` with `Use: "adopt --from <key>"`, `Args: noArgs`, and a `--from` string flag. The `RunE` calls `a.detectRootForCheckout()`, `a.refuseUnmanagedStoreRoot()`, rejects an empty `--from` as a usage error, and calls `a.storeAdopt(from, a.opts.force)`. `storeAdopt` begins with `defer a.emitWarnings()`. `detectRootForCheckout` supplies the existing refusal of `--project`; `refuseUnmanagedStoreRoot` supplies ADR 029's refusal of a bare directory reached through `--root`. Register the command in `storeCommand()` in `internal/ahm/store.go`, and update the store help text so `adopt` is in the example list and the family description says records move between the two layouts or between two home-store project directories during adoption.

Update the CLI documentation inventories in the same commit as the wiring, not at the end, because `just cli-parity` fails while a registered command is undocumented. Also update the top comment of `internal/ahm/store_migrate.go`, which currently says `store migrate` is the only command that moves records, so it says `store migrate` is the only command that moves records between the project and home layouts. Update the `MigratedFrom` comment in `internal/ahm/store_list.go` and `internal/ahm/store.go` to describe latest-relocation provenance.

### Milestone 2: Path resolution and lock acquisition

Define an `adoptionTargets` struct that carries the source key, the source `storePaths` and `workflowPaths`, the destination `storePaths` and `workflowPaths`, the source `projectEntry`, and a no-work flag. Define `resolveAdoptionTargets(fromKey string) (adoptionTargets, error)`. It rejects an empty `--from` as a usage error, rejects `fromKey == destination.Key` as a usage error, and requires `a.workflowPaths().inStore()`; otherwise it returns a runtime error telling the user to run `ahm store migrate --to home` first. It resolves the destination with `a.storePathsFor()` and builds the destination workflow paths with `workflowPathsForStore`; calling `resolveStore` again would repeat the identity read the command already performed. It loads the registry, looks up the source entry, and requires the source entry to claim `destination.resolvedPath`. It builds the source store paths with `storePathsForProjectEntry` and the source workflow paths with `workflowPathsForStore`. It refuses a destination directory that another registry key claims, comparing that entry's `dir` with `destination.dirName()`; the refusal formats both paths store-root-relative and has no `--force` override, matching `store migrate`.

If the source entry is absent, resolve the fallback source directory as `filepath.Join(destination.Root, storeProjectsDirName, storeDirName(fromKey))` and count its records. If the destination entry's `migrated_from` equals `fromKey` and the fallback directory holds no records, return a target marked already adopted. If the fallback directory holds records, or the destination has no matching provenance, return a runtime error. The unknown-key error names `ahm store list` as the discovery surface. A custom source directory name cannot be recovered once the entry is gone; the fallback and its limitation belong in the command documentation. If the source entry exists but holds no records and there is no move evidence, return the no-work target before acquiring locks, so a successful no-work run does not create a destination `.lock` directory.

For a real run, acquire the source and destination record locks with a new helper, `withAdoptionRecordLocks(from, to workflowPaths, mutating bool, f func() error) error`. It refuses identical `lockDir()` values before acquiring, acquires `acquireWorkflowRecordLock` for both paths in sorted order of `lockDir()`, releases in reverse order with `errors.Join`, and skips locking when `mutating` is false. A dry run passes false.

### Milestone 3: Authoritative plan under the locks

Define `planStoreAdoption(targets adoptionTargets) (adoptionPlan, storeAdoptReport, error)`. A real run calls it only after both locks are held; a dry run calls it without locks. It re-reads the registry and the source entry, the source and destination `projectState` files, the destination record count, and the source records with `taskFilePathsFor`. It treats `fs.ErrNotExist` as an empty state. A malformed or newer state file fails before any record moves.

If the source entry still exists but holds no records, the plan finishes only when there is evidence of a move: the destination holds records, the source state file exists, or the destination entry's `migrated_from` equals the source key. Without that evidence, return a no-work report and leave the registry alone. If the source entry vanished between resolution and planning, treat it as already adopted only when the destination's `migrated_from` matches and the fallback source directory holds no records; otherwise return an error.

Run `refuseRecordConflicts(sourcePaths, destinationPaths, files, renderer)` unless `--force`; this must happen under the locks and before the first record moves, and in a dry run so the preview fails the same way the real run would. The renderer is the store-root-relative one, so a conflict message names two distinct `store:projects/<dir>/...` paths.

A dry run builds the report without writing. It maps each source file to its destination with `migratedRecordPath` and builds the moved pairs with store-root-relative paths. It parses the source records with `collectTasksForPaths(sourcePaths)` before switching layouts. It then calls `a.useWorkflowPaths(destinationPaths)`, sets `a.tasksCache` to the source task slice, and calls the destination index generator with the ADR index disabled, so the preview's task index content describes the records that would arrive rather than the empty destination. It computes source index removals and the destination store `.gitignore` write through the shared helpers in dry-run mode. When the plan's final step would delete the source entry, it sets `report.Unregistered = fromKey`; an already-adopted preview leaves that field empty. It does not call `moveTaskRecords`, `initializeTaskIDMarks`, or either registry helper, and it does not create a store, directory, registry, state file, index, or lock group. Whenever it builds a report, including a no-work report, it sets `DryRun: a.opts.dryRun` explicitly.

### Milestone 4: Move, state merge, registry merge, and cleanup

For a real run, after the authoritative plan, call `moveTaskRecords(sourcePaths, destinationPaths)`. The existing helper copies each record through `writeOwned`, leaves an identical destination untouched, removes the source only after the copy, and tolerates a source record that vanished mid-move. The caller holds both record locks.

Switch the app to the destination layout with `a.useWorkflowPaths(destinationPaths)` and call `a.invalidateTasks()`. If the destination holds records, call `a.initializeTaskIDMarks(destinationPaths)` so the marks the records imply are recorded. Do not call it when the destination holds no records and the source state has no marks, so adoption never creates an empty `project.json`.

Merge the source marks and write the destination registry entry in a first helper, `mergeStoreAdoption(destinationPaths workflowPaths, sourceKey string, sourceEntry projectEntry, sourceState projectState) error`. It takes the store-state lock and, when the source state has a `next_id` or any child suffix mark, calls `mutateProjectStateLocked(destinationPaths, ...)` to raise the destination marks to the higher of the two observations. `mutateProjectStateLocked` sets the store format version, writes through `writeOwned`, and skips an unchanged write. It then reloads the registry and verifies the source entry still exists and names the expected directory.

The destination entry survives. If it exists, keep its `key`, `kind`, `dir`, and `created`. If it does not, use the current key's `key`, `kind`, and `dir`, and inherit the source entry's `created` (falling back to the current time when the source has none). Append the source entry's `remotes` and `paths` as unique additions, then append the destination's current `rawRemote` (redacted with the existing helper) and `resolvedPath`, so the current observation is recorded. Set `migrated_from` to the source key. **Do not delete the source key in this step.** Write the registry with both entries and return. Keeping the source entry here is what makes the window before index regeneration resumable.

If the source entry has already disappeared at this point, do not turn a completed move into a no-work report. `mergeStoreAdoption` owns this pre-entry-write case: verify the destination entry exists, its `migrated_from` matches, and the fallback source directory holds no records, then return success; the caller keeps the moved, written, and removed lists it already has and leaves `unregistered` empty. If the provenance does not match, return an error.

Regenerate the destination task indexes with the shared index helper, extended with a boolean that omits the project-owned `docs/adr/index.md`. Write only the managed `.gitignore` whose path is inside `destination.store.ProjectDir`; do not write the project's `.ahm/.gitignore`. Remove the source's generated task indexes with `removeSourceIndexes` and prune its empty records directories with `pruneEmptyRecordsDirs`. The source `project.json` and project directory stay in place.

The source entry is deleted last by a second helper, `unregisterAdoptedSource(destinationPaths workflowPaths, sourceKey string, sourceEntry projectEntry) error`. `unregisterAdoptedSource` owns the post-cleanup already-gone case. It takes the store-state lock, reloads the registry, and verifies that `reg.Projects[sourceKey].Dir == sourceEntry.Dir`, that the entry still claims `destination.resolvedPath`, and that `storeProjectRecordCount` is zero before deleting it and writing the registry. Set the report's `unregistered` field for a real run only when this helper actually deletes the entry; a dry run sets it when the plan would delete it. If it finds the entry already gone, verify the destination entry's `migrated_from` and the empty fallback source directory, and leave `unregistered` empty; the move is complete.

After a successful real run, scan the registry for other keys that claim `destination.resolvedPath` and whose records directory holds records. Add one warning naming those keys and telling the user to run `ahm store list` and repeat `ahm store adopt --from <key>`. Do not fail the command for remaining entries.

### Milestone 5: Detection integration

Change `validateStoreKeyChanged` in `internal/ahm/validation_storage.go` so the finding names the repair command. Keep the existing trigger, severity, path, and the suppression of `store_dir_unreadable`. Pin this exact message, with `%s` filled by the old key, the current key, the formatted record count (`1 task record` or `N task records`), and the old key again:

    the project key changed from %s to %s: the old key holds %s and the current key has no task records; run 'ahm store adopt --from %s'

The old and current directory names are dropped from the message; the command names the source key and resolves the directories itself. Update `internal/ahm/validation_store_key_test.go` and the finding catalog in `docs/references/cli/task-file-format.md` together. Add an assertion that a successful adoption followed by `doctor` or `status` no longer reports `store_key_changed`, and an assertion that a second stale entry produces the adoption warning.

### Milestone 6: Tests, documentation, and verification

Write the tests before or alongside the implementation so the new behavior fails on the old code. Use the existing integration helpers: `setupAhmRepo`, `newGitRepo`, `writeMetadataFile`, `runCLI`, `runCLIFromDir`, and the store-home test helpers. Every test must stay inside `t.TempDir()` and the pinned `AHM_HOME`.

The tests must cover the acceptance matrix. A path-keyed project gains an origin remote and adoption moves the records from the path-keyed directory to the remote-keyed directory. A remote key is repointed and adoption moves the records to the new key. The origin remote is removed and adoption moves the records back to the path key. Two stale entries claim one path, `--from` selects exactly one, the other is untouched, and the command warns about it. An existing destination with records is merged, with observations, `created`, `next_id`, and `child_suffix_marks` correct. A source entry with zero records and no move evidence reports no work and leaves the registry alone; with evidence it finishes the move. Same relative path with different bytes and same ID in another bucket are refused without `--force`; `--force` overwrites the first and moves the second beside its duplicate ID, and the refusal message names two distinct `store:projects/<dir>/...` paths. A dry run prints the move and writes nothing: no destination directory, registry change, state change, index, or lock, and its destination task index content mentions the record that would move. A move interrupted after a copied record resumes and leaves no record in two places, using `storeMigrateRecordHook`. A move interrupted after the destination entry write but before the source deletion resumes and finishes, using a new package-level `storeAdoptBoundaryHook func(stage string) error` invoked between `mergeStoreAdoption` and destination index regeneration, mirroring `storeMigrateCommitHook`. `storeStateWriteHook` is still used in that test for the ordering assertion: on the next registry-path invocation, before the deletion write, the on-disk registry holds both entries, the destination entry carries `migrated_from`, and the source entry is still present. A second run after the source entry is unregistered reports no work rather than an error. A source key that does not claim the checkout's path is refused. A project-mode repository is refused with the `store migrate --to home` remediation, and an unmanaged `--root` is refused. `--json` and `--plain` carry `from`, `to`, `moved`, `written`, `removed`, and `unregistered`, and text output uses store-root-relative paths. The `store_key_changed` finding clears after adoption, and `store list`, `store path`, and `store unregister` agree about the surviving entry.

Update the documentation in the same change. `docs/references/cli/commands.md` gains the `store adopt --from <key>` section with its guarantees, flags, exit codes, dry-run behavior, resume behavior, conflict rules, merge semantics, home-mode requirement, store-root-relative path rendering, and output shape. Its `store` scope list, its `--dry-run` support list, and the sentence that says the only record change is relocation between the two layouts are updated. The `store migrate` section notes that adoption is the home-to-home relocation and keeps its own project-relative path rendering. `docs/references/cli/global-contract.md` adds `store adopt` to the `--dry-run` support list, describes `--force` for adoption conflicts, lists `store adopt` among the commands that refuse `--project`, and updates the command inventories. `docs/references/cli/task-file-format.md` updates the `store_key_changed` catalog entry and its remediation.

`docs/references/workflow-spec.md` defines the registry's `migrated_from` provenance, the adoption move, the surviving entry, the source retention rule, and both `store_key_changed` sentences that currently say "manual repair". Its paragraph that fixes `store:<path-relative-to-the-store-project-directory>` gains the adoption exception: the adoption report and its refusal messages render store-root-relative `store:projects/<dir>/...` paths because two project directories are involved. `docs/references/glossary.md` adds a store adoption entry and updates the store registry, store state, store key change, dry-run, and project selector entries. `docs/cli.md` adds adoption to the store-family overview. `docs/guides/workflow-upgrades.md` gains a short "A Changed Project Key" subsection with the symptom, `ahm store list`, the dry-run adoption command, what the command does, and what remains on disk. `ARCHITECTURE.md` adds `internal/ahm/store_adopt.go` to the module map, lists `store adopt` in the home-store compatibility surface including the store-root-relative report and refusal rendering, adds adoption to the write-containment registry writers, notes that home-to-home relocation is `store adopt` beside the existing `store migrate` invariant, and records the adoption invariants: source path claim, both record locks in sorted order, atomic destination writes, state marks merged by maximum, destination entry written before index regeneration, source entry deleted last, source directory retained, store-only writes, no network or ref operations.

Run `just docs-md-lint` for the Markdown changes, `just cli-parity` for the command inventory, focused tests for the new behavior, and `just ci` before handoff. After implementation, run the review and preflight procedure from `AGENTS.md` and `docs/workflow/preflight.md`, address findings until none remain, and record the results in the task's Acceptance Notes.

## Concrete Steps

The planning work in this file was performed from the repository root:

    cd /Users/travisennis/Projects/ahm
    ahm prime
    git status --short
    just branch feat/store-adopt
    ahm adr next --all-worktrees
    ahm adr create "Allow store adoption to repair a changed project key" --body-file /tmp/ahm-adr-035-body.md --decision-makers "Travis Ennis" --all-worktrees
    ahm adr accept 035
    ahm task accept 301b

`ahm adr next --all-worktrees` printed `035`, and `ahm adr create` printed `035`. The ADR is `docs/adr/035-allow-store-adoption-to-repair-a-changed-project-key.md`.

For the implementation, start from the task branch and keep the task in `In Progress`:

    cd /Users/travisennis/Projects/ahm
    git switch feat/store-adopt
    ahm task start 301b
    git status --short

Add the focused tests first, run them to confirm they fail on the old code, then implement. The narrow checks are:

    go test ./internal/ahm -run 'TestStoreAdopt' -count=1
    go test ./internal/ahm -run 'TestStatusDoctorAndPrimeReportAChangedStoreKey' -count=1
    just fmt
    just cli-parity
    just docs-md-lint

The final check is:

    just ci

Expect `go test -race -cover ./...` to pass, `golangci-lint` to report 0 issues, `govulncheck` to be clean, markdownlint to report 0 issues, and the goreleaser check and snapshot to succeed.

A manual end-to-end check, using a temporary store so the real one is untouched, is:

    export AHM_HOME="$(mktemp -d)"
    # create a home-mode project, record a task, then add or repoint origin
    ahm store list
    ahm doctor
    ahm --dry-run store adopt --from <old-key>
    ahm store adopt --from <old-key>
    ahm doctor
    ahm store list

The last `doctor` should report no `store_key_changed`, and `store list` should show one entry for the current key with the old observations and `migrated_from: <old-key>`.

## Validation and Acceptance

The plan is accepted when all of task 301b's acceptance criteria are demonstrably met:

- The ADR decision exists and is accepted: ADR 035.
- This ExecPlan exists under `docs/exec-plans/active/`.
- `ahm store adopt --from <key>` moves the named stale entry's records into the current key's directory, regenerates indexes, merges the ID marks by maximum, folds observations, and unregisters the source only after its records are gone.
- A second run after an interrupted adoption finishes the move and leaves no record duplicated.
- `--dry-run` previews the move; `--json` and `--plain` report the moved, written, and removed structure plus the source and destination keys.
- Conflicting records are refused without `--force`.
- Tests cover path-to-remote, remote repoint, remote removal, multiple candidate source keys, conflicting records, an existing destination, merged ID marks, and a resumed run.
- Docs cover the ADR, the store section of `docs/references/cli/commands.md`, the glossary, and the workflow upgrade/compatibility note where needed.
- `just ci` passes.

Behavioral acceptance is observable: before the change the incident's project prints `store_key_changed` and an empty backlog under the new key; after the change, the preview names the old record, the real run moves it, the new key lists it, and the finding disappears. The old entry is absent from `store list`, the new entry carries the old observations and `migrated_from`, and the source directory retains its `project.json` marks. If a second stale entry remains, the command warns with its key.

## Idempotence and Recovery

Every step after the first record copy is repeatable. The move copies before it removes, so an interruption leaves at least one copy. An identical destination record is left untouched, and the source is removed on the next run. The destination state write keeps the higher mark and writes nothing when the bytes are unchanged. The destination index and store `.gitignore` writes skip identical bytes. The destination registry entry is written before index regeneration, and the source entry is deleted only after the indexes and source cleanup.

If the process stops before the destination entry write, the source entry still names the records or the source records are gone. The next run finds the source entry, sees the destination records or source state as move evidence, and resumes. If it stops after the destination entry write but before the source deletion, the source entry still exists but holds no records; the destination `migrated_from` matches, so the next run regenerates the indexes and deletes the source. If it stops after the source deletion, the next run finds no source entry, the destination `migrated_from` matches, and the fallback source directory holds no records; the command reports no work, and the indexes were already written because the deletion is last. If the fallback directory holds records, the command fails rather than guessing, because the registry no longer identifies the source and a custom directory name is unrecoverable.

A conflict or other failure after the record locks are acquired can leave the destination project directory and its `.lock` directory behind even though no record moved. The directory is empty and harmless; a later `store path` or adoption reuses it, and `store list` may report it with zero records. The early no-work branches return before acquiring locks, so a successful no-work run creates neither. The command must not create a registry entry or a `project.json` until the move is ready to record one.

`--force` is the only way to overwrite a conflicting destination record or to move a same-ID record into another bucket. A forced run can leave a duplicate ID for validation to report; it never leaves one record in two places. A user who wants a safety copy before a forced run can copy the source project directory, for example `cp -a ~/.ahm/projects/<source-dir> /tmp/ahm-adopt-backup`.

A dry run is safe to repeat and takes no lock. It must not create the store root, the destination project directory, the registry, the state file, or any temporary file.

## Artifacts and Notes

The decision is `docs/adr/035-allow-store-adoption-to-repair-a-changed-project-key.md`. The implementation plan is this file.

The expected text preview for a path-keyed backlog moving to a remote key is:

    would adopt 1 record(s) from 5952498870cf... to github.com/travisennis/cake-safety-judge
      store:projects/project-680fca0e/tasks/active/001.md -> store:projects/cake-safety-judge-cace3d84/tasks/active/001.md
    would write store:projects/cake-safety-judge-cace3d84/tasks/index.md
    would write store:projects/cake-safety-judge-cace3d84/.gitignore
    would remove store:projects/project-680fca0e/tasks/index.md
    would unregister 5952498870cf...

The JSON shape is:

    {
      "from": "5952498870cf...",
      "to": "github.com/travisennis/cake-safety-judge",
      "moved": [
        {
          "from": "store:projects/project-680fca0e/tasks/active/001.md",
          "to": "store:projects/cake-safety-judge-cace3d84/tasks/active/001.md"
        }
      ],
      "written": [
        "store:projects/cake-safety-judge-cace3d84/.gitignore",
        "store:projects/cake-safety-judge-cace3d84/tasks/index.md"
      ],
      "removed": [
        "store:projects/project-680fca0e/tasks/index.md"
      ],
      "unregistered": "5952498870cf..."
    }

`dry_run: true` is present on a preview, including a no-work preview. The exact `written` and `removed` sets follow the existing migration helpers and the indexes that actually exist. Unlike every other store command, adoption's `store:` paths are relative to the store root because two project directories are involved. The report inherits `store migrate`'s nil-slice framing, so a no-work payload may emit `null` for an empty list; do not change that shape unless `store migrate` changes with it.

The old finding shape is in `docs/references/cli/task-file-format.md` and `internal/ahm/validation_storage.go`; the new finding should name the same keys and record count and point at `ahm store adopt --from <old-key>` instead of the manual repair.

## Interfaces and Dependencies

New code lives in `internal/ahm/store_adopt.go`. The required interface is:

    type storeAdoptReport struct {
        From         string            `json:"from"`
        To           string            `json:"to"`
        DryRun       bool              `json:"dry_run,omitempty"`
        Moved        []storeMoveReport `json:"moved"`
        Written      []string          `json:"written"`
        Removed      []string          `json:"removed"`
        Unregistered string            `json:"unregistered,omitempty"`
    }

    func (a *app) storeAdoptCommand() *cobra.Command
    func (a *app) storeAdopt(fromKey string, force bool) error
    func (a *app) resolveAdoptionTargets(fromKey string) (adoptionTargets, error)
    func (a *app) planStoreAdoption(targets adoptionTargets) (adoptionPlan, storeAdoptReport, error)
    func (a *app) withAdoptionRecordLocks(from, to workflowPaths, mutating bool, f func() error) (err error)
    func mergeStoreAdoption(destinationPaths workflowPaths, sourceKey string, sourceEntry projectEntry, sourceState projectState) error
    func unregisterAdoptedSource(destinationPaths workflowPaths, sourceKey string, sourceEntry projectEntry) error

`adoptionTargets` and `adoptionPlan` are internal structs; their exact fields may change as long as they carry the source and destination keys, paths, entries, states, files, the already-adopted flag, and the no-work flag. `mergeStoreAdoption` takes the store-state lock, merges the source marks with `mutateProjectStateLocked`, merges the destination registry entry with the source observations and the current observation, and writes the registry while keeping the source entry. `unregisterAdoptedSource` takes the store-state lock, verifies the source entry still claims the expected directory and holds no records, deletes it, and writes the registry as the last durable step.

Reused functions and types:

- `resolveStore`, `storePathsForProjectEntry`, `loadRegistry`, `writeRegistry`, `readProjectState`, `projectEntry`, and `storePaths.displayPath` from `internal/ahm/store.go`.
- `workflowPathsForStore`, `displayPath`, `recordPath`, `ownedRoots`, and `managedGitignores` from `internal/ahm/workflow_paths.go`.
- `taskFilePathsFor` from `internal/ahm/tasks.go`.
- `storeMigrateReport`, `storeMoveReport`, `refuseRecordConflicts`, `moveTaskRecords`, `migratedRecordPath`, `removeSourceIndexes`, `pruneEmptyRecordsDirs`, `writeMigratedFile`, `writeMigratedConfig`, `writeMigratedGitignores`, `finishSourceCleanup`, and `regenerateMigratedIndexes` from `internal/ahm/store_migrate.go`. `writeMigratedFile`, `removeSourceIndexes`, `regenerateMigratedIndexes`, and `refuseRecordConflicts` gain a path-renderer parameter. `regenerateMigratedIndexes` also gains a boolean that omits the project-owned ADR index. The parameter ripple reaches `writeMigratedConfig`, `writeMigratedGitignores`, `finishSourceCleanup`, and the `migrateTaskRecords` call sites; `store migrate` passes `workflowPaths.displayPath` and includes the ADR index, preserving its current behavior.
- `initializeTaskIDMarks` from `internal/ahm/install.go`.
- `mutateProjectStateLocked`, `higherTaskIDCounter`, and `higherChildSuffixMarks` from `internal/ahm/task_id_counter.go`.
- `withStoreStateLock` and `acquireWorkflowRecordLock` from `internal/ahm/lock.go`.
- `projectEntryClaimsPath` and `storeProjectRecordCount` from `internal/ahm/validation_storage.go` and `internal/ahm/store_list.go`.

No new dependency, no new external command, and no new network or Git behavior is required.

## Outcomes & Retrospective

`ahm store adopt --from <key>` is implemented in `internal/ahm/store_adopt.go` and registered in the `store` family. It moves a named stale home-store key's records into the current key's directory, preserves the current registry entry, folds the source observations, merges task ID marks by maximum, writes destination task indexes and the store `.gitignore`, removes source task indexes, and deletes the source registry entry last. The source directory and its `project.json` remain. The command is home-mode and checkout-scoped, requires an exact source key that claims the checkout path, refuses `--project` and unmanaged roots, and reports every conflict as an error unless `--force` is given.

The `store_key_changed` finding now names `ahm store adopt --from <old-key>` and drops the old directory spellings. A successful adoption makes the finding clear; the command warns about other stale entries that still claim the checkout and hold records, which the unchanged detection trigger cannot report once the current key has records.

The focused integration tests cover path-to-remote, remote repoint, remote removal, an existing destination, merged state marks, both conflict classes, `--force`, dry-run no-write behavior, source path claim, unknown/current source keys, project-mode and unmanaged-root refusals, destination collision, the store-only write boundary, both resume points, the registry ordering assertion, the no-evidence and evidence zero-record cases, output modes, and the remaining-stale warning. The full suite passes with `go test -race ./...` (88.7% package coverage) and `just ci` passes under `GOTOOLCHAIN=go1.27.5`; the local default Go 1.27.4 fails only the environmental `govulncheck` finding GO-2026-7038, fixed in 1.27.5.

The subagent review returned READY after two rounds (one implementation review and one follow-up verification). Preflight reviewed the L-sized change against `AGENTS.md`, the task workflow, this ExecPlan, ADR 035, the CLI/workflow docs, and the changed code. Remaining risks are the documented `--force` outcome (a duplicate ID can remain for validation to report) and the retained source directory (including the documented custom-directory-name limitation after the source entry is gone).

## Revision Notes

- 2026-12-11: Implementation completed and verified. Added the command, helpers, tests, documentation, detection change, and the completed outcomes above; the plan moves to `docs/exec-plans/completed/`.

- 2026-12-11: Revised after the first review. The plan now resolves paths, takes both record locks, and only then re-reads the registry, states, records, and conflicts, so no write can land between preflight and the first copy. Paths in adoption's report and refusals render store-root-relative because both sides are store project directories. State marks merge through `mutateProjectStateLocked`. Zero-record sources require move evidence, adoption writes only store-side files, and a successful repair warns about remaining stale entries.

- 2026-12-11: Revised after the second review. The destination entry and `migrated_from` are written before index regeneration, and the source entry is deleted only after indexes and cleanup, so every interruption window is resumable. The renderer is a parameter rather than a field on the report, and the dry-run index mechanism and store `.gitignore` source are named explicitly.

- 2026-12-11: Revised after the third review. Added a `storeAdoptBoundaryHook` for the interruption test, made the dry run set `unregistered` when it would delete the source, gave `unregisterAdoptedSource` the source entry it must verify, listed the renderer's call-site ripple, and recorded these revisions here.
