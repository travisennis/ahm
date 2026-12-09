---
status: accepted
date: 2026-12-09
---
# Allocate ADR IDs across worktrees with an explicit floor

## Context and Problem Statement

`ahm adr create` allocates from the current checkout only: it scans
`docs/adr/` for the highest existing number and writes the next one. A
repository with linked worktrees can therefore hand the same number to two
ADRs on two branches, and the collision appears only at merge. The generated
`docs/adr/index.md` cannot be the cross-branch source of truth because it is
derived and may be gitignored.

A second collision class comes from numbers a project reserves in prose before
the record exists. ADR numbers are often claimed in a worklog or initiative
document ahead of writing the ADR, and `ahm` cannot see those reservations.

## Decision Drivers

- Two checkouts of one repository must be able to allocate the same ADR ID
  only when the allocation itself observed both checkouts.
- Projects must be able to raise the allocation above a number reserved in
  project-specific prose without `ahm` reading that prose.
- The default single-checkout allocation must not change, and `ahm` must not
  require Git for the plain `adr create` path.
- Worktree reads must stay read-only and tolerate missing or broken worktrees.
- An allocation that collides with an existing record must fail before any
  write.

## Considered Options

- Add worktree and floor inputs to the existing `nextADRID` helper only. This
  keeps allocation implicit and gives scripts no read-only way to preview an
  ID.
- Add a shared allocator with `ahm adr next` and `ahm adr create` entry
  points. The preview command is the documented interface, and `create` uses
  the same code path.
- Scan project prose for reserved numbers. This couples `ahm` to each
  project's note layout and makes allocation depend on unrelated files.
- Store reservation records in `.ahm`. This adds a second numbering format
  and a lifecycle for it.

## Decision Outcome

Chosen option: add one allocator with two entry points.

`ahm adr next [--all-worktrees] [--min N]` is read-only, takes no workflow
lock, and prints the next zero-padded ID. `--json` and `--plain` report
`id`, `max_existing`, `source`, and any skipped-worktree warnings. Text output
is only the ID, matching `adr create`.

`ahm adr create [--all-worktrees] [--min N]` allocates through the same
allocator under the existing workflow record lock.

`--all-worktrees` enumerates `git worktree list --porcelain` from the resolved
root and scans the ADR filenames in each worktree's `docs/adr` directory. A
missing or unreadable worktree warns once and is skipped; it does not fail the
command or hide the other worktrees. The current checkout is always scanned,
and `--all-worktrees` outside a Git repository is a runtime error.

`--min N` raises the floor: the allocation is `max(current max + 1, N)`. A
floor at or below the current max is a no-op, never an override. If the
selected ID already exists in the scanned scope, `adr create` fails before
writing and names the existing path; renaming or removing that file, or raising
the floor, is the repair. This check applies to the default allocation too, and
a malformed filename that begins with the selected three-digit number reserves
it.

The numbering space is bounded at `000`-`999`, the filenames the ADR parser
accepts. Allocation fails when the next ID would exceed `999` instead of
writing a four-digit filename that later allocations cannot see.

The allocator reports the source of the maximum as `current`, the worktree
path, or `min`. The default allocation number stays the existing
single-checkout next number: without `--all-worktrees` and `--min`, only the
current checkout is scanned.

`ahm` does not scan `worklog.md`, initiative prose, or any other project file.
`--min` is the extension point: a project wrapper computes its reserved
high-water mark and passes `--min <reserved + 1>`.

### Consequences

- Good, because two worktrees can observe each other's ADR records when the
  caller opts in, instead of colliding silently at merge.
- Good, because prose reservations remain project-owned while the mechanical
  floor is testable and documented.
- Good, because `adr next` previews exactly what `adr create` will allocate.
- Good, because allocation fails at the three-digit ceiling instead of
  writing a filename the ADR parser cannot read.
- Bad, because the record lock stays per checkout, so `--all-worktrees` narrows
  the collision window but does not close a simultaneous allocation race.
- Bad, because a malformed file that begins with the next number stops
  `adr create` until the file is renamed or the floor is raised.
- Bad, because a worktree path that is unreadable is only reported as a
  warning; allocation proceeds without its records.
- Bad, because reservations in prose still require a consumer wrapper and are
  not enforced by `ahm`.

## More Information

- Implements task 303.
- The command contract is documented in
  `docs/references/cli/commands.md` and `docs/cli.md`; numbering guidance is
  in `docs/workflow/adrs.md`.
