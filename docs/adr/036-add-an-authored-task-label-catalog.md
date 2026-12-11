---
status: accepted
date: 2026-12-11
decision-makers: Travis Ennis
---
# Add an authored task label catalog

## Context and Problem Statement

Task labels are free-form front-matter strings. `ahm task labels` derives a
vocabulary by counting the labels that records happen to carry. `ahm task
create --labels` accepts any label, and `ahm task edit --add-label` accepts a
label only when some record already carries it. There is no authored source of
truth, no description of what a label means, and no way to see a label that is
defined but currently unused. An agent choosing labels guesses at intent, and a
mistyped label can enter through `task create` and spread.

A committed catalog would give the project an authored vocabulary and let
`ahm` document and validate it. The difficult constraint is storage. In home
mode, task records are shared across branches and clones that resolve to the
same project key, while a committed catalog is checkout-scoped. A label used by
another branch's records can therefore be absent from the current branch's
catalog. Treating the catalog as authoritative in version one would make branch
switching break existing records.

## Decision Drivers

- Make the label vocabulary authored without making historical records invalid.
- Preserve every existing command and output when no catalog exists.
- Keep the catalog in the project, where it can be reviewed and versioned with
  the workflow that uses it.
- Avoid a YAML dependency, GitHub-specific fields, network operations, and ref
  operations.
- Keep the command surface small. Definitions are hand-editable text; `ahm`
  should add commands only for work a text editor cannot do safely.
- Keep writes atomic and inside the existing project-owned write boundary.
- Make bootstrap possible in an existing repository with dozens of labels.
- Give a label a safe retirement path without introducing aliases in version
  one.

## Considered Options

- **Make the catalog authoritative immediately.** Rejected. Home-mode records
  are shared across branches while a committed catalog is branch-scoped. Strict
  rejection would make a label used by another branch look like a typo, and an
  existing backlog could become unwritable after a branch switch.
- **Use `.github/labels.yml` as the source of truth.** Rejected. That format
  requires a YAML parser and carries GitHub-only fields such as color. It would
  make `ahm` a consumer of another tool's schema, while cross-tool sync is not
  a requirement.
- **Store the catalog in the home store beside the records.** Rejected. It
  would align with home-mode sharing, but the vocabulary would become
  machine-local, unversioned, and absent from clones. Keeping a committed
  catalog as well would create two sources of truth.
- **Add a full `label add|edit|remove` family.** Rejected. Definitions and
  descriptions are a hand-editable JSON document. A CRUD family would add CLI,
  documentation, output, and atomic-write surface without doing work a text
  editor cannot do, contrary to ADR 026's preference for hand-edited workflow
  configuration.
- **Support aliases in version one.** Rejected. Rename rewrites every record,
  so no record keeps the old spelling. Aliases would add canonicalization,
  collision rules, and a second vocabulary surface that the advisory model
  does not need. They can be added later with a schema version if an external
  consumer requires stable old spellings.
- **Add an advisory, committed JSON catalog with `label init` and `label
  rename`.** Chosen. It makes the vocabulary authored, keeps historical records
  valid, and gives bootstrap and retirement a deterministic path.

## Decision Outcome

Chosen option: add an advisory, project-owned label catalog at
`.ahm/labels.json`, with `ahm label init` and `ahm label rename` as the only
new commands.

### Authority and rollout

The catalog is advisory in version one. With no catalog, every command behaves
exactly as it does today. With a catalog, the catalog defines the preferred
vocabulary, but it does not reject an unknown label written through `task
create`. `ahm doctor` reports used-but-undefined labels as warnings. Historical
records never become invalid. There is no `label_policy` configuration key in
version one. Strict enforcement is a later decision after the catalog has been
used and the home-mode behavior is understood.

`task edit --add-label` accepts a label when it is defined in the catalog or
already used by a task. It continues to reject a label that is neither, which
preserves the existing typo guard. `task remove-label` remains unvalidated
because removing an absent label is an idempotent no-op. `task create` does not
consult the catalog to decide whether a label is valid: an advisory catalog
must not block the command that creates work. After any successful mutation,
the shared workflow validation reads the catalog and can report the same
error- and warning-tier findings as `doctor`; those findings are emitted as
warnings and do not change the mutation's result or exit code.

Commands that read the catalog for their own decision fail closed on malformed
JSON. `task labels`, `label init`, `label rename`, and a `task edit --add-label`
that needs the defined vocabulary report the malformed catalog instead of
silently falling back to the derived vocabulary. `task edit` operations that do
not add a label do not consult the catalog for the edit; their post-mutation
validation can still report catalog findings. Under `--project`, which selects
task records without a checkout, no catalog is read and the existing
records-only behavior is unchanged.

### Location and ownership

The catalog is the committed project file `.ahm/labels.json`, in both project
and home record layouts. It describes the project's vocabulary, not where the
records live or which machine holds them. `ahm init` does not create,
reconcile, overwrite, or remove it. `ahm store migrate` and `ahm store adopt`
do not move it. It becomes project-owned after its first write.

The catalog is checkout-scoped. `--project` selects records without a checkout,
so it cannot read the catalog: `task labels` falls back to its derived view
there, and `ahm label` commands refuse `--project` with a usage error.
`--all-projects` belongs only to `task list` and `task ready`, so no label
surface sees it. A home-mode checkout still reads its own project's catalog even though
its records are shared. If another branch's records carry a label this branch
has not defined, `doctor` warns; it does not fail.

### Format

The file is a versioned JSON object with an array of label definitions:

    {
      "version": 1,
      "labels": [
        {
          "name": "area:cli",
          "description": "Command-line interface and argument parsing."
        }
      ]
    }

The array, rather than an object keyed by name, makes duplicate names
detectable and preserves authoring order. The decoder is strict: unknown
fields, duplicate names, invalid names, an unsupported version, a non-object
payload, or a value that is not a string are errors. Names are exact and
case-sensitive. A valid name is a non-empty label value representable in the
task front-matter list: no leading or trailing whitespace, no comma, no CR or
LF, and not the `-` or `[]` empty-list sentinel. It must round-trip unchanged
through the task label parser, so it cannot begin or end with `[` or `]`.
Internal spaces are allowed.
Descriptions are optional single-line strings; they cannot contain CR or LF.
There is no color field and no YAML form.

A missing `description` is valid. `task labels` renders an empty description
as `-` in text output and as an empty string in JSON. `doctor` emits one
aggregate `label_description_missing` info finding when defined labels lack
descriptions. It does not fail or warn, and bootstrap does not have to invent
placeholder prose.

### Bootstrap and compatibility

`ahm label init` is the only bootstrap path. It creates the catalog when it is
absent and merges when it is present. It adds every label used by any task in
the resolved records root, including active, completed, and cancelled buckets,
plus the two default labels written by `task create` (`type:task` and
`area:unknown`), so a fresh catalog covers the default creation path even
before any task exists. A used label that cannot satisfy the catalog name
grammar is skipped with a warning naming the label and its record count; task
records are never rewritten, and the label remains visible as used-but-undefined.
It preserves existing definitions and descriptions,
never removes a defined-but-unused label, never changes a task record, and is
idempotent. It supports `--dry-run`, `--json`, and `--plain`, refuses
`--project`, and writes the project catalog atomically.

`ahm init` is unchanged. It does not create a catalog, and a repository without
one keeps the derived vocabulary with no new finding. The first `label init`
is an explicit opt-in. The first `label init` on this repository seeds the 37
labels currently in use, after which the operator can add descriptions and any
defined-but-unused labels by hand. `ahm label init` includes the default labels
so a new project with no records still has a usable starting point.

### Read and validation contract

`ahm task labels` remains the read surface. Without a catalog, its text and JSON
output are byte-identical to today. With a catalog, it merges definitions with
usage: defined-but-unused labels appear with zero counts, used-but-undefined
labels appear with `defined: false`, and each row gains `description` and
`defined`. Rows remain sorted by label. Text output appends the new fields to
the existing count prefix; empty descriptions render as `-`.

`ahm status`, `ahm doctor`, and `ahm prime` run the same workflow validation.
`status` and `doctor` add these findings to their reports; `prime` includes the
error- and warning-tier findings in its briefing but does not list info-tier
findings. A repository with no catalog adds none of them.

- `task_label_unknown` is a warning for each label used by at least one task
  but absent from the catalog. The message names the label, its record count,
  and the catalog, and points at `ahm label init`. It exits 0.
- `label_catalog_malformed` is an error for an unreadable file, invalid JSON,
  unknown fields, duplicate names, invalid names or descriptions, or an
  unsupported version. `status` and `doctor` exit 1. `prime` includes it at
  error severity without changing its exit code, and a successful mutation
  surfaces it as a warning without changing its result.
- `label_description_missing` is one info-tier finding when defined labels lack
  descriptions. It does not fail `status` or `doctor`, and `prime` and
  post-mutation reporting omit info-tier findings. The info tier already exists
  in the validation report and becomes used for the first time here.

Defined-but-unused labels produce no validation finding; they are visible in
`task labels`. `task list`, `task ready`, and `task search` do not validate
filter labels; an unknown filter simply matches nothing. Under `--project`, no
catalog is read, so none of these catalog findings fire and `task labels`
retains its derived output.

### Commands

The only new commands are `ahm label init` and `ahm label rename`. Both are
checkout-scoped and therefore refuse `--project`; both support `--dry-run`,
`--json`, and `--plain`; both take the record lock for a real mutation and no
lock for a preview. Definitions and descriptions are edited directly in JSON.
There is no `label add`, `label edit`, `label remove`, or `label list` in
version one; `task labels` is the list.

`ahm label rename <old> <new>` retires a label. It requires an existing catalog
and reports the records it will change and the catalog action it will take. Under the record
lock it rewrites every task in every bucket that carries `old`, preserving the
position of the first replacement label, collapsing duplicates when `new` is
already present, leaving unrelated records untouched, and stamping `updated`
on each rewritten record. It updates the catalog after the record writes: if
`new` is not defined, the old description moves to it; if `new` is already
defined, its description wins and the old entry is removed. It then regenerates
the task indexes. Each record write is atomic. If an interruption occurs before
the catalog update, the old definition still exists and the command can be
rerun. If it occurs after the catalog update but before index regeneration, the
records and catalog already describe the rename; rerunning the same command is
a no-op that regenerates the indexes. There is no alias mode in version one.

The command refuses to proceed when the catalog is absent or malformed, when
`old` and `new` are equal, when either name is invalid, or when `old` is not
defined in the catalog. A used-but-undefined label must be defined first, for
example by running `ahm label init` to seed current usage or by editing the
catalog; this keeps the old definition available while the records are being
rewritten. The one exception is the already-renamed state: when the catalog
no longer defines `old`, defines `new`, and no record carries `old`, rerunning
the command reports no work and regenerates the indexes. A rename of a defined-but-unused label
changes the catalog and no records. A rename of a defined label that records
still use rewrites those records. Home-mode rename rewrites the shared backlog
and the current checkout's catalog; the command warns that the records are
shared across branches.

### Consequences

- Good, because the vocabulary becomes authored and labels gain descriptions
  without invalidating historical records.
- Good, because the advisory policy is safe for branch-scoped catalogs over
  shared home-mode records.
- Good, because `label init` bootstraps an existing repository from the labels
  it already uses, and `label rename` is the one operation a text editor cannot
  safely perform across records.
- Good, because no YAML dependency, GitHub sync, network operation, or ref
  operation is introduced.
- Bad, because the catalog can drift from the records and only warns.
- Bad, because a home-mode label used on another branch is undefined in the
  current checkout until that branch's catalog is updated; the warning is
  expected, not a hard error.
- Bad, because definitions and descriptions require hand editing, and
  `label rename` requires the opt-in catalog.
- Bad, because aliases and strict enforcement are deferred.
- Bad, because adding `description` and `defined` to `task labels` makes the
  structured row shape different in catalog mode; the no-catalog shape is
  deliberately preserved.
- Neutral, because the catalog stays out of the store and out of `ahm init`'s
  managed-file set; moving records between layouts does not move it.

## More Information

- Implements task 286, `Add an authored task label catalog`.
- Relates to ADR 022 (tasks-and-ADRs records CLI), ADR 026 (hand-edited
  workflow configuration), ADR 029 (store scope is mapping and layout), and ADR
  001 (atomic writes and concurrency).
- The delivery sequence and test matrix are in
  `docs/exec-plans/active/286-add-an-authored-task-label-catalog.md`.
- The command contract belongs in `docs/references/cli/commands.md`; the task
  read/edit changes belong in `docs/references/cli/task-commands.md`; the file
  format and findings belong in `docs/references/workflow-spec.md` and
  `docs/references/cli/task-file-format.md`; the opt-in upgrade note belongs in
  `docs/guides/workflow-upgrades.md`.
