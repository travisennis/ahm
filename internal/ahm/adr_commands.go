package ahm

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

// adrTransitions defines which source statuses each lifecycle command target
// accepts. The idempotent case (current status == target status) is always
// allowed without consulting this table. Terminal statuses (rejected,
// deprecated, superseded by ADR-NNN) are not listed because they have no valid
// outgoing transition via lifecycle commands.
var adrTransitions = map[string][]string{
	"accepted":   {"proposed"},
	"rejected":   {"proposed"},
	"deprecated": {"accepted"},
	"proposed":   {"accepted"},
}

func (a *app) adrCommand() *cobra.Command {
	adr := &cobra.Command{
		Use:   "adr",
		Short: "Manage Architecture Decision Records",
		Long: `Manage Architecture Decision Records under docs/adr/.

Examples:
  ahm adr create "Choose storage layout"
  ahm adr list
  ahm adr show 009`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return usageError(fmt.Sprintf("unknown subcommand %q for %q", args[0], cmd.CommandPath()))
			}
			return usageError("adr requires a subcommand\n  ahm adr <subcommand>")
		},
	}

	createArgs := adrCreateArgs{status: "proposed"}
	create := &cobra.Command{
		Use:   "create <title> [flags]",
		Short: "Create an ADR",
		Long: `Create a new Architecture Decision Record under docs/adr/ and regenerate indexes.

Examples:
  ahm adr create "Choose storage layout"
  ahm adr create "Use Postgres" --status accepted --description "We need a database"
  ahm adr create "Migration plan" --body-file body.md
  ahm adr create "Reserved decision" --min 060
  ahm adr create "Parallel decision" --all-worktrees
  ahm --dry-run adr create "Test ADR"`,
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return usageError("adr create requires a title\n  ahm adr create <title>")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.detectRootForCheckout(); err != nil {
				return err
			}
			createArgs.title = strings.Join(args, " ")
			return a.adrCreateParsed(createArgs)
		},
	}
	create.Flags().StringVar(&createArgs.status, "status", createArgs.status, "Set initial ADR status")
	create.Flags().StringVarP(&createArgs.description, "description", "d", "", "Set ADR context and problem statement")
	create.Flags().StringVar(&createArgs.bodyFile, "body-file", "", "Full Markdown body from a file (or - for stdin); ahm handles ID, front matter, and indexes")
	create.Flags().StringVar(&createArgs.decisionMakers, "decision-makers", "", "Set ADR decision-makers")
	create.Flags().BoolVar(&createArgs.allWorktrees, "all-worktrees", false, "Include ADR files in linked Git worktrees when allocating the ID")
	create.Flags().Var(adrMinValue{target: &createArgs.min}, "min", "Raise the allocation floor to this ADR number (0-999)")
	adr.AddCommand(create)

	nextArgs := adrNextArgs{}
	next := &cobra.Command{
		Use:   "next [flags]",
		Short: "Print the next ADR ID",
		Long: `Print the next ADR ID without writing anything.

The ID matches the one adr create would allocate from the same flags. Text
output is only the zero-padded ID. --json and --plain report id, max_existing,
source, and any skipped-worktree warnings.

Examples:
  ahm adr next
  ahm adr next --all-worktrees
  ahm adr next --min 060 --json`,
		Args: noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.detectRootForCheckout(); err != nil {
				return err
			}
			return a.adrNext(nextArgs)
		},
	}
	next.Flags().BoolVar(&nextArgs.allWorktrees, "all-worktrees", false, "Include ADR files in linked Git worktrees")
	next.Flags().Var(adrMinValue{target: &nextArgs.min}, "min", "Raise the allocation floor to this ADR number (0-999)")
	adr.AddCommand(next)

	var listStatuses []string
	list := &cobra.Command{
		Use:   "list",
		Short: "List ADRs",
		Long: `List ADRs parsed from docs/adr/.

Examples:
  ahm adr list
  ahm adr list --status accepted
  ahm --json adr list`,
		Args: noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.detectRootForCheckout(); err != nil {
				return err
			}
			return a.adrList(listStatuses)
		},
	}
	list.Flags().StringSliceVar(&listStatuses, "status", nil, "Filter ADRs by status (comma-separated or repeatable)")
	adr.AddCommand(list)

	adr.AddCommand(&cobra.Command{
		Use:   "show <id>",
		Short: "Show an ADR",
		Long: `Show an ADR by ID.

Examples:
  ahm adr show 009
  ahm adr show 9
  ahm --json adr show 009-madr-adr-management`,
		Args: exactArgs(1, "adr show requires an id\n  ahm adr show <id>"),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.detectRootForCheckout(); err != nil {
				return err
			}
			return a.adrShow(args[0])
		},
	})

	for _, spec := range []struct {
		use    string
		short  string
		long   string
		status string
	}{
		{use: "accept <id>", short: "Accept an ADR", long: `Accept an ADR.

Examples:
  ahm adr accept 009`, status: "accepted"},
		{use: "reject <id>", short: "Reject an ADR", long: `Reject an ADR.

Examples:
  ahm adr reject 009`, status: "rejected"},
		{use: "deprecate <id>", short: "Deprecate an ADR", long: `Deprecate an ADR.

Examples:
  ahm adr deprecate 009`, status: "deprecated"},
		{use: "propose <id>", short: "Propose an ADR", long: `Propose (return to proposed) an ADR.

Examples:
  ahm adr propose 009`, status: "proposed"},
	} {
		status := spec.status
		adr.AddCommand(&cobra.Command{
			Use:   spec.use,
			Short: spec.short,
			Long:  spec.long,
			Args:  exactArgs(1, "adr status command requires an id\n  ahm adr accept|reject|deprecate|propose <id>"),
			RunE: func(cmd *cobra.Command, args []string) error {
				if err := a.detectRootForCheckout(); err != nil {
					return err
				}
				return a.adrSetStatus(args[0], status)
			},
		})
	}

	var supersedeBy string
	supersede := &cobra.Command{
		Use:   "supersede <old-id> --by <new-id>",
		Short: "Supersede an ADR with another ADR",
		Long: `Supersede an ADR with another ADR.

The old ADR gets status "superseded by ADR-NNN" and a Supersession note.
The replacement ADR gets a cross-reference back.

Examples:
  ahm adr supersede 009 --by 010`,
		Args: exactArgs(1, "adr supersede requires an old id\n  ahm adr supersede <old-id> --by <new-id>"),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.detectRootForCheckout(); err != nil {
				return err
			}
			return a.adrSupersede(args[0], supersedeBy)
		},
	}
	supersede.Flags().StringVar(&supersedeBy, "by", "", "Replacement ADR id")
	adr.AddCommand(supersede)

	return adr
}

type adrCreateArgs struct {
	title          string
	status         string
	description    string
	bodyFile       string
	decisionMakers string
	allWorktrees   bool
	min            int
}

type adrNextArgs struct {
	allWorktrees bool
	min          int
}

type adrAllocationReport struct {
	ID          string   `json:"id"`
	MaxExisting int      `json:"max_existing"`
	Source      string   `json:"source"`
	Warnings    []string `json:"warnings"`
}

type adrListEntry struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Status string `json:"status"`
	Date   string `json:"date"`
}

func (a *app) adrCreateParsed(parsed adrCreateArgs) error {
	parsed.title = strings.TrimSpace(parsed.title)
	if parsed.title == "" {
		return usageError("adr create requires a title\n  ahm adr create <title>")
	}
	if strings.ContainsAny(parsed.title, "\n\r") {
		return usageError("adr create title must not contain newlines")
	}
	if strings.ContainsAny(parsed.decisionMakers, "\n\r") {
		return usageError("adr create decision-makers must not contain newlines")
	}
	if err := validateADRFrontMatterValue("decision-makers", strings.TrimSpace(parsed.decisionMakers)); err != nil {
		return err
	}
	if !validADRCreateStatus(parsed.status) {
		return usageError(fmt.Sprintf("unsupported ADR status %q (supported: %s)", parsed.status, strings.Join(adrCreateStatuses(), ", ")))
	}
	if err := validateADRMin(parsed.min); err != nil {
		return err
	}
	body, err := a.resolveADRCreateBody(parsed)
	if err != nil {
		return err
	}
	body = stripHeading(body, parsed.title)
	return a.withWorkflowRecordLock(!a.opts.dryRun, func() error {
		return a.adrCreateParsedLocked(parsed, body)
	})
}

func (a *app) adrCreateParsedLocked(parsed adrCreateArgs, body string) error {
	defer a.emitWarnings()
	adrs, err := a.collectADRsForCommand()
	if err != nil {
		return err
	}
	a.warnADRCollectionIssues(adrs, "")
	alloc, err := allocateADRID(a.opts.root, parsed.allWorktrees, parsed.min)
	for _, warning := range alloc.Warnings {
		a.addWarning("%s", warning)
	}
	if err != nil {
		return err
	}
	id := alloc.ID
	slug := adrSlug(parsed.title)
	if slug == "" {
		return usageError("adr create requires a title with letters or digits")
	}
	if alloc.ConflictPath != "" {
		return fmt.Errorf("adr id %s already exists at %s; rename or remove the claimed file, or rerun adr create with a higher --min", id, a.adrAllocationConflictPath(alloc))
	}
	paths := a.workflowPaths()
	path := filepath.Join(paths.adrDir(), id+"-"+slug+".md")
	record := ADR{
		ID:             id,
		Slug:           slug,
		Title:          parsed.title,
		Status:         parsed.status,
		Date:           time.Now().Format(time.DateOnly),
		DecisionMakers: strings.TrimSpace(parsed.decisionMakers),
		Extra:          map[string]string{},
		Path:           path,
		Body:           body,
		Kind:           adrKindMADR,
	}
	if a.opts.dryRun {
		return a.emit(map[string]any{"create": filepath.ToSlash(path), "id": id})
	}
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("adr id %s already exists at %s; rerun adr create to allocate a fresh id", id, paths.displayPath(path))
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("checking adr path %s: %w", paths.displayPath(path), err)
	}
	if err := writeOwned(paths, path, []byte(renderADR(record))); err != nil {
		return err
	}
	if err := a.writeIndexesAfterADRMutation(); err != nil {
		return err
	}
	fmt.Fprintln(a.out, id)
	return nil
}

func (a *app) adrNext(args adrNextArgs) error {
	if err := validateADRMin(args.min); err != nil {
		return err
	}
	alloc, err := allocateADRID(a.opts.root, args.allWorktrees, args.min)
	defer a.emitWarnings()
	for _, warning := range alloc.Warnings {
		a.addWarning("%s", warning)
	}
	if err != nil {
		return err
	}
	report := adrAllocationReport{
		ID:          alloc.ID,
		MaxExisting: alloc.MaxExisting,
		Source:      alloc.Source,
		Warnings:    append([]string{}, alloc.Warnings...),
	}
	if alloc.ConflictPath != "" {
		conflict := fmt.Sprintf("adr id %s is already used by %s", alloc.ID, a.adrAllocationConflictPath(alloc))
		report.Warnings = append(report.Warnings, conflict)
		a.addWarning("%s", conflict)
	}
	if a.opts.json || a.opts.plain {
		return a.emit(report)
	}
	fmt.Fprintln(a.out, alloc.ID)
	return nil
}

// adrMinValue is the --min flag. pflag's integer parsing treats a leading zero
// as octal, so --min 060 would become 48; ADR numbers are commonly written
// zero-padded, so this value parses base-10 text instead.
type adrMinValue struct {
	target *int
}

func (v adrMinValue) String() string {
	if v.target == nil {
		return ""
	}
	return strconv.Itoa(*v.target)
}

func (v adrMinValue) Set(raw string) error {
	min, err := strconv.Atoi(raw)
	if err != nil {
		return fmt.Errorf("parse %q as a decimal ADR number: %w", raw, err)
	}
	*v.target = min
	return nil
}

func (v adrMinValue) Type() string { return "int" }

// validateADRMin rejects a floor outside the three-digit ADR numbering space.
func validateADRMin(min int) error {
	if min < 0 || min > 999 {
		return usageError("--min must be between 0 and 999")
	}
	return nil
}

// adrAllocationConflictPath renders the existing record that blocks an
// allocation: project-relative in the command's own checkout, and the full
// worktree path elsewhere, where a project-relative spelling would be
// ambiguous.
func (a *app) adrAllocationConflictPath(alloc adrAllocation) string {
	if alloc.ConflictInCurrent {
		return a.workflowPaths().displayPath(alloc.ConflictPath)
	}
	return filepath.ToSlash(alloc.ConflictPath)
}

// collectADRsForCommand reads ADRs for a command. A directory read failure is
// returned because it hides every record; malformed and unreadable individual
// records stay in the result for the command to report.
func (a *app) collectADRsForCommand() ([]ADR, error) {
	adrs, readErr, _ := collectADRsDetailed(a.opts.root)
	if readErr != nil {
		return nil, readErr
	}
	return adrs, nil
}

// resolveADRForCommand resolves a command target and turns an unreadable
// matching record into its path error instead of a not-found error. On failure
// it also reports every unrelated collection issue, skipping only the record
// whose path error becomes the command's fatal error.
func (a *app) resolveADRForCommand(pattern string, adrs []ADR) (ADR, error) {
	adr, resolveErr := resolveADR(pattern, filterReadableADRs(adrs))
	if resolveErr == nil {
		return adr, nil
	}
	skipPath := ""
	if failed, ok := matchADR(pattern, filterUnreadableADRs(adrs)); ok {
		skipPath = failed.Path
		resolveErr = adrReadError(a.opts.root, failed)
	}
	a.warnADRCollectionIssues(adrs, skipPath)
	return ADR{}, resolveErr
}

// warnADRCollectionIssues reports records a command could not use. An
// unreadable file names its path and error; a malformed record keeps the
// existing parse warning. skipPath suppresses the record the command is about
// to report as its fatal error.
func (a *app) warnADRCollectionIssues(adrs []ADR, skipPath string) {
	parseFailed := false
	for _, adr := range adrs {
		if skipPath != "" && adr.Path == skipPath {
			continue
		}
		if adr.readErr != nil {
			a.addWarning("%v", adrReadError(a.opts.root, adr))
			continue
		}
		if adr.Kind == adrKindMalformed {
			parseFailed = true
		}
	}
	if parseFailed {
		a.addWarning("some ADR files could not be parsed and were skipped")
	}
}

func (a *app) adrList(statuses []string) error {
	defer a.emitWarnings()
	adrs, err := a.collectADRsForCommand()
	if err != nil {
		return err
	}
	a.warnADRCollectionIssues(adrs, "")
	filtered := filterReadableADRs(adrs)
	if len(statuses) > 0 {
		filtered = filterADRsByStatus(filtered, statuses)
	}
	entries := adrListEntries(filtered)
	if a.opts.json || a.opts.plain {
		return a.emit(entries)
	}
	for _, entry := range entries {
		fmt.Fprintf(a.out, "%s [%s] %s %s\n", entry.ID, entry.Status, entry.Date, entry.Title)
	}
	return nil
}

func (a *app) adrShow(id string) error {
	defer a.emitWarnings()
	adrs, err := a.collectADRsForCommand()
	if err != nil {
		return err
	}
	adr, err := a.resolveADRForCommand(id, adrs)
	if err != nil {
		return err
	}
	a.warnADRCollectionIssues(adrs, "")
	if a.opts.json || a.opts.plain {
		return a.emit(adr)
	}
	data, err := os.ReadFile(adr.Path)
	if err != nil {
		return fmt.Errorf("reading %s: %w", relPath(a.opts.root, adr.Path), err)
	}
	_, err = a.out.Write(data)
	return err
}

func (a *app) adrSetStatus(id string, status string) error {
	defer a.emitWarnings()

	return a.withWorkflowRecordLock(!a.opts.dryRun, func() error {
		return a.adrSetStatusLocked(id, status)
	})
}

func (a *app) adrSetStatusLocked(id string, status string) error {
	adr, err := a.resolveMutableADR(id)
	if err != nil {
		return err
	}
	if adr.Status == status {
		if a.opts.json || a.opts.plain || a.opts.dryRun {
			return a.emit(map[string]any{
				"adr":     adr.ID,
				"status":  status,
				"date":    adr.Date,
				"changed": false,
			})
		}
		fmt.Fprintf(a.out, "%s already %s\n", adr.ID, status)
		return nil
	}
	allowed, ok := adrTransitions[status]
	if !ok || !containsString(allowed, adr.Status) {
		return fmt.Errorf("ADR %s is %s; cannot set to %s", adr.ID, adr.Status, status)
	}
	today := time.Now().Format(time.DateOnly)
	if a.opts.dryRun {
		return a.emit(map[string]any{"adr": adr.ID, "status": status, "date": today})
	}
	if err := rewriteADRFrontMatter(a.workflowPaths(), adr.Path, map[string]string{
		"status": status,
		"date":   today,
	}); err != nil {
		return err
	}
	if err := a.writeIndexesAfterADRMutation(); err != nil {
		return err
	}
	fmt.Fprintf(a.out, "%s -> %s\n", adr.ID, status)
	return nil
}

func (a *app) adrSupersede(oldID string, newID string) error {
	defer a.emitWarnings()

	return a.withWorkflowRecordLock(!a.opts.dryRun, func() error {
		return a.adrSupersedeLocked(oldID, newID)
	})
}

func (a *app) adrSupersedeLocked(oldID string, newID string) error {
	newID = strings.TrimSpace(newID)
	if newID == "" {
		return usageError("adr supersede requires --by\n  ahm adr supersede <old-id> --by <new-id>")
	}
	adrs, err := a.collectADRsForCommand()
	if err != nil {
		return err
	}
	oldADR, err := a.resolveADRForCommand(oldID, adrs)
	if err != nil {
		return err
	}
	newADR, err := a.resolveADRForCommand(newID, adrs)
	if err != nil {
		return err
	}
	a.warnADRCollectionIssues(adrs, "")
	if oldADR.ID == newADR.ID {
		return usageError("adr supersede cannot supersede an ADR with itself")
	}
	if oldADR.Kind != adrKindMADR {
		return fmt.Errorf("ADR %s is not a MADR record", oldADR.ID)
	}
	if newADR.Kind != adrKindMADR {
		return fmt.Errorf("ADR %s is not a MADR record", newADR.ID)
	}
	nextStatus := "superseded by ADR-" + newADR.ID
	if strings.HasPrefix(strings.ToLower(oldADR.Status), "superseded by adr-") && oldADR.Status != nextStatus {
		return fmt.Errorf("ADR %s is already %s", oldADR.ID, oldADR.Status)
	}
	if oldADR.Status != "accepted" && !strings.HasPrefix(strings.ToLower(oldADR.Status), "superseded by adr-") {
		return fmt.Errorf("ADR %s is %s; only accepted ADRs can be superseded", oldADR.ID, oldADR.Status)
	}
	if newADR.Status != "accepted" {
		return fmt.Errorf("replacement ADR %s is %s; only accepted ADRs can be the replacement", newADR.ID, newADR.Status)
	}
	today := time.Now().Format(time.DateOnly)
	if a.opts.dryRun {
		return a.emit(map[string]any{"adr": oldADR.ID, "status": nextStatus, "by": newADR.ID, "date": today})
	}
	paths := a.workflowPaths()
	if err := rewriteADR(paths, oldADR.Path, map[string]string{
		"status": nextStatus,
		"date":   today,
	}, func(body string) string {
		return upsertADRSupersessionNote(body, newADR)
	}); err != nil {
		return err
	}
	if err := rewriteADR(paths, newADR.Path, nil, func(body string) string {
		return upsertADRMoreInformationReference(body, oldADR)
	}); err != nil {
		return err
	}
	if err := a.writeIndexesAfterADRMutation(); err != nil {
		return err
	}
	fmt.Fprintf(a.out, "%s -> %s\n", oldADR.ID, nextStatus)
	return nil
}

func (a *app) resolveMutableADR(id string) (ADR, error) {
	adrs, err := a.collectADRsForCommand()
	if err != nil {
		return ADR{}, err
	}
	adr, err := a.resolveADRForCommand(id, adrs)
	if err != nil {
		return ADR{}, err
	}
	a.warnADRCollectionIssues(adrs, "")
	if adr.Kind != adrKindMADR {
		return ADR{}, fmt.Errorf("ADR %s is not a MADR record", adr.ID)
	}
	return adr, nil
}

func (a *app) resolveADRCreateBody(parsed adrCreateArgs) (string, error) {
	if parsed.bodyFile == "" {
		description := strings.TrimSpace(parsed.description)
		if description == "" {
			description = "TODO."
		}
		return defaultADRBody(description), nil
	}
	if parsed.description != "" {
		return "", usageError("adr create supports --body-file or --description, not both")
	}
	var (
		data   []byte
		err    error
		source string
	)
	if parsed.bodyFile == "-" {
		source = "stdin"
		if a.in == nil {
			return "", usageError("adr create --body-file - requires stdin")
		}
		data, err = io.ReadAll(a.in)
	} else {
		source = parsed.bodyFile
		data, err = os.ReadFile(parsed.bodyFile)
	}
	if err != nil {
		return "", fmt.Errorf("reading ADR body from %s: %w", source, err)
	}
	body := strings.TrimSpace(strings.ReplaceAll(string(data), "\r\n", "\n"))
	if body == "" {
		return "", usageError(fmt.Sprintf("ADR body from %s is empty", source))
	}
	return body, nil
}

func defaultADRBody(description string) string {
	return "## Context and Problem Statement\n\n" + description + "\n\n" +
		"## Decision Drivers\n\n- TODO\n\n" +
		"## Considered Options\n\n- TODO\n\n" +
		"## Decision Outcome\n\nChosen option: TODO, because TODO.\n\n" +
		"### Consequences\n\n- Good, because TODO.\n- Bad, because TODO.\n\n" +
		"## More Information\n\n- TODO\n"
}

func adrCreateStatuses() []string {
	return []string{"proposed", "accepted", "rejected", "deprecated"}
}

func validADRCreateStatus(status string) bool {
	return containsString(adrCreateStatuses(), status)
}

func adrSlug(title string) string {
	title = strings.ToLower(title)
	var b strings.Builder
	previousDash := false
	for _, r := range title {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			previousDash = false
		default:
			if b.Len() > 0 && !previousDash {
				b.WriteByte('-')
				previousDash = true
			}
		}
	}
	return strings.Trim(b.String(), "-")
}

func filterReadableADRs(adrs []ADR) []ADR {
	out := make([]ADR, 0, len(adrs))
	for _, adr := range adrs {
		if adr.Kind == adrKindMalformed {
			continue
		}
		out = append(out, adr)
	}
	return out
}

func filterUnreadableADRs(adrs []ADR) []ADR {
	out := make([]ADR, 0, len(adrs))
	for _, adr := range adrs {
		if adr.readErr != nil {
			out = append(out, adr)
		}
	}
	return out
}

func filterADRsByStatus(adrs []ADR, statuses []string) []ADR {
	allowed := make(map[string]bool, len(statuses))
	for _, raw := range statuses {
		status := strings.ToLower(strings.TrimSpace(raw))
		if status != "" {
			allowed[status] = true
		}
	}
	if len(allowed) == 0 {
		return adrs
	}
	out := make([]ADR, 0, len(adrs))
	for _, adr := range adrs {
		status := strings.ToLower(strings.TrimSpace(adr.Status))
		for allowedStatus := range allowed {
			if status == allowedStatus || strings.HasPrefix(status, allowedStatus+" ") {
				out = append(out, adr)
				break
			}
		}
	}
	return out
}

func adrListEntries(adrs []ADR) []adrListEntry {
	entries := make([]adrListEntry, 0, len(adrs))
	for _, adr := range adrs {
		entries = append(entries, adrListEntry{
			ID:     adr.ID,
			Title:  adr.Title,
			Status: adr.Status,
			Date:   adr.Date,
		})
	}
	return entries
}
