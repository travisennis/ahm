package ahm

import (
	"fmt"
	"io"
	"sort"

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
  ahm --dry-run label init
  ahm --json label init`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return usageError(fmt.Sprintf("unknown subcommand %q for %q", args[0], cmd.CommandPath()))
			}
			return usageError("label requires a subcommand\n  ahm label init")
		},
	}
	label.AddCommand(a.labelInitCommand())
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
