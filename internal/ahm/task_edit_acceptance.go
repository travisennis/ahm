package ahm

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

// taskEditHasAcceptance reports whether the caller asked for one of the
// targeted acceptance operations. Those operations edit the record body by
// line instead of rebuilding the body from a parsed Task.
func taskEditHasAcceptance(args taskEditArgs) bool {
	return args.set["check"] || args.checkAll ||
		args.set["acceptance-note"] || args.set["acceptance-note-file"]
}

// parseTaskEditChecks trims and validates every --check value before the lock.
// Matching happens against trimmed item text, so surrounding whitespace is
// never significant to the caller.
func parseTaskEditChecks(args taskEditArgs) ([]string, error) {
	if !args.set["check"] {
		return nil, nil
	}
	checks := make([]string, 0, len(args.checkValues))
	for _, value := range args.checkValues {
		if strings.ContainsAny(value, "\n\r") {
			return nil, usageError("task edit --check must not contain newlines")
		}
		check := strings.TrimSpace(value)
		if check == "" {
			return nil, usageError("task edit --check cannot be empty")
		}
		checks = append(checks, check)
	}
	return checks, nil
}

// resolveTaskEditAcceptanceNote resolves --acceptance-note or
// --acceptance-note-file before the lock. A note is one line: a file with a
// trailing newline is accepted, but an interior newline is not. A note that
// would become a heading or checklist item is refused because it would change
// the acceptance section's meaning instead of recording prose.
func (a *app) resolveTaskEditAcceptanceNote(args *taskEditArgs) error {
	if !args.set["acceptance-note"] && !args.set["acceptance-note-file"] {
		return nil
	}

	var (
		text   string
		source string
	)
	if args.set["acceptance-note"] {
		text = args.acceptanceNote
		source = "--acceptance-note"
	} else {
		var (
			data []byte
			err  error
		)
		if args.acceptanceNoteFile == "-" {
			source = "stdin"
			if a.in == nil {
				return usageError("task edit --acceptance-note-file - requires stdin")
			}
			data, err = io.ReadAll(a.in)
		} else {
			source = args.acceptanceNoteFile
			data, err = os.ReadFile(args.acceptanceNoteFile)
		}
		if err != nil {
			return fmt.Errorf("reading acceptance note from %s: %w", source, err)
		}
		text = string(data)
	}

	text = strings.TrimSpace(text)
	if text == "" {
		if source == "--acceptance-note" {
			return usageError("task edit --acceptance-note cannot be empty")
		}
		return usageError(fmt.Sprintf("acceptance note from %s is empty", source))
	}
	if strings.ContainsAny(text, "\n\r") {
		if source == "--acceptance-note" {
			return usageError("task edit --acceptance-note must not contain newlines")
		}
		return usageError(fmt.Sprintf("acceptance note from %s must not contain newlines", source))
	}
	if headingLevel(text) > 0 {
		return usageError("task edit --acceptance-note must not begin with a Markdown heading")
	}
	if strings.Trim(text, "#") == "" {
		return usageError("task edit --acceptance-note must not be a heading marker")
	}
	if _, _, _, _, ok := parseFenceLine(text); ok {
		return usageError("task edit --acceptance-note must not begin with a code fence")
	}
	if _, ok := parseAcceptanceChecklistItem(text); ok {
		return usageError("task edit --acceptance-note must not begin with a checklist item")
	}
	args.acceptance = text
	args.hasAcceptanceNote = true
	return nil
}

// taskEditAcceptanceResult is the body change a targeted acceptance edit
// produced. Checked holds the item text of each newly checked item, in file
// order; Note is the appended note. Changed is true when either list is
// non-empty.
type taskEditAcceptanceResult struct {
	Checked []string
	Note    string
	Changed bool
}

func (a *app) taskEditAcceptanceLocked(args taskEditArgs, task Task) error {
	paths := a.workflowPaths()
	raw, err := os.ReadFile(task.Path)
	if err != nil {
		return fmt.Errorf("reading task record %s: %w", paths.displayPath(task.Path), err)
	}
	editedRaw, acceptance, err := applyTaskEditAcceptance(string(raw), args)
	if err != nil {
		return err
	}
	// parseTaskFromData expects no BOM; the raw writer keeps one if the record
	// had one. The readWorkflowFile path strips it for ordinary parsing too.
	parsed, err := parseTaskFromData([]byte(strings.TrimPrefix(editedRaw, "\ufeff")), task.Path, task.Bucket)
	if err != nil {
		return fmt.Errorf("parsing edited task record: %w", err)
	}
	changes, updated, err := editTaskFields(parsed, args, "", false, a.opts.force)
	if err != nil {
		return err
	}

	changed := make([]string, 0, len(changes)+1)
	for _, change := range changes {
		changed = append(changed, change.Field)
	}
	if acceptance.Changed {
		changed = append(changed, "acceptance")
	}
	report := taskEditReport{
		ID:      task.ID,
		Path:    paths.recordPath(task.Path),
		DryRun:  a.opts.dryRun,
		Updated: len(changed) > 0 && !a.opts.dryRun,
		Changed: changed,
		Changes: changes,
	}
	if acceptance.Changed {
		report.Acceptance = &taskEditAcceptanceReport{
			Checked: acceptance.Checked,
			Note:    acceptance.Note,
		}
	}
	out := a.taskForOutput(updated)
	report.Task = &out
	if len(changed) == 0 {
		return a.emit(report)
	}
	if args.set["title"] && !strings.EqualFold(updated.Title, task.Title) {
		tasks, _ := a.getTasks()
		a.warnDuplicateTitle(tasks, task.ID, updated.Title)
	}
	if a.opts.dryRun {
		return a.emit(report)
	}

	timestamp := time.Now().Format(time.RFC3339)
	updated.Updated = timestamp
	if len(changes) == 0 {
		finalRaw, err := setTaskUpdated(editedRaw, timestamp)
		if err != nil {
			return err
		}
		if err := writeOwned(paths, task.Path, []byte(finalRaw)); err != nil {
			return err
		}
	} else {
		// Field flags combined with acceptance flags. The canonical renderer
		// already owns those field writes, so it writes the combined result.
		if err := writeOwned(paths, task.Path, []byte(renderTask(updated))); err != nil {
			return err
		}
	}
	if err := a.writeIndexes(); err != nil {
		return err
	}
	a.invalidateTasks()
	out = a.taskForOutput(updated)
	report.Task = &out
	return a.emit(report)
}

// applyTaskEditAcceptance applies checks and a note to the body of raw while
// preserving the front matter, line endings, and every line it does not have to
// touch. It returns the rewritten record and the acceptance changes.
func applyTaskEditAcceptance(raw string, args taskEditArgs) (string, taskEditAcceptanceResult, error) {
	var result taskEditAcceptanceResult
	doc, err := newRawTaskDocument(raw)
	if err != nil {
		return "", result, err
	}
	body, result, err := applyAcceptanceBody(doc.body, args)
	if err != nil {
		return "", result, err
	}
	doc.body = body
	return doc.render(), result, nil
}

var acceptanceSectionHeadings = []string{"Acceptance Notes", "Acceptance Criteria", "Acceptance"}

func applyAcceptanceBody(lines []string, args taskEditArgs) ([]string, taskEditAcceptanceResult, error) {
	var result taskEditAcceptanceResult
	checkSection, hasCheckSection := firstHeadingSection(lines, acceptanceSectionHeadings)
	if (args.set["check"] || args.checkAll) && !hasCheckSection {
		return nil, result, usageError("task edit acceptance checks require an acceptance section")
	}
	if hasCheckSection {
		var err error
		lines, result, err = applyAcceptanceChecks(lines, checkSection, args)
		if err != nil {
			return nil, result, err
		}
	}
	if !args.hasAcceptanceNote {
		return lines, result, nil
	}
	noteSection, hasNoteSection := firstHeadingSection(lines, []string{"Acceptance Notes"})
	if hasNoteSection {
		if !acceptanceNotePresent(lines, noteSection, args.acceptance) {
			lines = appendAcceptanceNote(lines, noteSection, args.acceptance)
			result.Note = args.acceptance
			result.Changed = true
		}
		return lines, result, nil
	}
	lines = insertAcceptanceSection(lines, args.acceptance)
	result.Note = args.acceptance
	result.Changed = true
	return lines, result, nil
}

func firstHeadingSection(lines []string, headings []string) (markdownHeadingSection, bool) {
	sections := locateHeadingSections(lines, headings)
	if len(sections) == 0 {
		return markdownHeadingSection{}, false
	}
	return sections[0], true
}

type acceptanceChecklistItem struct {
	Line    int
	Checked bool
	Text    string
}

// parseAcceptanceChecklistItem recognizes the unchecked `- [ ]`/`* [ ]` items
// the acceptance validator reports and the checked `- [x]`/`* [x]` forms that
// make a repeated --check a no-op.
func parseAcceptanceChecklistItem(line string) (acceptanceChecklistItem, bool) {
	indent := len(line) - len(strings.TrimLeft(line, " \t"))
	rest := line[indent:]
	if len(rest) < 5 {
		return acceptanceChecklistItem{}, false
	}
	if rest[0] != '-' && rest[0] != '*' {
		return acceptanceChecklistItem{}, false
	}
	if rest[1] != ' ' || rest[2] != '[' || rest[4] != ']' {
		return acceptanceChecklistItem{}, false
	}
	switch rest[3] {
	case ' ', 'x', 'X':
	default:
		return acceptanceChecklistItem{}, false
	}
	text := ""
	if len(rest) > 5 {
		text = strings.TrimSpace(rest[5:])
	}
	return acceptanceChecklistItem{Checked: rest[3] != ' ', Text: text}, true
}

func collectAcceptanceItems(lines []string, section markdownHeadingSection) []acceptanceChecklistItem {
	code := markdownCode(lines)
	items := make([]acceptanceChecklistItem, 0)
	for i := section.Start + 1; i < section.End; i++ {
		if code.inCode(i) {
			continue
		}
		item, ok := parseAcceptanceChecklistItem(lines[i])
		if !ok {
			continue
		}
		item.Line = i
		items = append(items, item)
	}
	return items
}

func applyAcceptanceChecks(lines []string, section markdownHeadingSection, args taskEditArgs) ([]string, taskEditAcceptanceResult, error) {
	var result taskEditAcceptanceResult
	if !args.set["check"] && !args.checkAll {
		return lines, result, nil
	}
	items := collectAcceptanceItems(lines, section)
	if args.checkAll {
		for _, item := range items {
			if item.Checked {
				continue
			}
			lines[item.Line] = checkAcceptanceLine(lines[item.Line])
			result.Checked = append(result.Checked, item.Text)
		}
		result.Changed = len(result.Checked) > 0
		return lines, result, nil
	}

	selected := map[int]bool{}
	for _, check := range args.checks {
		matches := matchAcceptanceItems(items, check)
		if len(matches) == 0 {
			return nil, result, usageError(fmt.Sprintf(
				"task edit --check %q matched no acceptance item; %s",
				check, acceptanceCandidates(items)))
		}
		unchecked := make([]acceptanceChecklistItem, 0, len(matches))
		for _, item := range matches {
			if !item.Checked {
				unchecked = append(unchecked, item)
			}
		}
		switch len(unchecked) {
		case 0:
			// Exact matches win even when every one is already checked; a
			// checked item is an idempotent no-op, not an ambiguity.
			continue
		case 1:
			selected[unchecked[0].Line] = true
		default:
			return nil, result, usageError(fmt.Sprintf(
				"task edit --check %q is ambiguous; matches %s",
				check, acceptanceCandidateTexts(unchecked)))
		}
	}
	for _, item := range items {
		if item.Checked || !selected[item.Line] {
			continue
		}
		lines[item.Line] = checkAcceptanceLine(lines[item.Line])
		result.Checked = append(result.Checked, item.Text)
	}
	result.Changed = len(result.Checked) > 0
	return lines, result, nil
}

func matchAcceptanceItems(items []acceptanceChecklistItem, check string) []acceptanceChecklistItem {
	var exact []acceptanceChecklistItem
	for _, item := range items {
		if item.Text == check {
			exact = append(exact, item)
		}
	}
	if len(exact) > 0 {
		return exact
	}
	var substring []acceptanceChecklistItem
	for _, item := range items {
		if strings.Contains(item.Text, check) {
			substring = append(substring, item)
		}
	}
	return substring
}

func acceptanceCandidates(items []acceptanceChecklistItem) string {
	if len(items) == 0 {
		return "the acceptance section has no checklist items"
	}
	return "candidates: " + acceptanceCandidateTexts(items)
}

func acceptanceCandidateTexts(items []acceptanceChecklistItem) string {
	texts := make([]string, 0, len(items))
	for _, item := range items {
		texts = append(texts, fmt.Sprintf("%q", item.Text))
	}
	return strings.Join(texts, ", ")
}

func checkAcceptanceLine(line string) string {
	indent := len(line) - len(strings.TrimLeft(line, " \t"))
	return line[:indent+3] + "x" + line[indent+4:]
}

func acceptanceNotePresent(lines []string, section markdownHeadingSection, note string) bool {
	code := markdownCode(lines)
	for i := section.Start + 1; i < section.End; i++ {
		if code.inCode(i) {
			continue
		}
		if strings.TrimSpace(lines[i]) == note {
			return true
		}
	}
	return false
}

func appendAcceptanceNote(lines []string, section markdownHeadingSection, note string) []string {
	insert := section.End
	added := make([]string, 0, 3)
	if insert <= section.Start+1 || strings.TrimSpace(lines[insert-1]) != "" {
		added = append(added, "")
	}
	added = append(added, note)
	if insert < len(lines) {
		added = append(added, "")
	}
	updated := make([]string, 0, len(lines)+len(added))
	updated = append(updated, lines[:insert]...)
	updated = append(updated, added...)
	updated = append(updated, lines[insert:]...)
	return updated
}

func insertAcceptanceSection(lines []string, note string) []string {
	insert := len(lines)
	for _, section := range locateHeadingSections(lines, []string{"Comments"}) {
		// A nested ### Comments belongs to its parent section. Inserting a new
		// ## heading ahead of it would re-parent it, so only ## Comments is an
		// anchor; without one the new section goes at EOF.
		if headingLevel(lines[section.Start]) == 2 {
			insert = section.Start
			break
		}
	}
	added := make([]string, 0, 5)
	if insert == 0 || strings.TrimSpace(lines[insert-1]) != "" {
		added = append(added, "")
	}
	added = append(added, "## Acceptance Notes", "", note)
	if insert < len(lines) {
		added = append(added, "")
	}
	updated := make([]string, 0, len(lines)+len(added))
	updated = append(updated, lines[:insert]...)
	updated = append(updated, added...)
	updated = append(updated, lines[insert:]...)
	return updated
}

// rawTaskDocument splits a task record into front matter and body while
// retaining the line ending and BOM style. The body includes the H1; callers
// locate sections inside it exactly as they do for a parsed Task body.
type rawTaskDocument struct {
	bom      string
	newline  string
	trailing string
	front    []string
	body     []string
}

func newRawTaskDocument(raw string) (*rawTaskDocument, error) {
	doc := &rawTaskDocument{newline: "\n"}
	if strings.HasPrefix(raw, "\ufeff") {
		doc.bom = "\ufeff"
		raw = strings.TrimPrefix(raw, "\ufeff")
	}
	if strings.Contains(raw, "\r\n") {
		doc.newline = "\r\n"
		raw = strings.ReplaceAll(raw, "\r\n", "\n")
	}
	// Keep the record's exact terminal newline run separate from the body so
	// a targeted edit does not collapse a canonical trailing blank line.
	doc.trailing = raw[len(strings.TrimRight(raw, "\n")):]
	raw = strings.TrimRight(raw, "\n")
	lines := strings.Split(raw, "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return nil, fmt.Errorf("task record has no front matter")
	}
	close := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			close = i
			break
		}
	}
	if close < 0 {
		return nil, fmt.Errorf("task record front matter is not closed")
	}
	doc.front = append([]string(nil), lines[:close+1]...)
	doc.body = append([]string(nil), lines[close+1:]...)
	return doc, nil
}

func (doc *rawTaskDocument) render() string {
	lines := make([]string, 0, len(doc.front)+len(doc.body))
	lines = append(lines, doc.front...)
	lines = append(lines, doc.body...)
	trailing := doc.trailing
	if trailing == "" {
		trailing = "\n"
	}
	text := strings.Join(lines, "\n") + trailing
	if doc.newline == "\r\n" {
		text = strings.ReplaceAll(text, "\n", "\r\n")
	}
	return doc.bom + text
}

// setTaskUpdated replaces the updated front-matter field in raw without
// rerendering the rest of the file. A record without the field gets one before
// the closing delimiter.
func setTaskUpdated(raw string, updated string) (string, error) {
	doc, err := newRawTaskDocument(raw)
	if err != nil {
		return "", err
	}
	value := "updated: " + renderFrontMatterScalar(updated)
	replaced := false
	for i := 1; i < len(doc.front)-1; i++ {
		if strings.HasPrefix(strings.TrimSpace(doc.front[i]), "updated:") {
			doc.front[i] = value
			replaced = true
		}
	}
	if !replaced {
		insert := len(doc.front) - 1
		for i := 1; i < len(doc.front)-1; i++ {
			if strings.HasPrefix(strings.TrimSpace(doc.front[i]), "created:") {
				insert = i + 1
				break
			}
		}
		front := make([]string, 0, len(doc.front)+1)
		front = append(front, doc.front[:insert]...)
		front = append(front, value)
		front = append(front, doc.front[insert:]...)
		doc.front = front
	}
	return doc.render(), nil
}
