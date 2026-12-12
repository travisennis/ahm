# Task File And Validation Formats

This reference covers task Markdown file shape and validation finding codes.

## Task File Format

`ahm` parses a strict YAML-like front matter grammar between `---` delimiters.
The grammar supports `key: value` pairs where keys are alphanumeric with
underscores, and values can be plain text or double-quoted strings. Comment
lines (lines starting with `#`) and blank lines are silently skipped.
Unsupported shapes — keys with spaces or colons, and block scalar indicators
(`|`, `>`) — produce `task_malformed` validation errors.

Required task fields:

- `id`
- `title`
- `status`
- `priority`
- `effort`
- `labels`
- `depends_on`

Optional front matter preserved by task rewrites:

- `created`
- `updated`
- `parent`
- `external_ref`
- `blocked_reason`
- `blocked_ref`

`parent` and `external_ref` are written by `ahm task create` (`--parent`,
`--external-ref`), `ahm task import`, and `ahm task edit <id>`. `task create --external-ref` sets
it at creation; `task edit --external-ref ""` clears it.

`blocked_reason` and `blocked_ref` describe why a task is `Blocked`. They are
written by `ahm task block <id> --reason <text> [--ref <text>]` and are present
only while `status` is `Blocked`: `ahm task unblock`, the automatic unblock `ahm
task complete` performs for satisfied dependents, and any other status
transition clear both fields. `blocked_reason` is required for a Blocked task;
`blocked_ref` is an optional external reference.

Retired front matter preserved as an unknown field:

- `exec_plan` — the link to an ExecPlan that older releases managed. `ahm`
  neither reads nor validates it and never writes a new one; an existing value
  is re-emitted in its original slot, so the file round-trips unchanged.

`depends_on` accepts `-`, `[]`, or a comma-separated list. Rewrites use `-` for
an empty dependency list and comma-separated IDs for non-empty lists.

Task rewrites preserve the parsed body after the top-level task heading. They
rewrite front matter in `ahm`'s canonical order.

## Task Body Sections

### `## Comments`

`task import` can preserve existing comments and cancellation reasons through
the imported Markdown body.

Comments may be appended to any task (active, completed, or cancelled) using
`ahm task comment <id> <text>`. Each comment is a timestamped Markdown line
under a `## Comments` heading in the task body:

```markdown
## Comments

**2026-06-24T18:30:00Z** — Discovered the root cause.

**2026-06-24T18:31:00Z** — _Author Name_: Follow-up observation.
```

The section is created if it does not exist. New comments are appended after
existing ones. The comment command preserves all front matter, body sections,
and unknown fields.

### Sections Owned By Another Command

`## Comments` (written by `task comment`) and `## Cancellation Reason` (written
by `task cancel`) hold machine-generated provenance, so `task edit` treats them
as one-writer sections. `ahm task edit <id> --section Comments` and
`--section "Cancellation Reason"` are usage errors naming the owning command,
and a whole-body `task edit` that would drop either section is refused unless
`--force` is passed. Every other `##` section is editable, and
`--section <name>` rewrites one section without touching the rest of the body.

## Cross-References

A record names another record, or a project file, with either a relative
Markdown link or an `ahm:` reference, for example `[ADR 023](ahm:adr/023)`,
`[task 258](ahm:task/258)`, or `[the CLI reference](ahm:doc/docs/cli.md)`. An
`ahm:` reference resolves by identity, so it survives a task record moving
between lifecycle buckets and a home-store task that has no repository path;
relative links keep their existing resolution and are not migrated. The
[workflow specification](../workflow-spec.md) owns the scheme, its resolution
rules, and the compatibility decision. Examples inside fenced code blocks,
indented code blocks, and inline code spans are not treated as navigation.

## Validation Findings

`status` and `doctor` can emit validation findings in three tiers:

- `errors`: hard validation failures; these set `validation.ok` to `false` and
  make the command exit with code 1.
- `warnings`: workflow inconsistencies that should be fixed but do not change
  `validation.ok`.
- `info`: low-noise advisory findings that do not change `validation.ok`.

The JSON shape includes `errors`, `warnings`, and `info` arrays even when a tier
is empty.

Finding codes:

| Code | Meaning |
| ---- | ------- |
| `metadata_missing` | Workflow metadata `.ahm/config.json` is missing. |
| `metadata_corrupt` | Workflow metadata exists but cannot be read or parsed. |
| `task_records_in_project` | A task record is still in `.ahm/tasks/` while `tasks_location` is `home`, so no command reads it. This is an error-tier finding. |
| `task_record_outside_bucket` | A file that parses as a task record with a front-matter `id` matching its filename stem, but that sits inside the ahm-owned state directory that contains the records root (`.ahm/` in project mode or the store's project directory in `home` mode) outside the `active`, `completed`, and `cancelled` buckets, including in a subdirectory of a bucket, so no command reads it. This error-tier finding names the record path and the bucket to move it to; move it manually and run `ahm index`. A record under an older `.ahm/.tasks/` layout is reported the same way. |
| `store_dir_unreadable` | The configured home store's task records directory is missing or unreadable, so the task list cannot be read. This is an error-tier finding. |
| `store_key_changed` | The project's derived store key no longer matches a registry entry that claims the checkout's resolved path, that entry still holds task records, and the current key's records directory holds none. One error-tier finding is reported per stale entry; each names both keys and the record count, points at the repair (`ahm store adopt --from <old-key>`), and suppresses `store_dir_unreadable` for the missing directory it explains. After one repair, a second stale entry no longer triggers this finding; `store adopt` warns about it after the successful run. |
| `task_dir_unreadable` | A task directory could not be read: a bucket, the records root, a non-directory component above the records root, or another directory scanned for records outside the buckets. The finding path names the unreadable directory, except that an unreadable bucket or a records root blocked by a non-directory component is reported against the records root; the message names the blocking component. |
| `task_unreadable` | A task file could not be read. |
| `task_missing_field` | Task front matter is missing a required field. |
| `task_malformed` | A task could not be parsed or has unsupported enum values. |
| `task_duplicate_id` | The same task ID appears in more than one bucket file. This error names both files and the manual recovery action. |
| `task_duplicate_title` | More than one active task shares a title, compared case-insensitively. This warning-tier finding lists every active record carrying the title; `Completed` and `Cancelled` records are not compared, because recurring work reuses their titles. |
| `task_bucket_mismatch` | A task status does not match its active, completed, or cancelled bucket. |
| `task_dependency_missing` | A task depends on an ID that does not exist. |
| `task_dependency_cycle` | Non-completed, non-cancelled tasks contain a dependency cycle. |
| `task_dependency_cancelled` | A non-completed task depends on a cancelled task, which can never be satisfied. |
| `task_blocked_deps_complete` | A Blocked task has all its dependencies Completed, so it can be unblocked. This is a warning-tier finding. |
| `task_blocked_missing_reason` | A Blocked task has no `blocked_reason`, so why it is blocked is not recorded. This is a warning-tier finding. |
| `task_tracking_children_complete` | A Tracking task has at least one child and every child task is Completed or Cancelled, so only the tracker remains to be closed. This is a warning-tier finding. |
| `label_catalog_malformed` | The optional `.ahm/labels.json` catalog exists but is unreadable or fails strict decoding or schema validation: invalid JSON, unknown fields, an unsupported version, duplicate or invalid names, non-string values, or a description containing CR or LF. This is one error-tier finding at the catalog path; `status` and `doctor` exit 1. Post-mutation workflow validation may surface the same condition as a warning without changing the mutation's result. |
| `task_label_unknown` | A label is used by at least one task record but is not defined in `.ahm/labels.json`. One warning-tier finding is reported per label at the catalog path; it names the label, its record count, and the `ahm label init` or hand-edit remediation. Defined-but-unused labels produce no finding, and a missing catalog produces none of the catalog findings. |
| `label_description_missing` | One or more definitions in `.ahm/labels.json` have no description. This is one aggregate info-tier finding at the catalog path with the count; it does not change `validation.ok`, and `prime` and post-mutation reporting omit info-tier findings. |
| `task_acceptance_missing` | A completed task is missing an acceptance section. |
| `task_acceptance_placeholder` | A completed task acceptance section still contains the seeded `- [ ] TODO` placeholder. |
| `task_acceptance_unchecked` | A completed task acceptance section contains unchecked `- [ ]` or `* [ ]` items. |
| `adr_malformed` | An ADR file could not be parsed or read. |
| `adr_id_mismatch` | An ADR metadata `id` value does not match the numeric filename prefix. |
| `adr_duplicate_id` | Multiple ADR files use the same numeric ADR ID. |
| `adr_invalid_status` | A MADR-profile ADR has a status outside `proposed`, `accepted`, `rejected`, `deprecated`, or `superseded by ADR-NNN`. |
| `adr_supersede_missing` | A MADR-profile ADR status references a missing superseding ADR. |
| `adr_legacy_format` | An ADR uses the legacy bold-metadata format; convert it to MADR front matter manually. This is a warning-tier finding. |
| `generated_index_missing` | A generated workflow index is missing and should be regenerated with `ahm index`. |
| `generated_index_unreadable` | A generated workflow index could not be read. |
| `generated_index_stale` | A generated workflow index differs from the output `ahm index` would write. |
| `generated_index_check_failed` | `ahm` could not render expected generated indexes for validation. |
| `markdown_link_missing` | A Markdown cross-reference inside a task, ADR, or their generated indexes names nothing: a relative link target that does not exist, or an `ahm:` reference that does not resolve. |
| `markdown_link_invalid` | A Markdown link uses the `ahm:` reference scheme but is malformed or ambiguous: a missing or unknown kind, an empty target, a target that resolves to more than one record, or an `ahm:doc/` path that escapes the project root. |
| `markdown_link_check_failed` | A structured-record Markdown link check could not be completed. |
