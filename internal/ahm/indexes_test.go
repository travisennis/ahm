package ahm

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestEscapeCell(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"plain text", "hello", "hello"},
		{"pipe", "a|b", "a\\|b"},
		{"newline", "a\nb", "a b"},
		{"backtick", "a`b", "a\\`b"},
		{"angle brackets", "a<b>c", "a&lt;b&gt;c"},
		{"square brackets", "a[b]c", "a\\[b\\]c"},
		{"bare backslash", `a\b`, `a\\b`},
		{"backslash before pipe", `a\|b`, `a\\\|b`},
		{"backslash before backtick", "a\\" + "`" + "b", `a\\\` + "`" + `b`},
		{"all special chars", "a|b\nc`d<e>[f]g", "a\\|b c\\`d&lt;e&gt;\\[f\\]g"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := escapeCell(tt.input); got != tt.want {
				t.Errorf("escapeCell(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestIndexDryRunLeavesStaleTempsAlone(t *testing.T) {
	root := t.TempDir()
	cli := func(args ...string) (string, string, int) {
		return runCLI(t, append([]string{"--root", root}, args...)...)
	}

	setupAhmRepo(t, root)

	stalePath := filepath.Join(root, ".ahm", "stale-record.md.tmp")
	if err := os.WriteFile(stalePath, []byte("stale"), 0o644); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-2 * cleanupStaleTempMaxAge)
	if err := os.Chtimes(stalePath, past, past); err != nil {
		t.Fatal(err)
	}

	// --dry-run previews only; it must not remove the stale .tmp file or
	// touch anything else in the tree.
	before := snapshotTree(t, root)
	stdout, stderr, code := cli("--dry-run", "index")
	if code != 0 {
		t.Errorf("dry-run index exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
	}
	assertTreeUnchanged(t, root, before)
	if _, err := os.Stat(stalePath); err != nil {
		t.Errorf("dry-run index removed the stale .tmp file: %v", err)
	}

	// A real index run still cleans it up.
	stdout, stderr, code = cli("index")
	if code != 0 {
		t.Errorf("index exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
	}
	if _, err := os.Stat(stalePath); !os.IsNotExist(err) {
		t.Errorf("index did not remove the stale .tmp file, stat err = %v", err)
	}
}

func TestIndexWarnsWhenStaleTempRemovalFails(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("read-only directory permissions do not block file removal on Windows")
	}
	if os.Geteuid() == 0 {
		t.Skip("test relies on filesystem permissions; root bypasses them")
	}
	root := t.TempDir()
	setupAhmRepo(t, root)

	// A .tmp file inside a read-only directory cannot be removed on Unix:
	// removal requires write permission on the parent directory.
	lockedDir := filepath.Join(root, ".ahm", "locked")
	if err := os.MkdirAll(lockedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	stuck := filepath.Join(lockedDir, "stuck.md.tmp")
	if err := os.WriteFile(stuck, []byte("stuck"), 0o644); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-2 * cleanupStaleTempMaxAge)
	if err := os.Chtimes(stuck, past, past); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(lockedDir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(lockedDir, 0o755) })

	// Cleanup failure is best-effort: the command still regenerates indexes
	// and exits 0, reporting the failure as a warning.
	stdout, stderr, code := runCLI(t, "--root", root, "index")
	if code != 0 {
		t.Errorf("index exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
	}
	if !strings.Contains(stderr, "warning:") || !strings.Contains(stderr, "could not remove") {
		t.Errorf("index should warn about the unremovable stale .tmp, stderr = %q", stderr)
	}
	if _, err := os.Stat(filepath.Join(root, ".ahm", "tasks", "index.md")); err != nil {
		t.Errorf("index did not regenerate indexes after a cleanup failure: %v", err)
	}
}

func TestRenderRootIndexGolden(t *testing.T) {
	index := renderRootIndex([]Task{
		{ID: "001", Title: "Done", Status: "Completed", Priority: "P1", Effort: "S", Labels: "type:task", Bucket: "completed"},
		{ID: "002", Title: "Ready | Escape", Status: "Pending", Priority: "P0", Effort: "S", Labels: "type:task", Bucket: "active", DependsOn: []string{"001"}},
		{ID: "003", Title: "Blocked", Status: "Pending", Priority: "P2", Effort: "M", Labels: "type:task", Bucket: "active", DependsOn: []string{"004"}},
		{ID: "004", Title: "Open Needs Triage", Status: "Open", Priority: "P3", Effort: "L", Labels: "type:task", Bucket: "active"},
		{ID: "005", Title: "Escaped `<angle>` test", Status: "Pending", Priority: "P2", Effort: "S", Labels: "type:task", Bucket: "active"},
		{ID: "006", Title: "Mixed " + `\ \| \` + "`" + " chars", Status: "Pending", Priority: "P2", Effort: "S", Labels: "type:task", Bucket: "active"},
	})
	// Title 006 holds a bare backslash, a backslash before a pipe, and a
	// backslash before a backtick. Its escaped form must stay one well-formed
	// cell: a literal backslash, then an escaped pipe, then an escaped backtick.
	escapedTitle := "Mixed " + `\\ \\\| \\\` + "`" + " chars"
	assertContainsAll(t, index,
		"# Task Index",
		"- Open: 1",
		"- Pending: 4",
		"- Completed: 1",
		"1. [002](active/002.md) - Ready \\| Escape (P0, S; type:task)",
		"2. [005](active/005.md) - Escaped \\`&lt;angle&gt;\\` test (P2, S; type:task)",
		"3. [006](active/006.md) - "+escapedTitle+" (P2, S; type:task)",
		"| [003](active/003.md) | Blocked | Pending | P2 | M | type:task | 004 |",
		"| [004](active/004.md) | Open Needs Triage | Open | P3 | L | type:task | - |",
		"| [002](active/002.md) | Ready \\| Escape | Pending | P0 | S | type:task | 001 |",
		"| [001](completed/001.md) | Done | Completed | P1 | S | type:task | - |",
		"| [005](active/005.md) | Escaped \\`&lt;angle&gt;\\` test | Pending | P2 | S | type:task | - |",
		"| [006](active/006.md) | "+escapedTitle+" | Pending | P2 | S | type:task | - |",
	)
}

func TestRenderBucketIndexGolden(t *testing.T) {
	tasks := []Task{
		{ID: "001", Title: "Active", Status: "Pending", Priority: "P1", Effort: "S", Labels: "type:task", Bucket: "active"},
		{ID: "002", Title: "Done", Status: "Completed", Priority: "P2", Effort: "M", Labels: "type:task", Bucket: "completed"},
	}

	assertContainsAll(t, renderBucketIndex(tasks, "active"),
		"# Active Tasks",
		"| [001](001.md) | Active | Pending | P1 | S | type:task | - |",
	)
	assertContainsAll(t, renderBucketIndex(tasks, "completed"),
		"# Completed Tasks",
		"| [002](002.md) | Done | Completed | P2 | M | type:task | - |",
	)
	assertContainsAll(t, renderBucketIndex(tasks, "cancelled"),
		"# Cancelled Tasks",
		"None.",
	)
}

// TestMainIndexSkipsRetiredRecordFamilies pins acceptance criterion one of task
// 264b: the research and ExecPlan trees are no longer ahm-managed, so `ahm
// index` regenerates only the task and ADR indexes and leaves whatever sits in
// the retired trees untouched.
func TestMainIndexSkipsRetiredRecordFamilies(t *testing.T) {
	root := t.TempDir()
	setupAhmRepo(t, root)
	writeFile(t, filepath.Join(root, ".ahm", "research", "investigations", "cli-indexes.md"), "# CLI Indexes\n\nFindings.\n")
	writeFile(t, filepath.Join(root, ".ahm", "exec-plans", "active", "generate-indexes.md"), "# Generate Indexes\n\nPlan.\n")
	writeADRFile(t, root, "009-madr-adr-management.md", "---\nstatus: accepted\ndate: 2026-06-14\n---\n# MADR ADR Management\n\nBody.\n")
	stale := []string{
		filepath.Join(root, ".ahm", "research", "index.md"),
		filepath.Join(root, ".ahm", "exec-plans", "active", "index.md"),
	}
	for _, path := range stale {
		writeFile(t, path, "stale\n")
	}

	stdout, stderr, code := runCLI(t, "--root", root, "index")
	if code != 0 {
		t.Errorf("index exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
	}
	assertFileContainsAll(t, filepath.Join(root, "docs", "adr", "index.md"),
		"# ADR Index",
		"| [ADR-009](009-madr-adr-management.md) | MADR ADR Management | accepted | 2026-06-14 |",
	)
	for _, path := range stale {
		data, err := os.ReadFile(path) // #nosec G304 -- path built from t.TempDir
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != "stale\n" {
			t.Errorf("retired index %s was rewritten: %q", path, string(data))
		}
	}
}

func TestRenderADRIndexGolden(t *testing.T) {
	index := renderADRIndex([]ADR{
		{ID: "001", Slug: "legacy-decision", Title: "Legacy | Decision", Status: "Accepted", Date: "2026-06-01", Kind: adrKindLegacy},
		{ID: "002", Slug: "madr-decision", Title: "MADR `<Decision>`", Status: "accepted", Date: "2026-06-02", Kind: adrKindMADR},
		{ID: "003", Slug: "bad-decision", Kind: adrKindMalformed},
	})
	assertContainsAll(t, index,
		"# ADR Index",
		"This file is generated by `ahm index`. Do not edit it by hand.",
		"| ADR | Title | Status | Date |",
		"| [ADR-001](001-legacy-decision.md) | Legacy \\| Decision | Accepted | 2026-06-01 |",
		"| [ADR-002](002-madr-decision.md) | MADR \\`&lt;Decision&gt;\\` | accepted | 2026-06-02 |",
	)
	assertNotContains(t, index, "003-bad-decision")
}

// TestIndexSkipsADRIndexWithoutADRRecords pins the ADR index to the presence of
// at least one ADR record: a project that has none keeps no empty generated
// table, and creating the first ADR brings the index into being.
func TestIndexSkipsADRIndexWithoutADRRecords(t *testing.T) {
	root := t.TempDir()
	setupAhmRepo(t, root)

	stdout, stderr, code := runCLI(t, "--root", root, "index")
	if code != 0 {
		t.Fatalf("index exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
	}
	adrIndex := filepath.Join(root, "docs", "adr", "index.md")
	if _, err := os.Stat(adrIndex); !os.IsNotExist(err) {
		t.Fatalf("index created docs/adr/index.md without any ADRs: err = %v", err)
	}

	writeADRFile(t, root, "001-first-decision.md", "---\nstatus: accepted\ndate: 2026-09-01\n---\n# First Decision\n\nBody.\n")
	stdout, stderr, code = runCLI(t, "--root", root, "index")
	if code != 0 {
		t.Fatalf("index exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
	}
	assertFileContainsAll(t, adrIndex,
		"# ADR Index",
		"| [ADR-001](001-first-decision.md) | First Decision | accepted | 2026-09-01 |",
	)

	// Removing the last ADR leaves the generated index untouched, and no index
	// finding points at it afterward.
	before := mustRead(t, adrIndex)
	if err := os.Remove(filepath.Join(root, "docs", "adr", "001-first-decision.md")); err != nil {
		t.Fatal(err)
	}
	for _, command := range []string{"index", "init", "prime"} {
		stdout, stderr, code = runCLI(t, "--root", root, command)
		if code != 0 {
			t.Fatalf("%s exit code = %d, stdout = %s, stderr = %s", command, code, stdout, stderr)
		}
		if got := mustRead(t, adrIndex); got != before {
			t.Errorf("%s rewrote the leftover ADR index after the last ADR was removed:\n%s", command, got)
		}
	}
	report, _ := validateWorkflowScopedForPaths(root, []string{CheckScopeWorkflow}, workflowPathsFor(root))
	for _, finding := range append(append([]validationFinding{}, report.Errors...), report.Warnings...) {
		if strings.HasPrefix(finding.Code, "generated_index_") {
			t.Errorf("leftover ADR index produced %s: %#v", finding.Code, finding)
		}
	}
}

func TestIndexWritesForReturnsADRCollectionFailures(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "docs", "adr"), "not a directory\n")

	_, err := indexWritesForPaths(root, nil, workflowPathsFor(root), nil)
	if err == nil {
		t.Error("expected ADR collection failure")
	}
	if !strings.Contains(err.Error(), "docs/adr") {
		t.Errorf("expected ADR path in error, got %v", err)
	}
}

func TestIndexWritesForReturnsPartialADRParseErrors(t *testing.T) {
	root := t.TempDir()
	setupAhmRepo(t, root)

	// Write one valid ADR.
	writeADRFile(t, root, "001-valid.md", "---\nstatus: accepted\ndate: 2026-07-01\n---\n# Valid ADR\n\nBody.\n")

	// Write a malformed ADR with a block scalar in front matter.
	writeADRFile(t, root, "002-bad.md", "---\nkey: >\n---\n# Bad\n")

	writes, err := indexWritesForPaths(root, nil, workflowPathsFor(root), nil)
	if err == nil {
		t.Error("expected partial ADR parse error")
	}
	if writes == nil {
		t.Fatal("expected usable writes despite partial parse error")
	}
	if !strings.Contains(err.Error(), "002-bad.md") {
		t.Errorf("expected malformed file reference in error, got %v", err)
	}
	if !strings.Contains(err.Error(), "some ADR files could not be parsed and were skipped") {
		t.Errorf("expected partial parse message in error, got %v", err)
	}

	// Verify the ADR index was still generated.
	adrIndex, ok := writes[filepath.Join(root, "docs", "adr", "index.md")]
	if !ok {
		t.Fatal("expected ADR index in writes")
	}
	if !strings.Contains(adrIndex, "ADR-001") {
		t.Errorf("expected valid ADR in generated index, got:\n%s", adrIndex)
	}
	if strings.Contains(adrIndex, "002-bad") {
		t.Errorf("expected malformed ADR to be excluded from index, got:\n%s", adrIndex)
	}
}

func TestIndexDryRunReportsOnlyStaleIndexes(t *testing.T) {
	root := t.TempDir()
	cli := func(args ...string) (string, string, int) {
		return runCLI(t, append([]string{"--root", root}, args...)...)
	}

	// Install the ahm workflow scaffold.
	setupAhmRepo(t, root)

	// Create an ADR so the ADR index is one of the generated indexes.
	writeADRFile(t, root, "001-test-decision.md", "---\nstatus: accepted\ndate: 2026-09-01\n---\n# Test Decision\n\nBody.\n")

	// Create a task so indexes are non-trivial.
	stdout, stderr, code := cli("task", "create", "Test Task", "--priority", "P1", "--effort", "S")
	if code != 0 {
		t.Errorf("task create exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
	}

	// Run index so all generated indexes are fresh.
	stdout, stderr, code = cli("index")
	if code != 0 {
		t.Errorf("index exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
	}

	// Case 1: Dry-run after fresh index should produce no output.
	stdout, stderr, code = cli("--dry-run", "index")
	if code != 0 {
		t.Errorf("dry-run index exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
	}
	if stdout != "" {
		t.Errorf("dry-run index after fresh index should be empty, got:\n%s", stdout)
	}

	// Case 2: Stale a generated index and verify dry-run reports it.
	cancelledIndex := filepath.Join(root, ".ahm", "tasks", "cancelled", "index.md")
	if err := os.WriteFile(cancelledIndex, []byte("stale content\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stdout, stderr, code = cli("--dry-run", "index")
	if code != 0 {
		t.Errorf("dry-run index exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
	}
	if !strings.Contains(stdout, ".ahm/tasks/cancelled/index.md") {
		t.Errorf("dry-run index should report stale cancelled task index, got:\n%s", stdout)
	}

	// Case 3: Remove a generated index and verify dry-run reports it.
	if err := os.Remove(cancelledIndex); err != nil {
		t.Fatal(err)
	}
	stdout, stderr, code = cli("--dry-run", "index")
	if code != 0 {
		t.Errorf("dry-run index exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
	}
	if !strings.Contains(stdout, ".ahm/tasks/cancelled/index.md") {
		t.Errorf("dry-run index should report missing cancelled task index, got:\n%s", stdout)
	}

	// Case 4: Stale the ADR index and verify dry-run reports only when stale.
	stdout, stderr, code = cli("index")
	if code != 0 {
		t.Errorf("index exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
	}
	adrIndex := filepath.Join(root, "docs", "adr", "index.md")
	if err := os.WriteFile(adrIndex, []byte("stale adr index\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stdout, stderr, code = cli("--dry-run", "index")
	if code != 0 {
		t.Errorf("dry-run index exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
	}
	if !strings.Contains(stdout, "docs/adr/index.md") {
		t.Errorf("dry-run index should report stale docs/adr/index.md, got:\n%s", stdout)
	}

	// Case 5: After re-running index, dry-run should be clean again.
	stdout, stderr, code = cli("index")
	if code != 0 {
		t.Errorf("index exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
	}
	stdout, stderr, code = cli("--dry-run", "index")
	if code != 0 {
		t.Errorf("dry-run index exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
	}
	if stdout != "" {
		t.Errorf("dry-run index after re-index should be empty, got:\n%s", stdout)
	}
}

func TestIndexSkipsUnchangedFiles(t *testing.T) {
	root := t.TempDir()
	cli := func(args ...string) (string, string, int) {
		return runCLI(t, append([]string{"--root", root}, args...)...)
	}

	// Install the ahm workflow scaffold and an ADR, so the ADR index is one of
	// the generated indexes whose mtime this test watches.
	setupAhmRepo(t, root)
	writeADRFile(t, root, "001-test-decision.md", "---\nstatus: accepted\ndate: 2026-09-01\n---\n# Test Decision\n\nBody.\n")
	stdout, stderr, code := cli("task", "create", "Test Task", "--priority", "P1", "--effort", "S")
	if code != 0 {
		t.Errorf("task create exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
	}

	// Run index first so files exist with baselines.
	stdout, stderr, code = cli("index")
	if code != 0 {
		t.Errorf("first index exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
	}

	// Collect mtimes of all generated indexes.
	type fileInfo struct {
		path  string
		mtime time.Time
	}
	targets := []string{
		filepath.Join(root, ".ahm", "tasks", "index.md"),
		filepath.Join(root, ".ahm", "tasks", "active", "index.md"),
		filepath.Join(root, ".ahm", "tasks", "completed", "index.md"),
		filepath.Join(root, ".ahm", "tasks", "cancelled", "index.md"),
		filepath.Join(root, "docs", "adr", "index.md"),
	}
	var before []fileInfo
	for _, p := range targets {
		fi, err := os.Stat(p)
		if err != nil {
			t.Errorf("stat %s: %v", p, err)
		}
		before = append(before, fileInfo{path: p, mtime: fi.ModTime()})
	}

	// Run index again with no changes.
	stdout, stderr, code = cli("index")
	if code != 0 {
		t.Errorf("second index exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
	}

	// Verify all mtimes are unchanged.
	for _, b := range before {
		fi, err := os.Stat(b.path)
		if err != nil {
			t.Errorf("stat %s: %v", b.path, err)
		}
		if !fi.ModTime().Equal(b.mtime) {
			t.Errorf("mtime changed for %s: before=%v after=%v", b.path, b.mtime, fi.ModTime())
		}
	}
}

func TestIndexWithMalformedADRPrintsWarning(t *testing.T) {
	root := t.TempDir()
	cli := func(args ...string) (string, string, int) {
		return runCLI(t, append([]string{"--root", root}, args...)...)
	}

	// Install the ahm workflow scaffold; writeADRFile creates docs/adr/ below.
	setupAhmRepo(t, root)

	// Write a valid ADR.
	writeADRFile(t, root, "001-valid.md", "---\nstatus: accepted\ndate: 2026-07-01\n---\n# Valid ADR\n\nBody.\n")

	// Write a malformed ADR with a block scalar in front matter.
	writeADRFile(t, root, "002-bad.md", "---\nkey: >\n---\n# Bad\n")

	// Run index — should print warning on stderr and exit 0.
	_, stderr, code := cli("index")
	if code != 0 {
		t.Errorf("index with malformed ADR should exit 0, got code %d; stderr=%s", code, stderr)
	}
	if !strings.Contains(stderr, "warning: some ADR files could not be parsed and were skipped") {
		t.Errorf("expected warning on stderr, got:\n%s", stderr)
	}
	if !strings.Contains(stderr, "002-bad.md") {
		t.Errorf("expected malformed file reference in stderr, got:\n%s", stderr)
	}

	// The valid ADR should still appear in generated index.
	adrIndex := filepath.Join(root, "docs", "adr", "index.md")
	assertFileContainsAll(t, adrIndex, "ADR-001", "Valid ADR")
	assertNotContains(t, mustRead(t, adrIndex), "002-bad")
}

func TestIndexWithMalformedTaskPrintsWarning(t *testing.T) {
	root := t.TempDir()
	cli := func(args ...string) (string, string, int) {
		return runCLI(t, append([]string{"--root", root}, args...)...)
	}

	// Install the ahm workflow scaffold.
	setupAhmRepo(t, root)

	// Create a valid task so there's at least one parsed task.
	stdout, stderr, code := cli("task", "create", "Valid Task")
	if code != 0 {
		t.Errorf("task create exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
	}

	// Write a malformed task file in active/. Use invalid front matter key
	// to trigger a parse error.
	malformed := filepath.Join(root, ".ahm", "tasks", "active", "bad.md")
	if err := os.WriteFile(malformed, []byte("---\ninvalid : key\n---\n# Bad\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Run index — should print warning on stderr and exit 0.
	_, stderr, code = cli("index")
	if code != 0 {
		t.Errorf("index with malformed task should exit 0, got code %d; stderr=%s", code, stderr)
	}
	if !strings.Contains(stderr, "warning: some task files could not be parsed and were skipped") {
		t.Errorf("expected warning on stderr, got:\n%s", stderr)
	}
	if !strings.Contains(stderr, "bad.md") {
		t.Errorf("expected malformed file reference in stderr, got:\n%s", stderr)
	}

	// The valid task should still appear in generated indexes.
	indexPath := filepath.Join(root, ".ahm", "tasks", "index.md")
	assertFileContainsAll(t, indexPath, "Valid Task")
}

func TestIndexWithUnreadableTaskDirAborts(t *testing.T) {
	root := t.TempDir()
	cli := func(args ...string) (string, string, int) {
		return runCLI(t, append([]string{"--root", root}, args...)...)
	}

	// Install the ahm workflow scaffold.
	setupAhmRepo(t, root)

	// Create an initial generated index so we can check it survives.
	if _, _, code := cli("index"); code != 0 {
		t.Errorf("index exit code = %d", code)
	}

	// Replace one of the task directories with a regular file so
	// os.ReadDir fails with a non-ErrNotExist error.
	activeDir := filepath.Join(root, ".ahm", "tasks", "active")
	if err := os.RemoveAll(activeDir); err != nil {
		t.Error(err)
	}
	if err := os.WriteFile(activeDir, []byte("not a directory\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Run index — should fail because tasks cannot be collected at all.
	stdout, stderr, code := cli("index")
	if code == 0 {
		t.Errorf("index with unreadable task dir should exit non-zero, got stdout=%s, stderr=%s", stdout, stderr)
	}
	if stderr == "" {
		t.Error("expected error on stderr")
	}

	// Generated indexes from init should still exist — failure does not wipe them.
	indexPath := filepath.Join(root, ".ahm", "tasks", "index.md")
	if _, err := os.Stat(indexPath); err != nil {
		t.Errorf("generated index should be preserved after aborted index: %v", err)
	}
}
