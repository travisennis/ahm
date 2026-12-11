---
status: accepted
date: 2026-12-10
decision-makers: Travis Ennis
---
# Allow store adoption to repair a changed project key

## Context and Problem Statement

A project's home-store key is derived on every command from the remote Git
selects, or from the SHA-256 of the symlink-resolved project path when no single
remote applies. Adding, removing, or repointing a remote therefore changes the
key without changing the repository. The registry keeps the old key mapped to a
store directory that still holds the records, while the new key resolves a new
empty directory, so the backlog silently disappears.

Task 301a made that split visible. `status`, `doctor`, and `prime` report the
error-tier `store_key_changed` finding for each stale registry entry that claims
the checkout's resolved path, still holds task records, and whose current key
holds none. The finding names the manual repair: list the store, move the
records, regenerate indexes, and unregister the stale entry. That repair is
error-prone because it edits a machine-level store and moves files by hand.

ADR 023 predicted this failure and said the task list would appear empty "until
an adoption command exists and is run." ADR 029 later scoped `ahm store` to the
store's location, registry, and records layout, and named `store migrate` as the
command that moves records between the project and home layouts. No command yet
moves records between two home-store project directories.

The decision is whether such a command belongs in the `store` family, and what
safety contract it must satisfy.

## Decision Drivers

- A repair a person can run from the checkout that needs it, without
  hand-editing `registry.json` or moving store files manually.
- No silent or automatic merge. A renamed remote on a shared machine can mean a
  fork or a second project, so the person must name the source.
- The registry stays derived data, and adoption must never leave a record
  half-written or in two places.
- The move must be resumable and must not weaken write containment, the record
  lock, the store-state lock, or the atomic-write protocol.
- The `store` family must keep one predictable rule even as it gains a second
  record-moving command.
- The detection added by task 301a must point at the repair and clear when the
  repair succeeds.

## Considered Options

- **Adopt automatically when detection fires.** Rejected. Detection proves only
  that two keys claim one path; it cannot prove that the older key is the same
  project. A fork or a second project can legitimately reuse a checkout path or
  a remote name, so an automatic merge would destroy the ambiguity the person
  needs to resolve.
- **Re-point the stale registry entry at the current directory.** Rejected. The
  key is derived again on every command, so re-pointing the old key does not
  make the records visible under the current key, and it leaves two keys
  claiming one directory. Records must move.
- **Add a new top-level `adopt` command.** Rejected. Adoption resolves the same
  store root, registry, and locks as the existing `store` commands and serves
  the same inspect-then-repair sitting. A second top-level group would add
  surface without a distinct audience, which is the reason ADR 029 rejected
  splitting the group.
- **Make adoption store-wide.** Rejected. A command that repairs projects the
  user is not in turns a local repair into a diagnostic policy question. ADR
  029 leaves store-wide diagnostics deliberately open; this decision keeps
  adoption project-scoped and out of that question.
- **Add `store adopt --from <key>` with an explicit source, a preview, and
  conflict refusals.** Chosen. It repairs the incident's failure while keeping
  the identity ambiguity with the person who owns it.

## Decision Outcome

Chosen option: add `ahm store adopt --from <key>` to the `store` family.

Adoption is a second command allowed to move task records, narrowly limited to
relocating one named home-store project entry's records into the current
checkout's derived key directory. It does not change record contents. This
decision does not supersede ADR 029 in full; it partially amends the family's
record-relocation boundary by extending it from a move between the project and
home layouts to a move between two home-store project directories. ADR 029's
rule that the store never owns record contents continues to hold, and ADR 029
carries a note pointing here.

The command is project-scoped. It needs a checkout because the destination key
is derived from that checkout, and it refuses `--project`, which names records
without a checkout. It also requires the current checkout to resolve to home
mode: a project-mode repository must run `ahm store migrate --to home` first,
because adopting records into a store the configuration does not read would
make them invisible. A Git checkout with no `.ahm/config.json` resolves home
and may adopt; a directory with neither `.git` nor `.ahm/config.json` is
refused as unmanaged, matching ADR 029's recording-command rule. `--from`
requires an exact registry key, with no inference, substring match, or
automatic choice. `ahm store list` is the discovery surface. The source entry
must exist, must not be the current key, and must claim the checkout's resolved
path, which is the same path-claim test the `store_key_changed` finding uses.
That requirement prevents adopting an unrelated project's backlog into this
key. A repeat of an adoption that already removed the source entry is
recognized by the surviving entry's `migrated_from` and reports no work when
the source directory, resolved from the key's default directory name, holds no
records; the source-entry requirement applies to a run that still has work to
do.

The command moves records; it never re-points the source entry. It reuses the
`store migrate` protocol: adoption resolves the two paths, acquires both the
source and destination record locks in a deterministic order, then re-reads the
registry, the project states, and the source records and runs the conflict
checks under those locks before the first record moves. Each record is read,
written atomically into the destination through `writeOwned`, and only then
removed from the source; nothing is renamed, so the move does not depend on one
filesystem. An interrupted run is finished by repeating the same command, and a
record that already arrived byte-identically is left in place and its source
removed. Generated task indexes are regenerated under the destination store
directory and removed from the source. The store-state lock covers the project
state and registry writes.

The surviving registry entry is the current derived key's entry. When it does
not exist, adoption creates it with the current key's kind and directory and
inherits the source entry's `created` time, so the project's first observed
creation is not lost. When it exists, its `created` time is kept. The source
entry's `remotes` and `paths` observations are folded in as unique additions,
and the current remote spelling and resolved path are recorded too, so a
repointed remote is visible without waiting for a later `store path`. `next_id`
and `child_suffix_marks` are merged by maximum, because the marks only ever
move up and the destination self-heals from the records present. The surviving
entry records the source key in `migrated_from`. The destination entry is
written before destination index regeneration, and the source entry remains
until the indexes and source cleanup are complete; it is unregistered only
after its records are gone and the destination state and indexes are written.
The source store directory and its `project.json` are left in place, matching
`store unregister`, so the old key's ID marks survive if that
identity ever returns. Adoption's record and derived-file writes stay inside
the destination store directory; its only store-root write is the registry. It
does not rewrite the project's committed `.ahm/.gitignore` or
`docs/adr/index.md`, because adoption changes no project or ADR record.

A source entry that holds no records is finished only when there is evidence of
a move: the destination holds records, the source has a project state file, or
the destination's `migrated_from` names the source. Otherwise adoption reports
no work and leaves the registry alone, so a mistyped but registered key is not
silently deleted.

`migrated_from` is the registry's single provenance value for the most recent
relocation: `store migrate` writes the source layout (`project` or `home`), and
`store adopt` writes the source key. An adoption that follows a layout
migration replaces the earlier layout name. This keeps the registry format
version unchanged and keeps `store list`'s existing field meaningful. The
tradeoff is that the layout provenance is not retained once a later adoption
overwrites it.

Conflicts follow the `store migrate` contract. A destination record with the
same relative path and different bytes, or another bucket holding a record with
the same ID, is refused with exit code 1 and both paths named unless `--force`
is given. With `--force`, adoption overwrites the first and moves the second
alongside its duplicate ID, exactly as `store migrate` does; validation then
reports the duplicate ID, and the person must resolve it. A successful run
leaves no record in two places.

`--dry-run` previews the move without writing, creating a store, or taking a
lock. `--json` and `--plain` report the same `moved`, `written`, and `removed`
structure `store migrate` reports, with `from`, `to`, and `unregistered` added
to name the two keys and the source entry's removal. Conflicts remain errors
rather than report entries, matching `store migrate`; there is no separate
skipped list because a resumed record is still moved out of its source. There
are no `deletions` or `additions` lists because adoption changes no project
files. Because both ends of an adoption are store project directories,
adoption's report and its conflict and destination-collision refusal messages
render paths store-root-relative (`store:projects/<dir>/...`), so a moved pair
or two conflicting records are distinguishable in text; this is the one store
command with that rendering.

Task 301a's `store_key_changed` remediation text changes from the manual move
to `ahm store adopt --from <old-key>`. The finding clears after a successful
adoption because the current key holds records and the source entry is gone.
Adoption also warns after success when another stale entry still claims the
checkout and holds records, because task 301a's finding does not re-fire once
the current key holds records. A project whose key has not changed sees no
behavior change, and adoption performs no network or ref operations beyond the
identity reads every home-mode command already performs.

### Consequences

- Good, because a re-keyed backlog can be repaired with one command that
  previews its work, refuses ambiguous and conflicting cases, and can be
  repeated after an interruption.
- Good, because the source must be named explicitly, so a fork or second
  project cannot be merged by inference.
- Good, because records move rather than the registry being re-pointed, so the
  derived key and the visible backlog agree afterwards.
- Good, because the store family keeps one group and one lock/registry model.
- Bad, because adoption can leave a duplicate task ID when `--force` is used,
  which the user must then resolve.
- Bad, because `migrated_from` records only the latest relocation, so an
  earlier layout migration's provenance is lost after adoption.
- Bad, because the source directory and its state file are left behind, so a
  user who wants the space or the mapping gone still needs a separate cleanup.
- Bad, because the `store_key_changed` finding no longer names the old and
  current directories; `store list` and `store adopt` resolve them from the
  keys.
- Bad, because the `store_key_changed` finding does not re-fire for a second
  stale entry once the current key holds records; adoption warns about the
  remaining entries but repairs only the one named.
- Neutral, because ADR 029's boundary is extended for one record-relocation
  case, not reopened for export, import, or content operations.

## More Information

- Implements task 301b. Task 301a supplies detection, and task 301 tracks the
  overall incident.
- Relates to ADR 023 (home store and registry observations), ADR 029 (store
  family scope), ADR 024 (store-state lock), and ADR 001 (atomic writes and
  concurrency). ADR 029 carries a note recording this partial amendment.
- The adoption design and delivery sequence are in
  `docs/exec-plans/completed/301b-store-adoption-for-a-changed-project-key.md`.
- The command contract belongs in `docs/references/cli/commands.md`; the
  registry provenance rule belongs in `docs/references/workflow-spec.md` and
  the glossary; the recovery procedure belongs in
  `docs/guides/workflow-upgrades.md`.
- The report's and refusal messages' path rendering is store-root-relative
  because adoption compares two store project directories. Other store
  commands keep the existing project-directory-relative `store:tasks/...`
  rendering.
