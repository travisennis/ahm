# Add an authored task label catalog

This ExecPlan is a living document. The sections `Progress`, `Surprises & Discoveries`, `Decision Log`, and `Outcomes & Retrospective` must be kept up to date as work proceeds. It is maintained in accordance with `docs/workflow/exec-plans.md`.

## Purpose / Big Picture

Today a task label is just text in a front-matter field. `ahm task labels` invents a vocabulary by counting labels that happen to appear in records. There is no way to document what a label means, see a defined label that is not used yet, or warn about a label that no definition covers. This change adds an advisory catalog of label names and descriptions and gives the project two safe operations: seed the catalog from existing usage and rename a label across every record.

After this change, a contributor can initialize a catalog in an existing repository, fill in descriptions, and see a defined-but-unused label beside the labels in use:

    ahm label init
    ahm task labels
    ahm --json doctor
    ahm label rename area:cli area:command-line

The catalog lives at `.ahm/labels.json`, is committed with the project, and is advisory. A repository without the file keeps exactly today's behavior. With the file, `task labels` shows definitions and descriptions, `doctor` warns about labels that are used but undefined, and `task edit --add-label` accepts catalog-defined labels even when no record uses them yet. A malformed catalog is reported as a validation error rather than silently ignored. `label rename` rewrites every task that carries a label, updates the catalog, and regenerates indexes.

The decision of record is `docs/adr/036-add-an-authored-task-label-catalog.md`. This plan implements it.

## Progress

- [x] (2026-12-11) Review task 286, the existing label behavior, and the relevant storage and validation boundaries.
- [x] (2026-12-11) Draft and accept ADR 036 with the source-of-truth, format, advisory, home-mode, command, and validation decisions.
- [x] (2026-12-11) Write this ExecPlan and leave task 286 ready for implementation.
- [x] (2026-12-11) Add the catalog model, strict decoder, validator, path accessor, and atomic writer.
- [x] (2026-12-11) Extend the `task labels` read surface with catalog descriptions, defined-unused rows, and used-undefined marks while preserving the no-catalog output.
- [x] (2026-12-11) Add the catalog validation findings and the info-tier reporting path.
- [x] (2026-12-11) Teach `task edit --add-label` to accept catalog-defined labels without changing `task create`.
- [x] (2026-12-11) Add `ahm label init` with dry-run, structured output, merge semantics, and no task writes.
- [x] (2026-12-11) Add `ahm label rename` with dry-run, all-bucket rewrites, catalog update, index regeneration, and retry behavior.
- [x] (2026-12-11) Wire the `label` command group and update the CLI inventories for `label init` and `label rename`.
- [x] (2026-12-11) Add focused label-init tests for seeding, merge preservation, idempotence, dry-run, structured output, malformed catalogs, partial parses, skipped names, unreadable records, home mode, and `--project` refusal.
- [x] (2026-12-11) Add focused label-rename tests for all-bucket rewrites, retry recovery, validation, and no-write behavior.
- [x] (2026-12-11) Update the workflow specification, CLI references, task workflow, upgrade guide, glossary, and architecture map.
- [x] (2026-12-11) Run the review and preflight procedures, then `just ci`.

## Surprises & Discoveries

- Observation: a catalog name must survive `parseList` unchanged. `parseList` trims `[]` from both ends of the whole labels field, so a name such as `[wip]` or `area:[cli]` is not representable even though it contains no comma or newline.
  Evidence: `internal/ahm/tasks.go`, `parseList`; the M1 review found that the enumerated name rules alone admitted those names.
  Consequence: catalog validation now parses the candidate name and requires exactly one resulting label equal to the original. ADR 036 records the round-trip rule.

- Observation: `ahm task labels` currently returns a `[]taskLabelSummary` with exactly `label`, `total`, `active`, `open`, and `ready`, and its text output is pinned by `TestTaskLabelsListsCounts`.
  Evidence: `internal/ahm/task_list.go`, `taskLabelSummary`, `taskLabels`, and `summarizeTaskLabels`; `internal/ahm/task_commands_test.go`, `TestTaskLabelsListsCounts`.
  Consequence: the catalog fields must be omitted when no catalog exists. Pointer fields with `omitempty` are the smallest way to preserve the old JSON exactly while still emitting `defined: false` and an empty description in catalog mode.

- Observation: `validationReport` already has an `Info` slice and `RenderText` prints it, but there is no `addInfo` method and no code currently adds an info finding.
  Evidence: `internal/ahm/validation_report.go`.
  Consequence: `label_description_missing` can use the existing output shape; add `addInfo` and tests that `status` and `doctor` exit 0 with an info finding.

- Observation: home-mode task records are shared across branches and clones, but `.ahm/labels.json` is checkout-scoped.
  Evidence: `ARCHITECTURE.md`, the home-store invariants; `internal/ahm/workflow_paths.go`.
  Consequence: the catalog must be advisory. A label used by another branch's records is not an error in the current checkout; `doctor` warns, and strict enforcement is deferred.

- Observation: `task edit` validates added labels under the record lock, and its vocabulary currently comes only from parsed task records.
  Evidence: `internal/ahm/task_edit.go`, `validateTaskEditAddedLabels`.
  Consequence: the catalog read belongs in that helper. A malformed catalog must fail the addition rather than silently falling back to the derived vocabulary. Edits that only remove labels do not need the catalog.

- Observation: `task create` does not consult any vocabulary today; it only checks whitespace and newlines, then writes the supplied string.
  Evidence: `internal/ahm/task_create.go`, `taskCreateParsed`.
  Consequence: an advisory catalog should not make `task create` fail when the catalog is malformed. Creation stays catalog-independent; the catalog is a reporting and editing aid in version one.

- Observation: `ahm init` owns a specific set of files and `.ahm/.gitignore` entries, and `.ahm/labels.json` is not among them.
  Evidence: `internal/ahm/install.go`, `managedGitignores`; `internal/ahm/workflow_paths.go`.
  Consequence: `init` must not create, overwrite, ignore, or remove the catalog. `label init` is the only bootstrap path, and a test must pin that `init` leaves an existing catalog byte-identical.

- Observation: `--project` selects task records only, and checkout-relative commands refuse it.
  Evidence: `internal/ahm/root.go`, `detectRootForCheckout`; `docs/references/cli/global-contract.md`.
  Consequence: `task labels` and `task edit` must skip the catalog under `--project`; the new `label` commands must call `detectRootForCheckout` and return the standard usage error for `--project`.

- Observation: the catalog is a project write, not a record write, so it must stay inside `writeOwned`'s project root containment.
  Evidence: `internal/ahm/write.go`, `writeOwned`; `internal/ahm/workflow_paths.go`, `ownedRoots`.
  Consequence: add a `workflowPaths.labelCatalogPath()` accessor and write the catalog through `writeOwned`, never by joining a path at the call site.

- Observation: `label` is a new top-level command, and the CLI documentation parity test inventories every visible top-level command and subcommand.
  Evidence: `internal/ahm/cli_doc_parity_test.go`; `docs/references/cli/commands.md`.
  Consequence: `label` is now in the top-level inventory and `label init` is in the checked `label-subcommands` inventory. Adding `label rename` must extend that block in the same change.

- Observation: task enum parse errors embedded the raw source path, and `collectTasksForPathsDetailed` added the display path again. A home-mode rename refusal therefore leaked the store's absolute machine path.
  Evidence: `validateTaskEnums`, `parseTaskFromData`, and the home-mode manual probe during the M4 review.
  Consequence: `validateTaskEnums` now returns only the content error; the caller that read the record adds its display path once. This also removes the raw path from `doctor`/`index` parse messages.

## Decision Log

- Decision: Make the catalog advisory in version one.
  Rationale: a committed catalog is branch-scoped while home-mode records are shared. Strict rejection would make existing records and branch switches fail. Advisory warnings deliver the documentation and visibility value without that compatibility hazard.
  Date/Author: 2026-12-11, Travis Ennis.

- Decision: Keep the catalog at `.ahm/labels.json` in both record layouts.
  Rationale: it is project-owned vocabulary, not store layout or machine-local state. It belongs in the committed project with `config.json`, not beside the records in the home store.
  Date/Author: 2026-12-11, Travis Ennis.

- Decision: Use a versioned JSON object with an array of label definitions and optional descriptions.
  Rationale: JSON avoids a YAML dependency, the array makes duplicates detectable, and an optional description lets `label init` seed names without inventing prose. Strict decoding makes typos and unsupported versions fail loudly.
  Date/Author: 2026-12-11, Travis Ennis.

- Decision: `label init` seeds every used label plus the default labels `type:task` and `area:unknown`, and never removes or rewrites task records.
  Rationale: a fresh catalog must cover the labels `task create` writes by default, while an existing catalog must keep defined-but-unused entries and descriptions. Merging is idempotent and safe to re-run.
  Date/Author: 2026-12-11, Travis Ennis.

- Decision: `label rename` requires an existing catalog, rewrites records first, writes the catalog second, and regenerates indexes last. It has no aliases in version one.
  Rationale: records are the source of truth and remain resumable if the catalog write fails. Catalog-last means an interrupted run still has the old definition to finish from. Rename rewrites records, so an alias would add a second vocabulary surface without solving a current requirement.
  Date/Author: 2026-12-11, Travis Ennis.

- Decision: Fail a rename before any write when any task record cannot be parsed.
  Rationale: the command promises to rewrite every record carrying `old`, and an unparseable record may still carry it. `label init` can seed the readable records because it leaves labels undefined, but retiring a definition over an uninspected record is not recoverable by rerunning the same command.
  Date/Author: 2026-12-11, Travis Ennis.

- Decision: Treat a real rename as successful with a no-op report when the catalog exists, `old` is absent, `new` is defined, and no record carries `old`.
  Rationale: this is the state left by an interruption after the catalog update. Regenerating indexes in that state finishes the work. A rename where neither name exists is still a usage error.
  Date/Author: 2026-12-11, Travis Ennis.

- Decision: Preserve the no-catalog `task labels` output exactly and add catalog fields only when the catalog exists.
  Rationale: output shapes are a compatibility surface. Pointer fields with `omitempty` let the same summary type emit the old JSON without `description` or `defined` when no catalog is present, while emitting `defined: false` and an empty description in catalog mode.
  Date/Author: 2026-12-11, Travis Ennis.

- Decision: Keep `task create` catalog-independent and read the catalog for `task edit --add-label` only when the add needs the defined vocabulary.
  Rationale: the catalog is advisory, and a malformed project documentation file must not stop task creation. An edit that needs to distinguish a defined label from a typo does need to fail closed. Shared post-mutation validation reads the catalog separately and may report findings without changing either command's result.
  Date/Author: 2026-12-11, Travis Ennis.

- Observation: the M2 review found a wording conflict between the ADR's "`task create` does not read the catalog" guarantee and the planned post-mutation validation call. The implemented contract follows the M2 plan: `task create` does not use the catalog to accept or reject labels, but the shared post-write validation may still report catalog findings as warnings. ADR 036 now distinguishes a command's catalog decision from post-mutation reporting.
  Evidence: a label-free `task edit` or `task create` with a malformed catalog exits 0 and prints a `label_catalog_malformed` warning from `emitPostMutationFindings`.
  Consequence: tests pin the warning on those commands, and the catalog still cannot block task creation.

- Revision: M2 tests assert the full sorted `task labels` row order and cover the malformed-catalog tier in reused mutation-state validation.

- Decision: `label init` skips a used label that cannot satisfy the catalog name grammar, with a warning and no record rewrite.
  Rationale: historical labels are free-form and an advisory catalog must not make bootstrap fail on data it did not author. The skipped label remains used-but-undefined and `doctor` reports it, which points the operator at the record that needs cleanup.
  Date/Author: 2026-12-11, Travis Ennis.

- Decision: Add `validationReport.addInfo` and use it for one aggregate `label_description_missing` finding.
  Rationale: the info tier already exists in the output contract but is unused. Missing descriptions are a completion nudge, not a warning or an error.
  Date/Author: 2026-12-11, Travis Ennis.

- Decision: Under `--project`, do not read the catalog; the new `label` commands refuse `--project`.
  Rationale: `--project` resolves records without a checkout, so no project-owned catalog exists. `task labels` keeps its derived records-only output, and `label init`/`label rename` use `detectRootForCheckout`.
  Date/Author: 2026-12-11, Travis Ennis.

## Outcomes & Retrospective

M1 through M5 are implemented on `feat/label-catalog`. The catalog model validates and writes `.ahm/labels.json` atomically; `task labels`, workflow validation, and `task edit --add-label` consume it without changing the no-catalog behavior. M3 adds `ahm label init`, which merges used labels and defaults into the project catalog, preserves existing definitions, skips unrepresentable historical names with a warning, and supports dry-run and structured output without rewriting task records or indexes. M4 adds `ahm label rename`, which rewrites every affected record in every bucket, preserves the first new label position while collapsing duplicates, updates `updated` timestamps, moves or preserves catalog descriptions, regenerates indexes last, supports both retry interruption points, and fails before writing if a record cannot be parsed. M5 documents the format, advisory policy, home-mode branch-scope limitation, command semantics, no-catalog compatibility, findings, and opt-in adoption across the workflow specification, CLI references, task workflow, upgrade guide, glossary, and CLI overview. The documentation review found four should-fix issues and several nits; all were corrected, and the re-review found no new findings. Final `just docs-md-lint`, `just cli-parity`, `git diff --check`, and `GOTOOLCHAIN=go1.27.5 just ci` pass. Task acceptance and completion remain.

## Context and Orientation

A task record is a Markdown file with a small front-matter block. Its `labels` field is a comma-separated string. The parser in `internal/ahm/tasks.go` turns that string into a list with `parseList`, and the renderer writes it back with `formatList` and `renderTask`. `-` and `[]` are the empty-list sentinels. A task's `Labels` field is still the original string; helpers such as `taskLabelSet` in `internal/ahm/task_list.go` derive a set when needed.

A label currently has no authored definition. `ahm task labels` walks every parsed task, counts each label's total, active, open, and ready occurrences, sorts by label, and prints one line per label. `ahm task edit --add-label` reads the same corpus and accepts only labels some record carries; `ahm task create --labels` accepts any value that passes whitespace and newline checks. The default labels for a new task are `type:task, area:unknown`, written by `task_commands.go`.

A project has two possible record layouts. In `project` mode the records live under `<root>/.ahm/tasks/` and are committed. In `home` mode the records live in a machine-level store, by default `~/.ahm/projects/<key>/tasks/`, and are shared across branches and clones that resolve to the same project key. The committed configuration is `.ahm/config.json`. A `--project` selection resolves records from the store without a checkout; `workflowPaths.isRecordsOnly()` is true for that selection, and project-owned files must not be read or written. `detectRootForCheckout` refuses `--project` for commands that need a checkout.

The new catalog is the committed project file `.ahm/labels.json`. It is not stored in the home store, not owned by `ahm init`, and not moved by `ahm store migrate` or `ahm store adopt`. It is read only from a checkout. The catalog is advisory: its absence means today's behavior; its presence adds definitions, descriptions, and validation warnings.

The existing validation entry points are `validateWorkflowScopedForPathsWithCache` in `internal/ahm/validation.go` (used by `status`, `doctor`, and `prime`) and `validateWorkflowStateForPaths` (used after mutations and index generation). Both already receive the parsed task set. Add the catalog check beside those task checks. `validationReport` in `internal/ahm/validation_report.go` already renders `Info` but has no `addInfo` helper. `status` and `doctor` set the exit code from errors only; warnings and info do not fail.

Record mutations use `withWorkflowRecordLock` from `internal/ahm/lock.go`; `--dry-run` passes `false` so no lock is taken. Record and catalog writes use `writeOwned` from `internal/ahm/write.go`, which checks that the path is inside the project root or the store's project directory. Task-index regeneration is `a.writeIndexes()` in `internal/ahm/indexes.go`; it skips unchanged indexes and runs post-mutation validation.

## Plan of Work

### Milestone 1: Catalog model, path, decoder, and writer

Create `internal/ahm/label_catalog.go`. Define `const labelCatalogRelPath = ".ahm/labels.json"`, `defaultTaskLabels = []string{"type:task", "area:unknown"}`, `labelDefinition` with `name` and optional `description`, and `labelCatalog` with `version` and `labels`. Add `func (p workflowPaths) labelCatalogPath() string` in `internal/ahm/workflow_paths.go`, returning the project-root path from the constant.

Implement `readLabelCatalog(paths workflowPaths) (labelCatalog, bool, error)`. Read through `os.ReadFile`; a missing file returns `(labelCatalog{}, false, nil)`. A present file returns the decoded catalog and `true`. Use a `json.Decoder` with `DisallowUnknownFields` and reject trailing non-whitespace. Validate the version, names, uniqueness, and descriptions in a separate `validateLabelCatalog` so the same rules cover `label init`, `label rename`, `task labels`, and validation. A valid name is non-empty, has no leading or trailing whitespace, no comma, no CR or LF, and is neither `-` nor `[]`. It must also round-trip unchanged through the task label parser; because `parseList` strips `[` and `]` from the ends of the whole labels field, a name beginning or ending with a bracket is rejected. Internal spaces are allowed. A description is optional but must be single-line. An empty `labels` array is valid. A missing `version` or a version other than `1` is an error.

Implement `writeLabelCatalog(paths workflowPaths, cat labelCatalog) error` by marshaling stable, indented JSON with a trailing newline and calling `writeOwned(paths, paths.labelCatalogPath(), data)`. Keep the caller's array order. For empty descriptions, omit the `description` key.

Use the same file for the merge helper `mergeLabelCatalog(existing labelCatalog, required []string) (labelCatalog, []string, error)`. Start from the existing order, preserve every existing definition and description, validate each required name, and append missing names in sorted order. It returns the catalog and the added names for the report. It never removes an entry. `label init` passes the union of used labels and `defaultTaskLabels`; `label rename` uses its own definition-rewrite helper described below.

Update the default label source in `task_commands.go` and the import default in `task_import.go` to derive the string from `defaultTaskLabels` rather than duplicating the literals. The create default is the only production behavior change in `task_commands.go`, and the import default stays behaviorally identical.

### Milestone 2: Read surface and validation

In `internal/ahm/task_list.go`, extend `taskLabelSummary` with `Description *string json:"description,omitempty"` and `Defined *bool json:"defined,omitempty"`. Change `summarizeTaskLabels` to accept an optional `*labelCatalog` (nil preserves today's behavior). When a catalog is present, add a row for every defined label that has no usage with zero counts, set `Defined` on every row, and set `Description` on every row: the definition's description when defined, or an empty string when the label is used but undefined (an empty string is still emitted). Sort rows by label. When no catalog is present, leave both pointers nil so the JSON is byte-identical to today and the text output has no extra fields.

In `taskLabels`, read the catalog only when `!a.workflowPaths().isRecordsOnly()`. A missing catalog is nil. A malformed catalog returns the error. Keep the existing partial-parse warning behavior. In text mode, append a space followed by `defined=true` or `defined=false` and `description=<quoted>` only when the catalog exists; render an empty description as `-`. Use a quoted single-line description so the line remains parseable.

Add `func (r *validationReport) addInfo(code string, path string, message string)` to `validation_report.go`.

Add `validateLabelCatalogRecords(paths workflowPaths, tasks []Task, report *validationReport)` in a new or existing validation file. It returns immediately when `paths.isRecordsOnly()`. It reads the catalog; a missing file produces no finding. A malformed or invalid catalog produces one error-tier `label_catalog_malformed` finding at `paths.displayPath(paths.labelCatalogPath())` with the decoder or validator error. It builds the set of labels used by `tasks`. For each used label not defined, add one warning-tier `task_label_unknown` finding at the catalog path; the message names the label, its record count, the catalog, and `ahm label init`. For defined labels with empty descriptions, add one aggregate info-tier `label_description_missing` finding at the catalog path, with the count. Defined-but-unused labels produce no finding.

Call `validateLabelCatalogRecords` from both `validateWorkflowScopedForPathsWithCache` and `validateWorkflowStateForPaths` when the workflow scope is being checked and the layout is not records-only. Do not run it for the `links` scope. The mutation path should see the same findings as `doctor` after a write.

In `internal/ahm/task_edit.go`, update `validateTaskEditAddedLabels` to read the catalog when `add` is non-empty and the layout is not records-only. If the catalog is absent, keep today's rule exactly: a label is accepted when some record uses it, and an empty corpus accepts anything. If the catalog exists, the accepted vocabulary is every catalog definition plus every label used by a record. Reject any other label with a usage error that names the label, the catalog, and the `task create --labels` escape hatch. When a catalog exists, the existing `len(vocabulary) == 0` early return must not apply: an empty catalog over a label-free corpus rejects any label not defined in it. Only the no-catalog path keeps today's accept-anything rule for an empty corpus. A malformed catalog is an error, not a fallback. The method must keep its current message when no catalog exists. `task create` remains unchanged and does not consult the catalog to validate its labels. Because shared post-mutation validation runs after every successful write, it can still report catalog warnings or errors without changing the mutation's result or exit code.

Update the static help text in `task edit` where it says a label must already be in use; say "in use or defined in `.ahm/labels.json`". The help text cannot vary by whether a catalog exists. Keep the `--force` behavior: it does not override the label check, and the check still runs in dry-run mode.

### Milestone 3: Label command group and bootstrap

Create `internal/ahm/label_commands.go` with `func (a *app) labelCommand() *cobra.Command`, a `label init` command, and a `label rename <old> <new>` command. Register the group in `internal/ahm/cli.go` with `root.AddCommand(a.labelCommand())`. Both commands call `detectRootForCheckout`, so `--project` is refused with the standard usage error. Both use the shared emitter and support `--dry-run`, `--json`, and `--plain`.

Define a `labelInitReport` with the catalog path, a `dry_run` flag, a `created` flag, the sorted `added` names, and a `total` count. Its `RenderText` should print the path and whether it was created, updated, or unchanged; a dry run uses `would` wording. JSON and plain emit the same fields with `added` always as an array.

`label init` runs under `withWorkflowRecordLock(!a.opts.dryRun, ...)`. Under the lock (or without a lock in dry-run), reload tasks with the existing task reader and fail if the records root cannot be read at all; a partial parse warning is allowed and should be reported as a warning. Build the required set from every parsed task's labels plus `defaultTaskLabels`. Validate each used label with the catalog name rules; skip an unrepresentable used label with a warning that names the label and its record count, because historical records are advisory and must not block bootstrap. Read and validate the existing catalog if present. Merge, and if there are additions or the file does not exist, write through `writeLabelCatalog`; otherwise report unchanged and write nothing. Do not rewrite task records and do not regenerate indexes. A dry run computes the same merge and report with no write. If an existing catalog is malformed, return before writing.

`label init` must work in both record layouts. In home mode it reads the shared store records but writes `.ahm/labels.json` in the project. It must not create a catalog in the home store and must not call `ahm init`.

### Milestone 4: Label rename

Implement `label rename` in the same command file. It requires an existing catalog and returns a usage error telling the user to run `ahm label init` if the file is absent. Read and validate the catalog and reject a malformed catalog before taking the lock. Validate both names with the catalog name rules and reject `old == new`. Then run under `withWorkflowRecordLock(!a.opts.dryRun, ...)`.

Under the lock, reload the catalog and all tasks. Fail before any write when a task record cannot be parsed, because the command cannot prove it found every record carrying `old`. `old` must be defined in the catalog, even when records use it; a used-but-undefined `old` returns a usage error naming `ahm label init` and the catalog path so the operator can define or seed it first. If `old` is not defined and `new` is defined with no record carrying `old`, report a no-op (this is the already-renamed state after an interrupted catalog write) and continue to index regeneration; otherwise return the usage error.

If `old` is defined but no records carry it, the rename changes only the catalog. If `old` is used, plan the record rewrites.

Rewrite each affected record atomically. The per-record label function must map every occurrence of `old` to `new`, preserve the position of the first resulting `new`, drop later duplicates, preserve every other label's order, and leave records without `old` untouched. Set the record's `updated` timestamp only when a write is needed, render with `renderTask`, and write with `writeOwned`. Include a package-level `labelRenameHook(stage string) error` that is invoked with `after-records` after the record writes and with `after-catalog` after the catalog write, so tests can prove both retry paths.

After all record writes, update the catalog. If `new` is absent, replace the old definition in place with the new name and the old description. If both are defined, remove the old entry and keep the new entry and its description. Write the catalog atomically. Then call `a.invalidateTasks()` and `a.writeIndexes()` once; do not regenerate indexes in dry-run mode.

Define a `labelRenameReport` with `old`, `new`, `dry_run`, the catalog path (empty when unavailable), `changed`, `records` (the changed record display paths), and `catalog_changed`. Its text output names the old and new names, the record count, and the catalog action, with `would` wording in dry-run. Always regenerate indexes on a successful real run, including the already-renamed no-op, because index writes are idempotent and this is how the command self-heals after an interruption.

### Milestone 5: Tests, documentation, and verification

Write focused tests alongside each milestone. The minimum matrix is:

- Catalog decoding and validation: valid optional descriptions, unknown fields, duplicate names, unsupported version, invalid names, newline descriptions, missing file, and write/read round-trip.
- `task labels` without a catalog: text and JSON remain byte-identical to the existing test's output.
- `task labels` with a catalog: defined-unused zero-count rows, used-undefined `defined: false`, descriptions, sorted order, JSON fields, and malformed-catalog error.
- `doctor` and `status`: `task_label_unknown` warning-tier, `label_catalog_malformed` error-tier with exit 1, `label_description_missing` info-tier with exit 0, no finding when the catalog is absent, and no catalog reading under `--project`.
- `prime`: the same warning- and error-tier findings appear in its limited briefing; info-tier findings are not listed; a repository with no catalog is unchanged.
- `task edit`: defined-but-unused label accepted, used-but-undefined label accepted, unknown label rejected, an empty catalog over a label-free corpus rejects an unknown label, malformed catalog rejected for an addition, removal still works without the catalog, and no-catalog behavior unchanged.
- `label init`: seeds used labels and defaults, preserves existing definitions and descriptions, is idempotent, dry-run writes nothing, malformed catalog writes nothing, partial task parses warn, an unrepresentable used label is skipped with a warning, and the catalog stays in the project in home mode.
- `label rename`: rewrites every bucket, preserves order, dedupes `new`, leaves unrelated records alone, updates timestamps and indexes, moves a description to a new definition, preserves an existing new description, renames a defined-unused label, refuses a used-but-undefined old label with `ahm label init` remediation, dry-run writes nothing, malformed catalog writes nothing, `--project` is refused, and a retry after the catalog write is a no-op that regenerates indexes.
- `ahm init` leaves an existing catalog byte-identical and does not create one.
- `task labels --project` and `task edit --project` ignore a project catalog.

Use the existing test helpers: `projectRoot`, `writeTaskFile`, `runCLI`, `mustRead`, `setupAhmRepo`, `newGitRepo`, and the store-home helpers with `AHM_HOME` pinned to `t.TempDir()`. Every test stays inside a temporary root and must not touch the developer's real store.

Update documentation in the same change:

- `docs/references/cli/commands.md`: add `label` to the top-level inventory, add the `label-subcommands` inventory (`init`, `rename`), add sections for the two commands with their guarantees, dry-run behavior, refusals, exit codes, output shapes, catalog requirement, home-mode warning, and no network or ref operation. Add both commands to the non-task `--dry-run` support list.
- `docs/references/cli/global-contract.md`: add `label` to the command surfaces that refuse `--project`; add the two commands to the `--dry-run` list; describe the catalog output fields and the no-catalog compatibility promise where output modes are described.
- `docs/references/cli/task-commands.md`: update `task create` and `task edit` label semantics, the `--add-label` guarantee and refusal, and the `task labels` section with the catalog fields, defined-unused rows, used-undefined rows, and the no-catalog output promise.
- `docs/references/cli/task-file-format.md`: add `task_label_unknown`, `label_catalog_malformed`, and `label_description_missing` to the finding table with their tiers and paths.
- `docs/references/workflow-spec.md`: add a "Task Label Catalog" section defining the file path, JSON schema, advisory policy, description optionality, name grammar, home-mode branch-scope limitation, and the `init`/`rename` semantics. Update the label paragraph that currently says `task create --labels` is the only path that introduces a label.
- `docs/guides/workflow-upgrades.md`: add an opt-in "Adopting a Label Catalog" section with `ahm label init`, hand-editing descriptions, `doctor` findings, and the fact that no repository is required to migrate.
- `docs/workflow/tasks.md`: tell agents to inspect `ahm task labels` and the catalog when choosing labels; note that a defined-but-unused label is valid and that definitions are advisory in version one.
- `docs/cli.md`: add a short label-catalog overview and link to the command reference; update the `task edit` paragraph.
- `docs/references/glossary.md`: add a label catalog entry and update the task/labels vocabulary entry.
- `ARCHITECTURE.md`: add the new files to the module map, add the catalog to the compatibility surfaces, and record the invariants: project-owned committed file, advisory, checkout-only, no `init` ownership, no store movement, strict decoding, atomic writes, records-before-catalog-before-indexes rename, no network or ref operation.

Do not hand-edit `docs/adr/index.md`; ADR creation already regenerated it. Move this plan to `docs/exec-plans/completed/` only after the implementation and acceptance notes are complete.

## Concrete Steps

The ADR and this plan were produced on the documentation branch:

    cd /Users/travisennis/Projects/ahm
    ahm prime
    git status --short
    just branch docs/label-catalog
    ahm adr next --all-worktrees
    ahm adr create "Add an authored task label catalog" --status accepted --decision-makers "Travis Ennis" --all-worktrees --body-file -

For implementation, start a feature branch from an up-to-date master after this documentation work is integrated:

    cd /Users/travisennis/Projects/ahm
    git switch master
    git pull --ff-only
    just branch feat/label-catalog
    ahm task start 286
    git status --short

Add tests and implementation in the milestone order above. The narrow checks while iterating are:

    go test ./internal/ahm -run 'TestLabel' -count=1
    go test ./internal/ahm -run 'TestTaskLabels' -count=1
    go test ./internal/ahm -run 'TestTaskEdit' -count=1
    go test ./internal/ahm -run 'TestDoctor|TestStatus' -count=1
    just fmt
    just cli-parity
    just docs-md-lint

The final check is:

    just ci

Expect the race test suite to pass, `golangci-lint` to report 0 issues, `govulncheck` to be clean, markdownlint to report 0 issues, and the goreleaser check and snapshot to succeed. Use the repository's documented Go toolchain if the local one has a known vulnerability check failure.

A manual end-to-end check in a temporary project and store is:

    root="$(mktemp -d)"
    export AHM_HOME="$(mktemp -d)"
    cd "$root"
    git init
    ahm init
    ahm task create "First cataloged task" --labels "type:task, area:cli"
    ahm task labels
    ahm --dry-run label init
    ahm label init
    ahm task labels
    ahm --json doctor
    ahm --dry-run label rename area:cli area:command-line
    ahm label rename area:cli area:command-line
    ahm task show 001
    ahm --json doctor

The first `task labels` has no catalog and prints today's count lines. After `label init`, the catalog contains `area:cli`, `type:task`, and `area:unknown`; the second `task labels` adds `defined` and an empty `description` line for each. `doctor` reports one `label_description_missing` info finding, not an error. After the rename, the task's `labels` field and index show `area:command-line`, the catalog no longer defines `area:cli`, and `doctor` reports no unknown label. A dry run leaves the catalog and records byte-identical.

To exercise home mode, repeat with `ahm init` in a temporary Git repository and `AHM_HOME` set to a separate temporary directory; `.ahm/labels.json` must remain in the project while the task records and indexes live under the store's project directory.

## Validation and Acceptance

Acceptance is behavioral:

- With no `.ahm/labels.json`, `ahm task labels` text and JSON match the previous output, `doctor` adds no label finding, `task create` and `task edit` keep today's label rules, and `ahm init` does not create or alter a catalog.
- `ahm label init` creates or extends the catalog from current usage plus `type:task` and `area:unknown`, preserves existing definitions and descriptions, never changes task records, is idempotent, and previews without writing under `--dry-run`.
- With a catalog, `ahm task labels` shows every defined label, including defined-but-unused labels with zero counts; it marks used-but-undefined labels with `defined: false`; it includes descriptions; and it keeps deterministic label ordering.
- `ahm doctor` reports `task_label_unknown` as a warning, `label_catalog_malformed` as an error with exit 1, and `label_description_missing` as info with exit 0. A catalog with no problems adds no finding.
- `ahm task edit --add-label` accepts a label defined in the catalog even if no record uses it, still accepts a label already in use, still rejects an unknown label with exit 2, and fails closed on a malformed catalog. `task create` remains catalog-independent.
- `ahm label rename` rewrites every task in every bucket, preserves unrelated labels, dedupes the new label, updates the catalog description and indexes, and refuses to run without a catalog.
- A dry-run label command writes no catalog, record, index, or lock file. A real label mutation is atomic per file and can be repeated after an interruption.
- The new commands refuse `--project`, and `task labels --project`/`task edit --project` do not read a project catalog.
- The documentation inventories pass `just cli-parity`, and the full `just ci` passes.
- No network or ref operation is introduced, and the catalog is never written into the home store.

The implementation must also demonstrate the retry behavior through both hook stages: after `after-records` interrupts `label rename` between the record writes and the catalog write, rerunning the same command finishes the rename; after `after-catalog` interrupts between the catalog write and index generation, rerunning reports no work and regenerates the indexes.

## Idempotence and Recovery

`label init` is safe to repeat. It merges by name, preserves existing order and descriptions, appends missing names in sorted order, and writes nothing when no bytes would change. A malformed catalog is never partially rewritten. A dry run creates no directories, catalog, lock, or task changes.

`label rename` is safe to repeat. Each record write is atomic and copy-before-replace is inherent in the atomic writer. The catalog update happens after the records, so an interruption before it leaves the old definition available and the next run finishes the remaining records. If the process stops after the catalog update but before index regeneration, the next run sees `old` absent, `new` defined, and no record carrying `old`; it reports a no-op and regenerates the indexes. If the process stops after index regeneration, the next run is a pure no-op. A malformed or absent catalog is refused before any record write. A dry run takes no record lock and writes nothing.

The advisory policy is the recovery rule for home mode: another branch's label is never an error in the current checkout, and the warning points at `ahm label init` or the catalog. A user can remove or redefine labels by editing `.ahm/labels.json`; the next `doctor` reports the resulting state.

## Artifacts and Notes

The catalog format is:

    {
      "version": 1,
      "labels": [
        {
          "name": "area:cli",
          "description": "Command-line interface and argument parsing."
        },
        {
          "name": "type:task"
        }
      ]
    }

The expected `task labels` line in catalog mode is:

    area:cli total=3 active=2 open=1 ready=1 defined=true description="Command-line interface and argument parsing."

A defined-but-unused label has zero counts. A used-but-undefined label has `defined=false` and an empty description rendered as `-`. Without a catalog, the line ends after the `ready=...` field exactly as it does today.

The catalog findings are:

    task_label_unknown: label "area:foo" is used by 2 task records but is not defined in .ahm/labels.json; run 'ahm label init' or edit the catalog
    label_catalog_malformed: label catalog .ahm/labels.json is malformed: <decoder error>
    label_description_missing: 2 label definitions have no description; add descriptions to .ahm/labels.json

The exact messages can be refined in implementation, but the codes, tiers, catalog path, and remediation must remain stable.

## Interfaces and Dependencies

The new production code lives in `internal/ahm/label_catalog.go` and `internal/ahm/label_commands.go`. The required interfaces are:

    const labelCatalogRelPath = ".ahm/labels.json"

    var defaultTaskLabels = []string{"type:task", "area:unknown"}

    type labelDefinition struct {
        Name        string `json:"name"`
        Description string `json:"description,omitempty"`
    }

    type labelCatalog struct {
        Version int              `json:"version"`
        Labels  []labelDefinition `json:"labels"`
    }

    type labelInitReport struct {
        Path    string   `json:"path"`
        DryRun  bool     `json:"dry_run"`
        Created bool     `json:"created"`
        Added   []string `json:"added"`
        Total   int      `json:"total"`
    }

    type labelRenameReport struct {
        Old            string   `json:"old"`
        New            string   `json:"new"`
        Catalog        string   `json:"catalog"`
        DryRun         bool     `json:"dry_run"`
        Changed        bool     `json:"changed"`
        CatalogChanged bool     `json:"catalog_changed"`
        Records        []string `json:"records"`
    }

    func (p workflowPaths) labelCatalogPath() string
    func readLabelCatalog(paths workflowPaths) (labelCatalog, bool, error)
    func decodeLabelCatalog(data []byte) (labelCatalog, error)
    func validateLabelCatalog(cat labelCatalog) error
    func writeLabelCatalog(paths workflowPaths, cat labelCatalog) error
    func mergeLabelCatalog(existing labelCatalog, required []string) (labelCatalog, []string, error)
    func renameLabelDefinition(cat labelCatalog, old string, new string) (labelCatalog, bool)
    func renameTaskLabelValues(labels []string, old string, new string) []string
    func (a *app) labelCommand() *cobra.Command
    func (a *app) labelInit() error
    func (a *app) labelRename(old string, new string) error
    func summarizeTaskLabels(tasks []Task, cat *labelCatalog) []taskLabelSummary
    func validateLabelCatalogRecords(paths workflowPaths, tasks []Task, report *validationReport)
    func (r *validationReport) addInfo(code string, path string, message string)

    var labelRenameHook = func(stage string) error { return nil }

`taskLabelSummary` gains:

    Description *string `json:"description,omitempty"`
    Defined     *bool   `json:"defined,omitempty"`

Reused functions and types include `withWorkflowRecordLock`, `getTasks`, `taskLabelSet`, `parseList`, `formatList`, `renderTask`, `writeOwned`, `writeIndexes`, `displayPath`, `detectRootForCheckout`, and the shared emitter. No new dependency, external command, network call, or Git ref operation is required.

## Revision Notes

- 2026-12-11: M5 complete. Documented the catalog format, name and description rules, advisory policy, no-catalog compatibility, validation tiers and paths, home-mode branch scope and shared-backlog behavior, `label init`/`label rename` semantics, retry ordering, dry-run and locking, and the absence of network or ref operations across the workflow specification, task command reference, finding table, task workflow, upgrade guide, glossary, CLI overview, commands reference, and global output contract. Added the catalog to the README safety write list and corrected the project-selector refusal list. `just docs-md-lint` (81 files, 0 issues), `just cli-parity`, `git diff --check`, and `GOTOOLCHAIN=go1.27.5 just ci` pass. The review found four should-fix documentation issues; all were fixed and the re-review found none.

- 2026-12-11: M4 complete. Added `ahm label rename`, including catalog and name validation, all-bucket rewrites, first-position/deduplicating label mapping, `updated` timestamps, catalog description movement or preservation, records-first/catalog-second/indexes-last ordering, and retry hooks at both interruption points. The report includes old/new names, display-path record lists, dry-run wording, and structured `changed` and `catalog_changed` fields. An unparseable record fails the rename before any write, because the command cannot prove it found every carrier of the old label. Enum parse errors now leave path labeling to their caller, so home-mode refusals render `store:tasks/...` without leaking the absolute store path. CLI inventories, command references, the CLI overview, the architecture map, and this plan are updated. Focused and full tests cover all buckets, dedupe, unrelated records, existing-new descriptions, defined-unused labels, validation refusals, malformed catalogs and unparseable records, dry-run no-write, both retry paths, partial record sets, and home mode.

- 2026-12-11: M3 complete. Added the `label` command group and `label init`, which seeds used labels plus `type:task` and `area:unknown`, preserves existing catalog order and descriptions, appends missing names sorted, warns on partial task parses, skips unrepresentable used names with a warning, and writes only the project catalog. Real runs hold the record lock; dry runs take no lock and write nothing. Text, JSON, and plain reports cover created, updated, unchanged, and dry-run states. Updated the CLI inventories and references, the CLI overview, and the architecture map. Focused tests, `go test ./...`, `just cli-parity`, `just docs-md-lint`, and `GOTOOLCHAIN=go1.27.5 just ci` pass; the first review had no blocking findings, both documentation/plan should-fix items were addressed, and the fresh re-review found no remaining findings.

- 2026-12-11: M2 complete. `task labels` keeps the no-catalog text and JSON output byte-identical, adds defined-unused and used-undefined rows plus `description`/`defined` when a catalog is present, and fails closed on a malformed catalog. Workflow validation now reports `task_label_unknown`, `label_catalog_malformed`, and `label_description_missing` through both the disk-reading and reused mutation paths; `status`, `doctor`, and `prime` pick up the same findings. `task edit --add-label` accepts catalog definitions without changing the no-catalog rule or `task create`. Focused tests cover exact compatibility output, catalog rows, malformed catalogs, empty catalogs, records-only and links-scope skipping, mutation-state reuse, and status/doctor/prime tiers.

- 2026-12-11: M1 review clarification. Catalog names must round-trip through `parseList`; leading or trailing brackets are invalid. The decoder now rejects non-object documents before schema validation, `task import` shares the default-label source, and `label init` will skip unrepresentable historical labels with a warning rather than blocking bootstrap.

- 2026-12-11: Revised after review. Clarified that `task labels` emits an empty description for used-but-undefined rows when a catalog exists, that an empty catalog still rejects unknown additions, that `prime` shows only warning- and error-tier findings, that the label reports always emit their boolean JSON fields, and that `label rename` requires a defined old label. Added deterministic `after-records` and `after-catalog` interruption hooks.

- 2026-12-11: Initial plan. ADR 036 is accepted; implementation has not started.
