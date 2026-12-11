package ahm

import (
	"fmt"
	"io"
	"sort"
	"time"

	"github.com/spf13/cobra"
)

// labelInitReport is the structured result of `ahm label init`. Added is always
// an array, including when the catalog already covers every seed label.
type labelInitReport struct {
	Path    string   `json:"path"`
	DryRun  bool     `json:"dry_run"`
	Created bool     `json:"created"`
	Added   []string `json:"added"`
	Total   int      `json:"total"`
}

// RenderText prints the catalog action and the names this run would add, with
// dry-run wording in preview mode.
func (r labelInitReport) RenderText(w io.Writer) error {
	switch {
	case r.Created && r.DryRun:
		if _, err := fmt.Fprintf(w, "would create %s\n", r.Path); err != nil {
			return err
		}
	case r.Created:
		if _, err := fmt.Fprintf(w, "created %s\n", r.Path); err != nil {
			return err
		}
	case len(r.Added) > 0 && r.DryRun:
		if _, err := fmt.Fprintf(w, "would update %s\n", r.Path); err != nil {
			return err
		}
	case len(r.Added) > 0:
		if _, err := fmt.Fprintf(w, "updated %s\n", r.Path); err != nil {
			return err
		}
	case r.DryRun:
		if _, err := fmt.Fprintf(w, "would leave %s unchanged\n", r.Path); err != nil {
			return err
		}
	default:
		if _, err := fmt.Fprintf(w, "unchanged %s\n", r.Path); err != nil {
			return err
		}
	}
	for _, label := range r.Added {
		if _, err := fmt.Fprintf(w, "  add %s\n", label); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintf(w, "total: %d\n", r.Total)
	return err
}

// labelRenameReport is the structured result of `ahm label rename`. Records
// always carries an array so consumers can distinguish a no-op from a missing
// field.
type labelRenameReport struct {
	Old            string   `json:"old"`
	New            string   `json:"new"`
	Catalog        string   `json:"catalog"`
	DryRun         bool     `json:"dry_run"`
	Changed        bool     `json:"changed"`
	CatalogChanged bool     `json:"catalog_changed"`
	Records        []string `json:"records"`
}

// RenderText names the rename, the affected record count, and the catalog
// action. Dry-run wording applies to the action line and catalog line.
func (r labelRenameReport) RenderText(w io.Writer) error {
	action := "rename"
	if r.DryRun {
		action = "would rename"
	}
	if _, err := fmt.Fprintf(w, "%s %s -> %s\n", action, r.Old, r.New); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "records: %d\n", len(r.Records)); err != nil {
		return err
	}
	for _, path := range r.Records {
		if _, err := fmt.Fprintf(w, "  %s\n", path); err != nil {
			return err
		}
	}
	catalogAction := "unchanged"
	switch {
	case r.CatalogChanged && r.DryRun:
		catalogAction = "would update"
	case r.CatalogChanged:
		catalogAction = "updated"
	}
	_, err := fmt.Fprintf(w, "catalog: %s %s\n", catalogAction, r.Catalog)
	return err
}

func (a *app) labelCommand() *cobra.Command {
	label := &cobra.Command{
		Use:   "label",
		Short: "Manage the project's authored label catalog",
		Long: `Manage the project's authored task-label catalog at .ahm/labels.json.

The catalog is an optional, committed project file. It is advisory: task labels
remain valid without a definition, and the file is not created or managed by
'ahm init'. With a catalog, 'ahm task labels' adds descriptions and
defined-but-unused rows, 'ahm doctor' warns about labels used without a
definition, and 'ahm task edit --add-label' accepts every defined label.

Examples:
  ahm label init
  ahm label rename area:cli area:command-line
  ahm --dry-run label init
  ahm --json label init`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return usageError(fmt.Sprintf("unknown subcommand %q for %q", args[0], cmd.CommandPath()))
			}
			return usageError("label requires a subcommand\n  ahm label init\n  ahm label rename <old> <new>")
		},
	}
	label.AddCommand(a.labelInitCommand())
	label.AddCommand(a.labelRenameCommand())
	return label
}

func (a *app) labelInitCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "init",
		Short: "Seed the label catalog from task usage",
		Long: `Create or extend .ahm/labels.json from the labels task records use.

The catalog is seeded with every used label plus the defaults 'type:task' and
'area:unknown'. Existing definitions, descriptions, and order are preserved,
and missing names are appended in sorted order, so the command is idempotent.
A used label whose name the catalog cannot store is skipped with a warning
rather than blocking bootstrap.

The command never rewrites task records or regenerates indexes. In home mode it
reads the shared store records but writes the catalog in the project checkout;
it never creates a catalog in the store. The command refuses --project, and a
malformed catalog is an error and is left untouched.

Supports --json, --plain, and --text output. Use --dry-run to preview the merge
without writing the catalog or taking the record lock.

Examples:
  ahm label init
  ahm --dry-run label init
  ahm --json label init`,
		Args: noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.detectRootForCheckout(); err != nil {
				return err
			}
			return a.labelInit()
		},
	}
}

func (a *app) labelRenameCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "rename <old> <new>",
		Short: "Rename a catalog label in every task record",
		Long: `Rename a defined catalog label and rewrite every task record that carries it.

The catalog must exist and define the old label. Both names use the catalog
name rules, and old and new must differ. Every record in the active, completed,
and cancelled buckets is rewritten; the first new label keeps its position,
duplicate new labels collapse, unrelated labels and records are untouched, and
rewritten records receive a new updated timestamp.

Records are written first, the catalog second, and indexes last. When new is
not defined, the old description moves to it; when new is already defined, its
description wins and the old entry is removed. An interrupted run can be
repeated safely. After the catalog has been updated, a rerun reports no work and
regenerates indexes.

In home mode the command rewrites the shared store backlog and warns that the
records are shared across branches; the catalog remains in the project
checkout. It refuses --project and a missing or malformed catalog. An
unreadable records root or any record that cannot be parsed also fails before a
write, because every record carrying the old label must be found. A used but
undefined old label must be seeded or defined first, for example with
'ahm label init'.

Supports --json, --plain, and --text output. Use --dry-run to preview the
rewrite without taking the record lock or writing records, the catalog, or
indexes.

Examples:
  ahm label rename area:cli area:command-line
  ahm --dry-run label rename area:cli area:command-line
  ahm --json label rename type:bug type:defect`,
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) != 2 {
				return usageError("label rename requires an old and new label\n  ahm label rename <old> <new>")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.detectRootForCheckout(); err != nil {
				return err
			}
			return a.labelRename(args[0], args[1])
		},
	}
}

// labelRenameHook lets tests pause between the record writes, the catalog
// write, and index regeneration.
var labelRenameHook = func(stage string) error { return nil }

// labelRename retires one catalog label. The pre-lock catalog read rejects a
// missing or malformed catalog before the record lock creates any state; the
// locked read then makes the decision against the bytes the mutation uses.
func (a *app) labelRename(oldLabel string, newLabel string) error {
	defer a.emitWarnings()
	if oldLabel == newLabel {
		return usageError("label rename requires two different labels")
	}
	if err := validateLabelCatalogName(oldLabel); err != nil {
		return usageError(fmt.Sprintf("label rename old label: %v", err))
	}
	if err := validateLabelCatalogName(newLabel); err != nil {
		return usageError(fmt.Sprintf("label rename new label: %v", err))
	}

	paths := a.workflowPaths()
	_, present, err := readLabelCatalog(paths)
	if err != nil {
		return err
	}
	if !present {
		return usageError(labelRenameMissingCatalogError(paths))
	}

	var report labelRenameReport
	err = a.withWorkflowRecordLock(!a.opts.dryRun, func() error {
		paths := a.workflowPaths()
		catalog, present, err := readLabelCatalog(paths)
		if err != nil {
			return err
		}
		if !present {
			return usageError(labelRenameMissingCatalogError(paths))
		}

		tasks, readErr, parseErr := collectTasksForPathsDetailed(paths)
		if readErr != nil {
			return readErr
		}
		if parseErr != nil {
			// A bulk rename must not retire a definition while an unparseable
			// record may still carry it. Unlike label init, which can seed the
			// readable records, this command cannot finish the rewrite safely.
			return fmt.Errorf("label rename cannot scan all task records: %w", parseErr)
		}

		oldDefined, newDefined := false, false
		for _, definition := range catalog.Labels {
			switch definition.Name {
			case oldLabel:
				oldDefined = true
			case newLabel:
				newDefined = true
			}
		}

		affected := make([]Task, 0)
		for _, task := range tasks {
			if taskLabelSet(task)[oldLabel] {
				affected = append(affected, task)
			}
		}

		catalogPath := paths.displayPath(paths.labelCatalogPath())
		if !oldDefined {
			if newDefined && len(affected) == 0 {
				report = labelRenameReport{
					Old:     oldLabel,
					New:     newLabel,
					Catalog: catalogPath,
					DryRun:  a.opts.dryRun,
					Records: []string{},
				}
				if a.opts.dryRun {
					return nil
				}
				a.invalidateTasks()
				return a.writeIndexes()
			}
			return usageError(fmt.Sprintf(
				"label rename %q -> %q: label %q is not defined in %s; run `ahm label init` or define it in the catalog before renaming",
				oldLabel, newLabel, oldLabel, catalogPath))
		}

		updatedCatalog, catalogChanged := renameLabelDefinition(catalog, oldLabel, newLabel)
		records := make([]string, 0, len(affected))
		for _, task := range affected {
			records = append(records, paths.displayPath(task.Path))
		}
		report = labelRenameReport{
			Old:            oldLabel,
			New:            newLabel,
			Catalog:        catalogPath,
			DryRun:         a.opts.dryRun,
			Changed:        len(affected) > 0 || catalogChanged,
			CatalogChanged: catalogChanged,
			Records:        records,
		}

		if paths.inStore() && len(affected) > 0 {
			a.addWarning("task records are shared across branches in home mode; this rename rewrites the shared backlog, not just this checkout")
		}
		if a.opts.dryRun {
			return nil
		}

		now := time.Now().Format(time.RFC3339)
		for _, task := range affected {
			updated := task
			updated.Labels = formatList(renameTaskLabelValues(parseList(task.Labels), oldLabel, newLabel))
			updated.Updated = now
			if err := writeOwned(paths, task.Path, []byte(renderTask(updated))); err != nil {
				return err
			}
		}
		if err := labelRenameHook("after-records"); err != nil {
			return err
		}
		if catalogChanged {
			if err := writeLabelCatalog(paths, updatedCatalog); err != nil {
				return err
			}
			if err := labelRenameHook("after-catalog"); err != nil {
				return err
			}
		}
		a.invalidateTasks()
		return a.writeIndexes()
	})
	if err != nil {
		return err
	}
	return a.emit(report)
}

func labelRenameMissingCatalogError(paths workflowPaths) string {
	return fmt.Sprintf("label rename requires a label catalog at %s; run `ahm label init` first", paths.displayPath(paths.labelCatalogPath()))
}

// labelInit plans the merge under the record lock, so the used-label set cannot
// change between the scan and the catalog write. A dry run takes no lock and
// writes nothing.
func (a *app) labelInit() error {
	defer a.emitWarnings()
	var report labelInitReport
	err := a.withWorkflowRecordLock(!a.opts.dryRun, func() error {
		paths := a.workflowPaths()
		tasks, readErr, parseErr := collectTasksForPathsDetailed(paths)
		if readErr != nil {
			return readErr
		}
		if parseErr != nil {
			a.addWarning("some task files could not be parsed and were skipped")
		}

		required := labelInitRequiredNames(tasks, paths, a.addWarning)
		existing, present, err := readLabelCatalog(paths)
		if err != nil {
			return err
		}
		merged, added, err := mergeLabelCatalog(existing, required)
		if err != nil {
			return err
		}
		if added == nil {
			added = []string{}
		}
		report = labelInitReport{
			Path:    paths.displayPath(paths.labelCatalogPath()),
			DryRun:  a.opts.dryRun,
			Created: !present,
			Added:   added,
			Total:   len(merged.Labels),
		}
		if a.opts.dryRun || (present && len(added) == 0) {
			return nil
		}
		return writeLabelCatalog(paths, merged)
	})
	if err != nil {
		return err
	}
	return a.emit(report)
}

// labelInitRequiredNames is the union of every used label the catalog can store
// and the default labels. Historical records are free-form, so an
// unrepresentable label warns and stays out of the catalog instead of failing
// bootstrap.
func labelInitRequiredNames(tasks []Task, paths workflowPaths, warn func(string, ...any)) []string {
	usage := map[string]int{}
	for _, task := range tasks {
		for label := range taskLabelSet(task) {
			usage[label]++
		}
	}
	used := make([]string, 0, len(usage))
	for label := range usage {
		used = append(used, label)
	}
	sort.Strings(used)

	required := append([]string(nil), defaultTaskLabels...)
	for _, label := range used {
		if err := validateLabelCatalogName(label); err != nil {
			warn("used label %q in %d task record(s) cannot be stored in %s and was skipped: %v",
				label, usage[label], paths.displayPath(paths.labelCatalogPath()), err)
			continue
		}
		required = append(required, label)
	}
	return required
}
