package ahm

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const (
	adrKindMADR      = "madr"
	adrKindLegacy    = "legacy"
	adrKindMalformed = "malformed"
)

var adrSupersededStatusPattern = regexp.MustCompile(`^superseded by ADR-[0-9]{3}$`)

// ADR is the parsed representation of an Architecture Decision Record file.
type ADR struct {
	ID             string
	Slug           string
	Title          string
	Status         string
	Date           string
	DecisionMakers string
	Consulted      string
	Informed       string
	Extra          map[string]string
	Path           string
	Body           string
	Kind           string
	ParseError     string
	readErr        error // set when the file could not be read; Kind is malformed
}

// adrFilePaths collects the ADR markdown paths under root. It walks the ADR
// directory's existing components before it reads so that a regular file at or
// above that path is reported the same way on every platform. os.ReadDir
// cannot carry that distinction on Windows: syscall.ENOTDIR is
// ERROR_PATH_NOT_FOUND there, and Errno.Is accepts ERROR_PATH_NOT_FOUND as
// os.ErrNotExist, so a path below a non-directory reads as absent rather than
// as unreadable.
func adrFilePaths(root string) ([]string, error) {
	dir := filepath.Join(root, "docs", "adr")
	blocked, err := firstNonDirectoryComponent(dir)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", relPath(root, dir), err)
	}
	if blocked != "" {
		return nil, fmt.Errorf("reading %s: not a directory", relPath(root, blocked))
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", relPath(root, dir), err)
	}
	var files []string
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		if strings.EqualFold(entry.Name(), "README.md") || strings.EqualFold(entry.Name(), "index.md") {
			continue
		}
		files = append(files, filepath.Join(dir, entry.Name()))
	}
	sort.Slice(files, func(i, j int) bool {
		leftID, leftSlug, leftOK := splitADRFileName(files[i])
		rightID, rightSlug, rightOK := splitADRFileName(files[j])
		if leftOK != rightOK {
			return leftOK
		}
		if !leftOK {
			return files[i] < files[j]
		}
		if leftID != rightID {
			return leftID < rightID
		}
		return leftSlug < rightSlug
	})
	return files, nil
}

func collectADRs(root string) ([]ADR, error) {
	adrs, readErr, parseErr := collectADRsDetailed(root)
	if readErr != nil {
		return nil, readErr
	}
	return adrs, parseErr
}

// collectADRsDetailed separates a directory-read failure from per-record
// read and parse errors. Display commands return a directory failure, but warn
// about individual unreadable or malformed records and use the records they
// could read.
func collectADRsDetailed(root string) (adrs []ADR, readErr error, parseErr error) {
	files, err := adrFilePaths(root)
	if err != nil {
		return nil, err, nil
	}
	var errs []error
	for _, path := range files {
		data, err := readWorkflowFile(path)
		if err != nil {
			adr := malformedADR(path, err)
			adr.readErr = err
			adrs = append(adrs, adr)
			errs = append(errs, fmt.Errorf("%s: %w", relPath(root, path), err))
			continue
		}
		adr, err := parseADRFromData(data, path)
		if err != nil {
			adr = malformedADR(path, err)
			errs = append(errs, fmt.Errorf("%s: %w", relPath(root, path), err))
		}
		adrs = append(adrs, adr)
	}
	sort.Slice(adrs, func(i, j int) bool {
		if adrs[i].ID != adrs[j].ID {
			return adrIDLess(adrs[i].ID, adrs[j].ID)
		}
		return adrs[i].Slug < adrs[j].Slug
	})
	return adrs, nil, errors.Join(errs...)
}

func adrReadError(root string, adr ADR) error {
	return fmt.Errorf("reading %s: %w", relPath(root, adr.Path), adr.readErr)
}

func parseADR(path string) (ADR, error) {
	data, err := readWorkflowFile(path)
	if err != nil {
		return ADR{}, err
	}
	return parseADRFromData(data, path)
}

func parseADRFromData(data []byte, path string) (ADR, error) {
	id, slug, ok := splitADRFileName(path)
	if !ok {
		return ADR{}, fmt.Errorf("ADR filename must match NNN-kebab-slug.md")
	}
	paddedID := fmt.Sprintf("%03d", id)
	text := string(data)
	_, _, hasFrontMatter, err := splitFrontMatter(text)
	if err != nil {
		return ADR{}, fmt.Errorf("ADR front matter is not closed")
	}
	if !hasFrontMatter {
		return parseLegacyADR(text, path, paddedID, slug), nil
	}
	meta, body, err := parseFrontMatter(text)
	if err != nil {
		return ADR{}, err
	}
	if metaID := strings.TrimSpace(meta["id"]); metaID != "" && metaID != paddedID {
		return ADR{}, fmt.Errorf("ADR id %q does not match filename id %s", metaID, paddedID)
	}
	title := headingTitle(body, paddedID)
	body = stripHeading(body, title)
	adr := ADR{
		ID:             paddedID,
		Slug:           slug,
		Title:          title,
		Status:         meta["status"],
		Date:           meta["date"],
		DecisionMakers: meta["decision-makers"],
		Consulted:      meta["consulted"],
		Informed:       meta["informed"],
		Extra:          adrMetaExtra(meta),
		Path:           path,
		Body:           body,
		Kind:           adrKindMADR,
	}
	return adr, nil
}

func parseLegacyADR(text string, path string, id string, slug string) ADR {
	title := headingTitle(text, id)
	if strings.HasPrefix(title, "ADR ") {
		prefix := "ADR " + id + ":"
		if strings.HasPrefix(title, prefix) {
			title = strings.TrimSpace(strings.TrimPrefix(title, prefix))
		}
	}
	body := stripHeading(text, headingTitle(text, id))
	return ADR{
		ID:     id,
		Slug:   slug,
		Title:  title,
		Path:   path,
		Body:   body,
		Kind:   adrKindLegacy,
		Extra:  map[string]string{},
		Status: legacyBoldValue(text, "Status"),
		Date:   legacyBoldValue(text, "Date"),
	}
}

func malformedADR(path string, err error) ADR {
	id, slug, ok := splitADRFileName(path)
	adr := ADR{
		Path:       path,
		Kind:       adrKindMalformed,
		ParseError: err.Error(),
		Extra:      map[string]string{},
	}
	if ok {
		adr.ID = fmt.Sprintf("%03d", id)
		adr.Slug = slug
	}
	return adr
}

// validateADRFrontMatterValue checks that a front matter value does not start with
// a YAML block-scalar indicator (| or >). renderFrontMatterScalar would quote
// these values correctly for round-trip safety, but rejecting them early gives
// clearer user feedback when the value looks like a likely mistake.
func validateADRFrontMatterValue(field, value string) error {
	if value == "" {
		return nil
	}
	if strings.HasPrefix(value, "|") || strings.HasPrefix(value, ">") {
		return usageError(fmt.Sprintf("unsupported block scalar in front matter field %q", field))
	}
	return nil
}

func renderADR(adr ADR) string {
	var b strings.Builder
	fmt.Fprintln(&b, "---")
	fmt.Fprintf(&b, "status: %s\n", renderFrontMatterScalar(adr.Status))
	fmt.Fprintf(&b, "date: %s\n", renderFrontMatterScalar(adr.Date))
	if adr.DecisionMakers != "" {
		fmt.Fprintf(&b, "decision-makers: %s\n", renderFrontMatterScalar(adr.DecisionMakers))
	}
	if adr.Consulted != "" {
		fmt.Fprintf(&b, "consulted: %s\n", renderFrontMatterScalar(adr.Consulted))
	}
	if adr.Informed != "" {
		fmt.Fprintf(&b, "informed: %s\n", renderFrontMatterScalar(adr.Informed))
	}
	for _, k := range sortedKeys(adr.Extra) {
		fmt.Fprintf(&b, "%s: %s\n", k, renderFrontMatterScalar(adr.Extra[k]))
	}
	fmt.Fprintln(&b, "---")
	fmt.Fprintf(&b, "# %s\n", strings.ReplaceAll(strings.ReplaceAll(adr.Title, "\r\n", " "), "\n", " "))
	body := strings.TrimSpace(adr.Body)
	if body != "" {
		fmt.Fprintf(&b, "\n%s\n", body)
	}
	return b.String()
}

func matchADR(pattern string, adrs []ADR) (ADR, bool) {
	normalized, ok := normalizeADRRef(pattern)
	if ok {
		for _, adr := range adrs {
			if adrRef(adr) == normalized || adr.ID == normalized {
				return adr, true
			}
		}
	}
	for _, adr := range adrs {
		if adr.ID == pattern || adrRef(adr) == pattern {
			return adr, true
		}
	}
	return ADR{}, false
}

func resolveADR(pattern string, adrs []ADR) (ADR, error) {
	if adr, ok := matchADR(pattern, adrs); ok {
		return adr, nil
	}
	return ADR{}, fmt.Errorf("ADR %q not found", pattern)
}

// adrAllocation is the shared result of ADR ID allocation. Source names the
// evidence that set the maximum the ID follows: "current", "min", or the path
// of a linked worktree. ConflictPath is set when the selected ID is already
// claimed by a file in the scanned scope, even one whose name is malformed.
// ConflictInCurrent reports whether that file is in the command's own checkout.
type adrAllocation struct {
	ID                string
	MaxExisting       int
	Source            string
	Warnings          []string
	ConflictPath      string
	ConflictInCurrent bool
}

// allocateADRID computes the next ADR ID. The default allocation reads only
// the current checkout's docs/adr filenames, which is the behavior adr create
// has always had. With allWorktrees it also reads every checkout Git lists,
// warning once for a worktree it cannot read. floor raises the result when it
// is above the next number; it never lowers the allocation below an existing
// record. The allocator writes nothing and takes no lock.
func allocateADRID(root string, allWorktrees bool, floor int) (adrAllocation, error) {
	alloc := adrAllocation{Source: "current", Warnings: []string{}}
	files, err := adrFilePaths(root)
	if err != nil {
		return adrAllocation{}, err
	}
	checkouts := [][]string{files}
	alloc.MaxExisting = maxADRID(files)

	if allWorktrees {
		if !hasGitMetadata(root) {
			return adrAllocation{}, fmt.Errorf("--all-worktrees requires a Git repository, and %s has no .git", filepath.ToSlash(root))
		}
		worktrees, err := gitWorktreePaths(root)
		if err != nil {
			return adrAllocation{}, fmt.Errorf("listing Git worktrees for ADR allocation: %w", err)
		}
		for _, worktree := range worktrees {
			if sameDirectory(worktree, root) {
				continue
			}
			info, err := os.Stat(worktree)
			if err != nil {
				alloc.Warnings = append(alloc.Warnings, fmt.Sprintf("skipping worktree %s: %v", filepath.ToSlash(worktree), err))
				continue
			}
			if !info.IsDir() {
				alloc.Warnings = append(alloc.Warnings, fmt.Sprintf("skipping worktree %s: not a directory", filepath.ToSlash(worktree)))
				continue
			}
			files, err := adrFilePaths(worktree)
			if err != nil {
				alloc.Warnings = append(alloc.Warnings, fmt.Sprintf("skipping worktree %s: %v", filepath.ToSlash(worktree), err))
				continue
			}
			checkouts = append(checkouts, files)
			if maxID := maxADRID(files); maxID > alloc.MaxExisting {
				alloc.MaxExisting = maxID
				alloc.Source = filepath.ToSlash(worktree)
			}
		}
	}

	next := alloc.MaxExisting + 1
	if floor > next {
		next = floor
		alloc.Source = "min"
	}
	if next > 999 {
		return alloc, fmt.Errorf("ADR numbering space is exhausted: the next ID would be %d, but ADR filenames use three digits (000-999)", next)
	}
	alloc.ID = fmt.Sprintf("%03d", next)
	for i, files := range checkouts {
		if path, ok := adrFileWithID(files, next); ok {
			alloc.ConflictPath = path
			alloc.ConflictInCurrent = i == 0
			break
		}
	}
	return alloc, nil
}

// maxADRID returns the highest number a valid ADR filename in files claims.
func maxADRID(files []string) int {
	maxID := 0
	for _, path := range files {
		if n, _, ok := splitADRFileName(path); ok && n > maxID {
			maxID = n
		}
	}
	return maxID
}

// adrFileWithID finds a file in one checkout that claims id. It accepts a
// malformed filename that still begins with the three-digit ID, because such a
// file reserves the number even though the allocator cannot parse it as an ADR.
func adrFileWithID(files []string, id int) (string, bool) {
	for _, path := range files {
		if n, ok := adrFileNameID(path); ok && n == id {
			return path, true
		}
	}
	return "", false
}

// adrFileNameID reads the three-digit number a file claims, whether or not the
// rest of the name is a valid ADR slug. A filename that does not begin with
// three digits followed by a separator is not an ADR number claim.
func adrFileNameID(path string) (int, bool) {
	base := strings.TrimSuffix(filepath.Base(path), ".md")
	if len(base) < 3 {
		return 0, false
	}
	for _, r := range base[:3] {
		if r < '0' || r > '9' {
			return 0, false
		}
	}
	if len(base) > 3 {
		switch base[3] {
		case '-', '_', ' ', '.':
		default:
			return 0, false
		}
	}
	n, err := strconv.Atoi(base[:3])
	if err != nil {
		return 0, false
	}
	return n, true
}

// sameDirectory reports whether two paths name the same directory. Git may
// report a worktree path through a symlinked spelling (macOS /var reaches
// /private/var), so a literal comparison falls back to resolving both.
func sameDirectory(a string, b string) bool {
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	resolvedA, errA := resolveProjectPath(a)
	resolvedB, errB := resolveProjectPath(b)
	return errA == nil && errB == nil && resolvedA == resolvedB
}

func validADRStatus(status string) bool {
	switch status {
	case "proposed", "accepted", "rejected", "deprecated":
		return true
	default:
		return adrSupersededStatusPattern.MatchString(status)
	}
}

func rewriteADRFrontMatter(paths workflowPaths, path string, fields map[string]string) error {
	return rewriteADR(paths, path, fields, nil)
}

func rewriteADR(paths workflowPaths, path string, fields map[string]string, updateBody func(string) string) error {
	data, err := os.ReadFile(path) // #nosec G304 // path comes from resolved ADR files under docs/adr.
	if err != nil {
		return err
	}
	text := string(data)
	raw, body, newline, ok, err := splitRawFrontMatter(text)
	if err != nil {
		return fmt.Errorf("ADR front matter is missing or not closed")
	}
	if !ok {
		return fmt.Errorf("ADR front matter is missing or not closed")
	}
	if updateBody != nil {
		body = updateBody(body)
	}
	updated := ensureSingleTrailingNewline(renderRawFrontMatter(updateRawFrontMatter(raw, newline, fields), body, newline), newline)
	if updated == text {
		return nil
	}
	return writeOwned(paths, path, []byte(updated))
}

// ensureSingleTrailingNewline makes a rewritten ADR end with exactly one
// newline. Body edits that rebuild the tail of a section drop the file's final
// newline, which markdownlint reports as MD047 for linted ADR directories.
func ensureSingleTrailingNewline(text string, newline string) string {
	return strings.TrimRight(text, "\r\n") + newline
}

func splitRawFrontMatter(text string) (string, string, string, bool, error) {
	for _, newline := range []string{"\n", "\r\n"} {
		open := "---" + newline
		if !strings.HasPrefix(text, open) {
			// A lone opening delimiter with no newline is malformed regardless of newline style.
			if text == "---" {
				return "", "", newline, false, fmt.Errorf("front matter is not closed")
			}
			continue
		}
		rest := text[len(open):]
		// Empty front matter: closing delimiter immediately after opening.
		closeDelim := "---"
		if rest == closeDelim {
			return "", "", newline, true, nil
		}
		if strings.HasPrefix(rest, closeDelim+newline) {
			return "", rest[len(closeDelim)+len(newline):], newline, true, nil
		}
		// Non-empty front matter: look for closing delimiter on its own line.
		close := newline + "---" + newline
		end := strings.Index(rest, close)
		if end >= 0 {
			rawEnd := end
			bodyStart := end + len(close)
			return rest[:rawEnd], text[len(open)+bodyStart:], newline, true, nil
		}
		// Closing delimiter at end of file (no trailing newline).
		endEOF := newline + "---"
		if strings.HasSuffix(rest, endEOF) {
			rawEnd := len(rest) - len(endEOF)
			return rest[:rawEnd], "", newline, true, nil
		}
		return "", "", newline, false, fmt.Errorf("front matter is not closed")
	}
	return "", text, "\n", false, nil
}

func updateRawFrontMatter(raw string, newline string, fields map[string]string) string {
	if len(fields) == 0 {
		return raw
	}
	lines := strings.Split(raw, newline)
	seen := map[string]bool{}
	for i, line := range lines {
		key, _, ok, err := parseFrontMatterLine(line)
		if err != nil || !ok {
			continue
		}
		value, replace := fields[key]
		if !replace {
			continue
		}
		lines[i] = key + ": " + value
		seen[key] = true
	}
	for _, key := range sortedKeys(fields) {
		if seen[key] {
			continue
		}
		lines = append(lines, key+": "+fields[key])
	}
	return strings.Join(lines, newline)
}

func renderRawFrontMatter(raw string, body string, newline string) string {
	return "---" + newline + raw + newline + "---" + newline + body
}

func upsertADRSupersessionNote(body string, replacement ADR) string {
	return upsertADRSection(body, "Supersession", "Superseded by "+adrMarkdownLink(replacement)+".")
}

func upsertADRMoreInformationReference(body string, superseded ADR) string {
	return upsertADRMoreInformationLine(body, "- Supersedes "+adrMarkdownLink(superseded)+".", "ADR-"+superseded.ID)
}

func upsertADRSection(body string, heading string, content string) string {
	newline := dominantNewline(body)
	lines := splitLinesForEdit(body)
	sections := locateHeadingSections(lines, []string{heading})
	if len(sections) > 0 {
		// Preserve the established first-match behavior for repeated headings.
		section := sections[0]
		trimmedLine := strings.TrimSpace(lines[section.Start])
		replacement := []string{trimmedLine, "", content}
		if section.End < len(lines) {
			replacement = append(replacement, "")
		}
		updated := append([]string{}, lines[:section.Start]...)
		updated = append(updated, replacement...)
		updated = append(updated, lines[section.End:]...)
		return joinLinesForEdit(updated, newline)
	}
	section := "## " + heading + "\n\n" + content
	normalizedBody := strings.ReplaceAll(body, "\r\n", "\n")
	if strings.TrimSpace(normalizedBody) == "" {
		return withNewlineStyle(section+"\n", newline)
	}
	separator := "\n\n"
	if strings.HasSuffix(normalizedBody, "\n\n") {
		separator = ""
	} else if strings.HasSuffix(normalizedBody, "\n") {
		separator = "\n"
	}
	return withNewlineStyle(normalizedBody+separator+section+"\n", newline)
}

func upsertADRMoreInformationLine(body string, line string, match string) string {
	newline := dominantNewline(body)
	lines := splitLinesForEdit(body)
	sections := locateHeadingSections(lines, []string{"More Information"})
	if len(sections) > 0 {
		// Preserve the established first-match behavior for repeated headings.
		section := sections[0]
		content := append([]string{}, lines[section.Start+1:section.End]...)
		filtered := content[:0]
		for _, existing := range content {
			if strings.Contains(existing, match) {
				continue
			}
			filtered = append(filtered, existing)
		}
		for len(filtered) > 0 && strings.TrimSpace(filtered[len(filtered)-1]) == "" {
			filtered = filtered[:len(filtered)-1]
		}
		if len(filtered) > 0 && strings.TrimSpace(filtered[len(filtered)-1]) != "" {
			filtered = append(filtered, "")
		}
		filtered = append(filtered, line)
		if section.End < len(lines) {
			filtered = append(filtered, "")
		}
		updated := append([]string{}, lines[:section.Start+1]...)
		updated = append(updated, filtered...)
		updated = append(updated, lines[section.End:]...)
		return joinLinesForEdit(updated, newline)
	}
	return upsertADRSection(body, "More Information", line)
}

func dominantNewline(text string) string {
	if strings.Contains(text, "\r\n") {
		return "\r\n"
	}
	return "\n"
}

func splitLinesForEdit(text string) []string {
	return strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
}

func joinLinesForEdit(lines []string, newline string) string {
	return withNewlineStyle(strings.Join(lines, "\n"), newline)
}

func withNewlineStyle(text string, newline string) string {
	if newline == "\r\n" {
		return strings.ReplaceAll(text, "\n", "\r\n")
	}
	return text
}

func adrMarkdownLink(adr ADR) string {
	return fmt.Sprintf("[ADR-%s](%s-%s.md)", adr.ID, adr.ID, adr.Slug)
}

func splitADRFileName(path string) (int, string, bool) {
	base := strings.TrimSuffix(filepath.Base(path), ".md")
	idPart, slug, ok := strings.Cut(base, "-")
	if !ok || len(idPart) != 3 || !validADRSlug(slug) {
		return 0, "", false
	}
	for _, r := range idPart {
		if r < '0' || r > '9' {
			return 0, "", false
		}
	}
	n, err := strconv.Atoi(idPart)
	if err != nil {
		return 0, "", false
	}
	return n, slug, true
}

func validADRSlug(slug string) bool {
	if slug == "" || slug[0] == '-' || slug[len(slug)-1] == '-' {
		return false
	}
	previousDash := false
	for _, r := range slug {
		switch {
		case r >= 'a' && r <= 'z':
			previousDash = false
		case r >= '0' && r <= '9':
			previousDash = false
		case r == '-':
			if previousDash {
				return false
			}
			previousDash = true
		default:
			return false
		}
	}
	return true
}

func normalizeADRRef(ref string) (string, bool) {
	n, suffix, ok := splitADRRef(ref)
	if !ok {
		return "", false
	}
	return fmt.Sprintf("%03d%s", n, suffix), true
}

func splitADRRef(ref string) (int, string, bool) {
	i := 0
	for i < len(ref) && ref[i] >= '0' && ref[i] <= '9' {
		i++
	}
	if i == 0 {
		return 0, "", false
	}
	if i > 3 {
		return 0, "", false
	}
	suffix := ref[i:]
	if suffix != "" && !strings.HasPrefix(suffix, "-") {
		return 0, "", false
	}
	n, err := strconv.Atoi(ref[:i])
	if err != nil {
		return 0, "", false
	}
	return n, suffix, true
}

func adrRef(adr ADR) string {
	if adr.Slug == "" {
		return adr.ID
	}
	return adr.ID + "-" + adr.Slug
}

func adrIDLess(a string, b string) bool {
	an, aerr := strconv.Atoi(a)
	bn, berr := strconv.Atoi(b)
	if aerr == nil && berr == nil && an != bn {
		return an < bn
	}
	return a < b
}

func adrMetaExtra(meta map[string]string) map[string]string {
	extra := map[string]string{}
	for k, v := range meta {
		switch k {
		case "id", "status", "date", "decision-makers", "consulted", "informed":
		default:
			extra[k] = v
		}
	}
	return extra
}

func legacyBoldValue(text string, field string) string {
	prefix := "**" + field + ":**"
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, prefix) {
			return strings.TrimSpace(strings.TrimPrefix(trimmed, prefix))
		}
	}
	return ""
}
