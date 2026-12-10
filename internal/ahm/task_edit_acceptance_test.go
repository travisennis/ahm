package ahm

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// normalizeUpdatedValue removes the variable timestamp so a byte-preservation
// assertion can compare everything else exactly.
func normalizeUpdatedValue(content string) string {
	lines := strings.Split(content, "\n")
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "updated:") {
			lines[i] = "updated: <stamp>"
		}
	}
	return strings.Join(lines, "\n")
}

// addCanonicalTrailingBlankLine makes a fixture end the way renderTask writes a
// body record: the final content line, a blank line, then EOF.
func addCanonicalTrailingBlankLine(t *testing.T, path string) {
	t.Helper()
	content := mustRead(t, path)
	if err := os.WriteFile(path, []byte(content+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestTaskEditCheckAllLeavesRestByteIdentical(t *testing.T) {
	root := projectRoot(t)
	body := "## Summary\n\nKeep    this line.  \n\n- [ ] summary item\n\n" +
		"## Acceptance Notes\n\n" +
		"- [ ] first\n" +
		"  - [ ] nested\n" +
		"- [x] already\n" +
		"* [ ] star\n\n" +
		"```text\n- [ ] fenced\n```\n\n" +
		"    - [ ] indented\n\n" +
		"## Comments\n\n**2026-01-01T00:00:00Z** — log\n\n- [ ] comment item\n\n" +
		"## Cancellation Reason\n\nkeep reason\n"
	path := writeEditableTask(t, root, "270", "Acceptance", "updated: 2026-01-01T00:00:00Z\n", body)
	addCanonicalTrailingBlankLine(t, path)
	before := mustRead(t, path)

	stdout, stderr, code := runTaskEdit(t, root, "270", "--check-all")
	if code != 0 {
		t.Fatalf("exit code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
	if got := strings.TrimSpace(stdout); got != "270 updated (acceptance)" {
		t.Errorf("stdout = %q, want %q", got, "270 updated (acceptance)")
	}

	want := strings.ReplaceAll(before, "- [ ] first", "- [x] first")
	want = strings.ReplaceAll(want, "  - [ ] nested", "  - [x] nested")
	want = strings.ReplaceAll(want, "* [ ] star", "* [x] star")
	if got, want := normalizeUpdatedValue(mustRead(t, path)), normalizeUpdatedValue(want); got != want {
		t.Errorf("record changed outside the acceptance checkboxes:\ngot:\n%s\nwant:\n%s", got, want)
	}
	after := mustRead(t, path)
	assertContainsAll(t, after,
		"- [ ] summary item",
		"```text\n- [ ] fenced\n```",
		"    - [ ] indented",
		"**2026-01-01T00:00:00Z** — log",
		"- [ ] comment item",
		"## Cancellation Reason\n\nkeep reason",
	)
}

func TestTaskEditCheckSingleIsIdempotentAndReportsCandidates(t *testing.T) {
	root := projectRoot(t)
	body := "## Acceptance Notes\n\n" +
		"- [ ] verify parser\n" +
		"- [ ] verify output\n" +
		"- [ ] check writer\n" +
		"- [x] already done\n"
	path := writeEditableTask(t, root, "270", "Acceptance", "updated: 2026-01-01T00:00:00Z\n", body)

	_, stderr, code := runTaskEdit(t, root, "270", "--check", "verify parser")
	if code != 0 {
		t.Fatalf("exact check exit code = %d, stderr = %q", code, stderr)
	}
	assertFileContainsAll(t, path, "- [x] verify parser", "- [ ] verify output", "- [ ] check writer")
	first := mustRead(t, path)

	stdout, stderr, code := runTaskEdit(t, root, "270", "--check", "verify parser")
	if code != 0 {
		t.Fatalf("repeated check exit code = %d, stderr = %q", code, stderr)
	}
	if got := strings.TrimSpace(stdout); got != "270 unchanged" {
		t.Errorf("stdout = %q, want unchanged", got)
	}
	if after := mustRead(t, path); after != first {
		t.Errorf("idempotent check rewrote the record:\nbefore:\n%s\nafter:\n%s", first, after)
	}

	_, stderr, code = runTaskEdit(t, root, "270", "--check", "writer")
	if code != 0 {
		t.Fatalf("substring check exit code = %d, stderr = %q", code, stderr)
	}
	assertFileContainsAll(t, path, "- [x] check writer")

	stdout, stderr, code = runTaskEdit(t, root, "270", "--check", "parser")
	if code != 0 {
		t.Fatalf("checked-item match exit code = %d, stderr = %q", code, stderr)
	}
	if got := strings.TrimSpace(stdout); got != "270 unchanged" {
		t.Errorf("checked-item match stdout = %q, want unchanged", got)
	}

	root = projectRoot(t)
	body = "## Acceptance Notes\n\n- [ ] verify parser\n- [ ] verify output\n"
	path = writeEditableTask(t, root, "270", "Acceptance", "updated: 2026-01-01T00:00:00Z\n", body)
	beforeAmbiguous := mustRead(t, path)
	_, stderr, code = runTaskEdit(t, root, "270", "--check", "verify")
	if code != 2 {
		t.Fatalf("ambiguous check exit code = %d, stderr = %q", code, stderr)
	}
	assertContainsAll(t, stderr, "ambiguous", "verify parser", "verify output")
	if after := mustRead(t, path); after != beforeAmbiguous {
		t.Errorf("ambiguous check rewrote the record")
	}

	_, stderr, code = runTaskEdit(t, root, "270", "--check", "missing")
	if code != 2 {
		t.Fatalf("missing check exit code = %d, stderr = %q", code, stderr)
	}
	assertContainsAll(t, stderr, "matched no acceptance item", "verify parser", "verify output")
	if after := mustRead(t, path); after != beforeAmbiguous {
		t.Errorf("missing check rewrote the record")
	}
}

func TestTaskEditCheckPrefersUncheckedDuplicate(t *testing.T) {
	root := projectRoot(t)
	path := writeEditableTask(t, root, "270", "Checked duplicate", "updated: 2026-01-01T00:00:00Z\n",
		"## Acceptance Notes\n\n- [x] verify\n- [ ] verify\n")

	stdout, stderr, code := runTaskEdit(t, root, "270", "--check", "verify")
	if code != 0 {
		t.Fatalf("exit code = %d, stderr = %q", code, stderr)
	}
	if got := strings.TrimSpace(stdout); got != "270 updated (acceptance)" {
		t.Errorf("stdout = %q", got)
	}
	assertFileContainsAll(t, path, "- [x] verify\n- [x] verify")
}

func TestTaskEditCheckAllCheckedDuplicatesIsUnchanged(t *testing.T) {
	root := projectRoot(t)
	path := writeEditableTask(t, root, "270", "Checked duplicates", "updated: 2026-01-01T00:00:00Z\n",
		"## Acceptance Notes\n\n- [x] done\n- [X] done\n")
	before := mustRead(t, path)

	stdout, stderr, code := runTaskEdit(t, root, "270", "--check", "done")
	if code != 0 {
		t.Fatalf("exit code = %d, stderr = %q", code, stderr)
	}
	if got := strings.TrimSpace(stdout); got != "270 unchanged" {
		t.Errorf("stdout = %q, want unchanged", got)
	}
	if after := mustRead(t, path); after != before {
		t.Errorf("checked duplicate check rewrote the record")
	}
}

func TestTaskEditCheckRejectsDuplicateExactItems(t *testing.T) {
	root := projectRoot(t)
	path := writeEditableTask(t, root, "270", "Duplicates", "updated: 2026-01-01T00:00:00Z\n",
		"## Acceptance Notes\n\n- [ ] same text\n- [ ] same text\n- [ ] other\n")
	before := mustRead(t, path)

	_, stderr, code := runTaskEdit(t, root, "270", "--check", "same text")
	if code != 2 {
		t.Fatalf("exit code = %d, stderr = %q, want 2", code, stderr)
	}
	assertContainsAll(t, stderr, "ambiguous", "same text")
	if after := mustRead(t, path); after != before {
		t.Errorf("ambiguous exact check rewrote the record")
	}
}

func TestTaskEditCheckRequiresAcceptanceSection(t *testing.T) {
	root := projectRoot(t)
	path := writeEditableTask(t, root, "270", "No acceptance", "", "## Summary\n\nNothing here.\n")
	before := mustRead(t, path)

	for _, args := range [][]string{{"--check", "anything"}, {"--check-all"}} {
		_, stderr, code := runTaskEdit(t, root, append([]string{"270"}, args...)...)
		if code != 2 {
			t.Errorf("%v exit code = %d, stderr = %q, want 2", args, code, stderr)
		}
		assertContainsAll(t, stderr, "require an acceptance section")
	}
	if after := mustRead(t, path); after != before {
		t.Errorf("missing acceptance check rewrote the record")
	}
}

func TestTaskEditAcceptanceNoteAppendsAndIsIdempotent(t *testing.T) {
	root := projectRoot(t)
	body := "## Summary\n\nKeep.\n\n" +
		"## Acceptance Notes\n\n- [x] one\n\n" +
		"## Comments\n\n**2026-01-01T00:00:00Z** — log\n\n" +
		"## Cancellation Reason\n\nwhy\n"
	path := writeEditableTask(t, root, "270", "Notes", "updated: 2026-01-01T00:00:00Z\n", body)
	before := mustRead(t, path)

	stdout, stderr, code := runTaskEdit(t, root, "270", "--acceptance-note", "Reviewed output.")
	if code != 0 {
		t.Fatalf("exit code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
	if got := strings.TrimSpace(stdout); got != "270 updated (acceptance)" {
		t.Errorf("stdout = %q, want %q", got, "270 updated (acceptance)")
	}
	want := strings.Replace(before, "\n\n## Comments", "\n\nReviewed output.\n\n## Comments", 1)
	if got, want := normalizeUpdatedValue(mustRead(t, path)), normalizeUpdatedValue(want); got != want {
		t.Errorf("note changed unrelated bytes:\ngot:\n%s\nwant:\n%s", got, want)
	}
	assertFileContainsAll(t, path, "## Comments\n\n**2026-01-01T00:00:00Z** — log", "## Cancellation Reason\n\nwhy")
	first := mustRead(t, path)

	stdout, stderr, code = runTaskEdit(t, root, "270", "--acceptance-note", "Reviewed output.")
	if code != 0 {
		t.Fatalf("repeated note exit code = %d, stderr = %q", code, stderr)
	}
	if got := strings.TrimSpace(stdout); got != "270 unchanged" {
		t.Errorf("repeated note stdout = %q, want unchanged", got)
	}
	if after := mustRead(t, path); after != first {
		t.Errorf("repeated note rewrote the record")
	}
}

func TestTaskEditAcceptanceNoteCreatesSectionBeforeComments(t *testing.T) {
	root := projectRoot(t)
	body := "## Summary\n\nKeep.\n\n## Comments\n\n**2026-01-01T00:00:00Z** — log\n\n" +
		"## Cancellation Reason\n\nwhy\n"
	path := writeEditableTask(t, root, "270", "No notes", "updated: 2026-01-01T00:00:00Z\n", body)
	before := mustRead(t, path)

	_, stderr, code := runTaskEdit(t, root, "270", "--acceptance-note", "Created here.")
	if code != 0 {
		t.Fatalf("exit code = %d, stderr = %q", code, stderr)
	}
	want := strings.Replace(before, "\n## Comments", "\n## Acceptance Notes\n\nCreated here.\n\n## Comments", 1)
	if got, want := normalizeUpdatedValue(mustRead(t, path)), normalizeUpdatedValue(want); got != want {
		t.Errorf("missing section insertion mismatch:\ngot:\n%s\nwant:\n%s", got, want)
	}
	assertFileContainsAll(t, path, "## Comments\n\n**2026-01-01T00:00:00Z** — log", "## Cancellation Reason\n\nwhy")
}

func TestTaskEditAcceptanceNoteAppendsToLevelThreeNotes(t *testing.T) {
	root := projectRoot(t)
	body := "## Plan\n\n### Acceptance Notes\n\n- [x] one\n"
	path := writeEditableTask(t, root, "270", "Nested notes", "updated: 2026-01-01T00:00:00Z\n", body)

	_, stderr, code := runTaskEdit(t, root, "270", "--acceptance-note", "Nested note.")
	if code != 0 {
		t.Fatalf("exit code = %d, stderr = %q", code, stderr)
	}
	after := mustRead(t, path)
	assertContainsAll(t, after, "### Acceptance Notes\n\n- [x] one\n\nNested note.")
	if strings.Contains(after, "\n## Acceptance Notes\n") {
		t.Errorf("level-two Acceptance Notes section was created despite the level-three section")
	}
}

func TestTaskEditAcceptanceNoteDoesNotReparentNestedComments(t *testing.T) {
	root := projectRoot(t)
	body := "## Fix Direction\n\nKeep the parent.\n\n### Comments\n\nNested log.\n"
	path := writeEditableTask(t, root, "270", "Nested comments", "updated: 2026-01-01T00:00:00Z\n", body)

	_, stderr, code := runTaskEdit(t, root, "270", "--acceptance-note", "At EOF.")
	if code != 0 {
		t.Fatalf("exit code = %d, stderr = %q", code, stderr)
	}
	after := mustRead(t, path)
	if strings.Index(after, "### Comments") > strings.Index(after, "## Acceptance Notes") {
		t.Fatalf("nested Comments heading was re-parented:\n%s", after)
	}
	assertContainsAll(t, after, "### Comments\n\nNested log.", "## Acceptance Notes\n\nAt EOF.")
}

func TestTaskEditAcceptanceNoteTargetsAcceptanceNotesHeading(t *testing.T) {
	root := projectRoot(t)
	body := "## Acceptance Criteria\n\n- [ ] criterion\n\n" +
		"## Comments\n\n**2026-01-01T00:00:00Z** — log\n"
	path := writeEditableTask(t, root, "270", "Criteria", "updated: 2026-01-01T00:00:00Z\n", body)

	_, stderr, code := runTaskEdit(t, root, "270", "--acceptance-note", "First note.")
	if code != 0 {
		t.Fatalf("exit code = %d, stderr = %q", code, stderr)
	}
	after := mustRead(t, path)
	assertContainsAll(t, after,
		"## Acceptance Criteria\n\n- [ ] criterion",
		"## Acceptance Notes\n\nFirst note.\n\n## Comments",
	)

	_, stderr, code = runTaskEdit(t, root, "270", "--check-all", "--acceptance-note", "Second note.")
	if code != 0 {
		t.Fatalf("second edit exit code = %d, stderr = %q", code, stderr)
	}
	assertFileContainsAll(t, path,
		"## Acceptance Criteria\n\n- [x] criterion",
		"## Acceptance Notes\n\nFirst note.\n\nSecond note.\n\n## Comments",
	)
}

func TestTaskEditAcceptanceNoteCreatesInBodylessRecord(t *testing.T) {
	root := projectRoot(t)
	path := filepath.Join(root, ".ahm", "tasks", "active", "270.md")
	content := "---\n" +
		"id: 270\n" +
		"title: Bodyless\n" +
		"status: Pending\n" +
		"priority: P2\n" +
		"effort: S\n" +
		"labels: type:task, area:cli\n" +
		"depends_on: -\n" +
		"updated: 2026-01-01T00:00:00Z\n" +
		"---\n"
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	_, stderr, code := runTaskEdit(t, root, "270", "--acceptance-note", "Inserted.")
	if code != 0 {
		t.Fatalf("exit code = %d, stderr = %q", code, stderr)
	}
	assertContainsAll(t, mustRead(t, path),
		"---\n\n## Acceptance Notes\n\nInserted.\n",
	)
}

func TestTaskEditAcceptanceNoteAppendsWhenSectionIsLast(t *testing.T) {
	root := projectRoot(t)
	body := "## Summary\n\nKeep.\n\n## Acceptance Notes\n\n- [x] one\n"
	path := writeEditableTask(t, root, "270", "Last section", "updated: 2026-01-01T00:00:00Z\n", body)
	addCanonicalTrailingBlankLine(t, path)
	before := mustRead(t, path)

	_, stderr, code := runTaskEdit(t, root, "270", "--acceptance-note", "Last note.")
	if code != 0 {
		t.Fatalf("exit code = %d, stderr = %q", code, stderr)
	}
	want := strings.TrimRight(before, "\n") + "\n\nLast note.\n\n"
	if got, want := normalizeUpdatedValue(mustRead(t, path)), normalizeUpdatedValue(want); got != want {
		t.Errorf("last-section note mismatch:\ngot:\n%s\nwant:\n%s", got, want)
	}
}

func TestTaskEditAcceptanceNoteCreatesAtEndWithoutComments(t *testing.T) {
	root := projectRoot(t)
	path := writeEditableTask(t, root, "270", "No comments", "updated: 2026-01-01T00:00:00Z\n",
		"## Summary\n\nKeep.\n")
	addCanonicalTrailingBlankLine(t, path)
	before := mustRead(t, path)

	_, stderr, code := runTaskEdit(t, root, "270", "--acceptance-note", "At the end.")
	if code != 0 {
		t.Fatalf("exit code = %d, stderr = %q", code, stderr)
	}
	want := strings.TrimRight(before, "\n") + "\n\n## Acceptance Notes\n\nAt the end.\n\n"
	if got, want := normalizeUpdatedValue(mustRead(t, path)), normalizeUpdatedValue(want); got != want {
		t.Errorf("end-of-body note mismatch:\ngot:\n%s\nwant:\n%s", got, want)
	}
}

func TestTaskEditAcceptanceNoteFillsEmptySection(t *testing.T) {
	root := projectRoot(t)
	body := "## Acceptance Notes\n\n## Comments\n\n**2026-01-01T00:00:00Z** — log\n"
	path := writeEditableTask(t, root, "270", "Empty notes", "updated: 2026-01-01T00:00:00Z\n", body)

	_, stderr, code := runTaskEdit(t, root, "270", "--acceptance-note", "Filled.")
	if code != 0 {
		t.Fatalf("exit code = %d, stderr = %q", code, stderr)
	}
	assertFileContainsAll(t, path,
		"## Acceptance Notes\n\nFilled.\n\n## Comments",
		"**2026-01-01T00:00:00Z** — log",
	)
}

func TestTaskEditAcceptancePreservesCRLF(t *testing.T) {
	root := projectRoot(t)
	body := "## Summary\n\nKeep.\n\n## Acceptance Notes\n\n- [ ] one\n"
	path := writeEditableTask(t, root, "270", "CRLF", "updated: 2026-01-01T00:00:00Z\n", body)
	lf := mustRead(t, path)
	before := strings.ReplaceAll(lf+"\n", "\n", "\r\n")
	if err := os.WriteFile(path, []byte(before), 0o644); err != nil {
		t.Fatal(err)
	}

	_, stderr, code := runTaskEdit(t, root, "270", "--check-all", "--acceptance-note", "Done.")
	if code != 0 {
		t.Fatalf("exit code = %d, stderr = %q", code, stderr)
	}
	after := mustRead(t, path)
	if !strings.Contains(after, "\r\n") {
		t.Fatalf("CRLF record was rewritten with LF:\n%q", after)
	}
	if strings.Contains(strings.ReplaceAll(after, "\r\n", ""), "\n") {
		t.Errorf("CRLF record contains a bare LF:\n%q", after)
	}
	want := strings.Replace(before, "- [ ] one\r\n", "- [x] one\r\n\r\nDone.\r\n", 1)
	if got, want := normalizeUpdatedValue(after), normalizeUpdatedValue(want); got != want {
		t.Errorf("CRLF rewrite mismatch:\ngot:\n%q\nwant:\n%q", got, want)
	}
}

func TestTaskEditAcceptanceNoteFileAndStdin(t *testing.T) {
	root := projectRoot(t)
	path := writeEditableTask(t, root, "270", "Note input", "updated: 2026-01-01T00:00:00Z\n",
		"## Acceptance Notes\n\n- [x] one\n")
	notePath := filepath.Join(root, "note.txt")
	if err := os.WriteFile(notePath, []byte("From file.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, stderr, code := runTaskEdit(t, root, "270", "--acceptance-note-file", notePath)
	if code != 0 {
		t.Fatalf("file note exit code = %d, stderr = %q", code, stderr)
	}
	assertFileContainsAll(t, path, "From file.")

	var out, errOut strings.Builder
	a := app{opts: options{root: root}, out: &out, err: &errOut, in: strings.NewReader("From stdin.\n")}
	if err := a.detectRoot(); err != nil {
		t.Fatal(err)
	}
	if err := a.taskEdit(taskEditArgs{
		id:                 "270",
		acceptanceNoteFile: "-",
		set:                map[string]bool{"acceptance-note-file": true},
	}); err != nil {
		t.Fatal(err)
	}
	assertFileContainsAll(t, path, "From stdin.")
}

func TestTaskEditAcceptanceNoteRejectsMultilineAndEmptyInput(t *testing.T) {
	root := projectRoot(t)
	path := writeEditableTask(t, root, "270", "Bad note", "updated: 2026-01-01T00:00:00Z\n",
		"## Acceptance Notes\n\n- [x] one\n")
	before := mustRead(t, path)
	multiline := filepath.Join(root, "multi.txt")
	if err := os.WriteFile(multiline, []byte("one\ntwo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	empty := filepath.Join(root, "empty.txt")
	if err := os.WriteFile(empty, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	cases := map[string][]string{
		"inline newline":         {"--acceptance-note", "one\ntwo"},
		"file newline":           {"--acceptance-note-file", multiline},
		"empty file":             {"--acceptance-note-file", empty},
		"empty inline":           {"--acceptance-note", ""},
		"empty note file":        {"--acceptance-note-file", ""},
		"heading note":           {"--acceptance-note", "## Follow-up"},
		"bare heading marker":    {"--acceptance-note", "##"},
		"fence note":             {"--acceptance-note", "```"},
		"tilde fence note":       {"--acceptance-note", "~~~text"},
		"checklist note":         {"--acceptance-note", "- [ ] Follow-up"},
		"note and file":          {"--acceptance-note", "inline", "--acceptance-note-file", multiline},
		"check and check-all":    {"--check", "one", "--check-all"},
		"check with body":        {"--check", "one", "--body", "replacement"},
		"note with body-file":    {"--acceptance-note", "note", "--body-file", multiline},
		"check-all with section": {"--check-all", "--section", "Summary", "--body", "replacement"},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			_, stderr, code := runTaskEdit(t, root, append([]string{"270"}, args...)...)
			if code != 2 {
				t.Errorf("exit code = %d, stderr = %q, want 2", code, stderr)
			}
			if strings.TrimSpace(stderr) == "" {
				t.Errorf("usage error printed no explanation")
			}
		})
	}
	if after := mustRead(t, path); after != before {
		t.Errorf("rejected acceptance edits rewrote the record")
	}
}

func TestTaskEditAcceptanceJSONAndDryRun(t *testing.T) {
	root := projectRoot(t)
	body := "## Acceptance Notes\n\n- [ ] verify\n"
	path := writeEditableTask(t, root, "270", "Structured", "updated: 2026-01-01T00:00:00Z\n", body)

	stdout, stderr, code := runCLI(t, "--root", root, "--json", "task", "edit", "270",
		"--check", "verify", "--acceptance-note", "Done.")
	if code != 0 {
		t.Fatalf("json edit exit code = %d, stderr = %q", code, stderr)
	}
	var payload struct {
		Updated    bool     `json:"updated"`
		Changed    []string `json:"changed"`
		Acceptance *struct {
			Checked []string `json:"checked"`
			Note    string   `json:"note"`
		} `json:"acceptance"`
		Task struct {
			Body string `json:"body"`
		} `json:"task"`
	}
	if err := json.Unmarshal([]byte(stdout), &payload); err != nil {
		t.Fatalf("decoding %q: %v", stdout, err)
	}
	if !payload.Updated {
		t.Errorf("updated = false, want true")
	}
	if strings.Join(payload.Changed, ",") != "acceptance" {
		t.Errorf("changed = %v, want [acceptance]", payload.Changed)
	}
	if payload.Acceptance == nil || strings.Join(payload.Acceptance.Checked, ",") != "verify" || payload.Acceptance.Note != "Done." {
		t.Errorf("acceptance payload = %#v", payload.Acceptance)
	}
	assertContainsAll(t, payload.Task.Body, "- [x] verify", "Done.")

	afterFirst := mustRead(t, path)
	stdout, stderr, code = runCLI(t, "--root", root, "--json", "task", "edit", "270",
		"--check", "verify", "--acceptance-note", "Done.")
	if code != 0 {
		t.Fatalf("json no-op exit code = %d, stderr = %q", code, stderr)
	}
	if !strings.Contains(stdout, `"updated": false`) || !strings.Contains(stdout, `"changed": []`) {
		t.Errorf("no-op JSON = %q", stdout)
	}
	if after := mustRead(t, path); after != afterFirst {
		t.Errorf("json no-op rewrote the record")
	}

	root = projectRoot(t)
	path = writeEditableTask(t, root, "270", "Preview", "updated: 2026-01-01T00:00:00Z\n", body)
	before := mustRead(t, path)
	stdout, stderr, code = runCLI(t, "--root", root, "--dry-run", "task", "edit", "270",
		"--check", "verify", "--acceptance-note", "Done.")
	if code != 0 {
		t.Fatalf("dry-run exit code = %d, stderr = %q", code, stderr)
	}
	assertContainsAll(t, stdout, "270 edit:", "270 acceptance check: verify", "270 acceptance note: Done.")
	if after := mustRead(t, path); after != before {
		t.Errorf("dry run rewrote the record")
	}
}

func TestTaskEditAcceptanceUsesFirstDuplicateHeading(t *testing.T) {
	root := projectRoot(t)
	body := "## Acceptance Notes\n\n- [ ] first\n\n## Acceptance Notes\n\n- [ ] second\n"
	path := writeEditableTask(t, root, "270", "Duplicates", "updated: 2026-01-01T00:00:00Z\n", body)

	_, stderr, code := runTaskEdit(t, root, "270", "--check-all", "--acceptance-note", "Only the first.")
	if code != 0 {
		t.Fatalf("exit code = %d, stderr = %q", code, stderr)
	}
	assertFileContainsAll(t, path,
		"## Acceptance Notes\n\n- [x] first\n\nOnly the first.\n\n## Acceptance Notes\n\n- [ ] second",
	)
}

func TestTaskEditAcceptanceCombinesWithFieldFlags(t *testing.T) {
	root := projectRoot(t)
	body := "## Acceptance Notes\n\n- [ ] one\n"
	path := writeEditableTask(t, root, "270", "Combined", "updated: 2026-01-01T00:00:00Z\n", body)

	stdout, stderr, code := runTaskEdit(t, root, "270", "--priority", "P1", "--check-all")
	if code != 0 {
		t.Fatalf("exit code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
	if got := strings.TrimSpace(stdout); got != "270 updated (priority, acceptance)" {
		t.Errorf("stdout = %q", got)
	}
	assertFileContainsAll(t, path, "priority: P1", "- [x] one")
}

func TestTaskEditAcceptanceInsertsUpdatedField(t *testing.T) {
	root := projectRoot(t)
	path := writeEditableTask(t, root, "270", "No updated field", "",
		"## Acceptance Notes\n\n- [ ] one\n")
	before := mustRead(t, path)
	if strings.Contains(before, "updated:") {
		t.Fatal("fixture unexpectedly has an updated field")
	}

	_, stderr, code := runTaskEdit(t, root, "270", "--check-all")
	if code != 0 {
		t.Fatalf("exit code = %d, stderr = %q", code, stderr)
	}
	after := mustRead(t, path)
	assertContainsAll(t, after, "updated: ", "- [x] one")
	want := strings.Replace(before, "depends_on: -\n---\n", "depends_on: -\nupdated: <stamp>\n---\n", 1)
	want = strings.Replace(want, "- [ ] one", "- [x] one", 1)
	if got, want := normalizeUpdatedValue(after), normalizeUpdatedValue(want); got != want {
		t.Errorf("updated field insertion changed unrelated bytes:\ngot:\n%s\nwant:\n%s", got, want)
	}
}
