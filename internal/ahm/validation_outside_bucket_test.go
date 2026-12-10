package ahm

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// caseInsensitiveFilesystem reports whether dir resolves an upper-cased probe
// name to the same file, so a test can exercise the bucket-identity rule on the
// platforms that have it and skip elsewhere.
func caseInsensitiveFilesystem(t *testing.T, dir string) bool {
	t.Helper()
	probe := filepath.Join(dir, "case-probe")
	writeFile(t, probe, "probe")
	lower, err := os.Stat(probe)
	if err != nil {
		t.Fatal(err)
	}
	upper, err := os.Stat(filepath.Join(dir, "CASE-PROBE"))
	return err == nil && os.SameFile(lower, upper)
}

// TestStatusDoctorAndPrimeReportATaskRecordOutsideTheBuckets covers the
// incident shape: a record nested under tasks/tasks/ in the store is invisible
// to every command, so status and doctor fail validation and prime names it in
// its briefing without exiting nonzero.
func TestStatusDoctorAndPrimeReportATaskRecordOutsideTheBuckets(t *testing.T) {
	setStoreHome(t)
	root := newGitRepo(t)
	writeHomeModeConfig(t, root)
	if _, stderr, code := runCLI(t, "--root", root, "init"); code != 0 {
		t.Fatalf("init: %s", stderr)
	}
	store, err := resolveStore(root)
	if err != nil {
		t.Fatal(err)
	}
	stray := filepath.Join(store.ProjectDir, storeRecordsDirName, storeRecordsDirName, "completed", "001.md")
	writeTaskFile(t, stray, "001", "Stranded task", "Completed", "depends_on: -\n")

	for _, command := range []string{"status", "doctor"} {
		stdout, stderr, code := runCLI(t, "--root", root, "--json", command)
		if code != 1 {
			t.Fatalf("%s code = %d, want 1: stdout=%q stderr=%q", command, code, stdout, stderr)
		}
		assertContainsAll(t, stdout,
			`"code": "task_record_outside_bucket"`,
			`"path": "store:tasks/tasks/completed/001.md"`,
			"move it to store:tasks/completed/001.md and run 'ahm index'",
		)
	}

	// A records-only selection has no checkout and resolves the same store
	// directory, so the finding arrives there too.
	stdout, stderr, code := runCLI(t, "--project", store.Key, "--json", "status")
	if code != 1 {
		t.Fatalf("status --project code = %d, want 1: stdout=%q stderr=%q", code, stdout, stderr)
	}
	assertContainsAll(t, stdout,
		`"code": "task_record_outside_bucket"`,
		`"path": "store:tasks/tasks/completed/001.md"`,
	)

	stdout, stderr, code = runCLI(t, "--root", root, "prime")
	if code != 0 {
		t.Fatalf("prime code = %d, want 0: stdout=%q stderr=%q", code, stdout, stderr)
	}
	assertContainsAll(t, stdout,
		"task_record_outside_bucket",
		"store:tasks/tasks/completed/001.md",
		"ahm index",
	)

	stdout, stderr, code = runCLI(t, "--root", root, "--json", "prime")
	if code != 0 {
		t.Fatalf("prime --json code = %d, want 0: stdout=%q stderr=%q", code, stdout, stderr)
	}
	assertContainsAll(t, stdout,
		`"code": "task_record_outside_bucket"`,
		`"path": "store:tasks/tasks/completed/001.md"`,
	)
}

// TestProjectModeStatusReportsATaskRecordOutsideTheBuckets covers the same
// nesting inside the project's own .ahm state directory.
func TestProjectModeStatusReportsATaskRecordOutsideTheBuckets(t *testing.T) {
	root := projectRoot(t)
	writeTaskFile(t, filepath.Join(root, ".ahm", "tasks", "active", "001.md"), "001", "Real task", "Pending", "depends_on: -\n")
	if _, stderr, code := runCLI(t, "--root", root, "index"); code != 0 {
		t.Fatalf("index: %s", stderr)
	}
	stray := filepath.Join(root, ".ahm", "tasks", "tasks", "completed", "002.md")
	writeTaskFile(t, stray, "002", "Stranded task", "Completed", "depends_on: -\n")
	// The retired state trees and the retired task scaffold README are
	// project-owned now, so record-shaped files there must stay unread and
	// unreported.
	writeTaskFile(t, filepath.Join(root, ".ahm", "research", "inbox", "003.md"), "003", "Retired tree record", "Pending", "depends_on: -\n")
	writeTaskFile(t, filepath.Join(root, ".ahm", "tasks", "README.md"), "README", "Retired scaffold", "Pending", "depends_on: -\n")

	stdout, stderr, code := runCLI(t, "--root", root, "--json", "status")
	if code != 1 {
		t.Fatalf("status code = %d, want 1: stdout=%q stderr=%q", code, stdout, stderr)
	}
	if got := strings.Count(stdout, `"code": "task_record_outside_bucket"`); got != 1 {
		t.Fatalf("task_record_outside_bucket findings = %d, want 1:\n%s", got, stdout)
	}
	assertContainsAll(t, stdout,
		`"code": "task_record_outside_bucket"`,
		`"path": ".ahm/tasks/tasks/completed/002.md"`,
		"move it to .ahm/tasks/completed/002.md and run 'ahm index'",
	)
	assertNotContains(t, stdout, `"path": ".ahm/research/inbox/003.md"`, `"path": ".ahm/tasks/README.md"`)
}

// TestTaskRecordOutsideTheBucketsIgnoresKnownStateAndNonRecords pins the skip
// list and the record-shaped test: only a parseable record whose id matches its
// filename stem is reported. Buckets, generated indexes, store state, the
// managed gitignore, locks, temp files, Markdown notes, and a record-shaped
// file with invalid enum values stay silent.
func TestTaskRecordOutsideTheBucketsIgnoresKnownStateAndNonRecords(t *testing.T) {
	setStoreHome(t)
	root := newGitRepo(t)
	initHomeProject(t, root)
	store, err := resolveStore(root)
	if err != nil {
		t.Fatal(err)
	}
	owned := store.ProjectDir
	for _, present := range []string{
		filepath.Join(owned, "tasks", "index.md"),
		filepath.Join(owned, "project.json"),
		filepath.Join(owned, ".gitignore"),
	} {
		if _, err := os.Stat(present); err != nil {
			t.Fatalf("expected init to create %s: %v", present, err)
		}
	}

	writeFile(t, filepath.Join(owned, "tasks", "notes.md"), "# Notes\n\nA note, not a task record.\n")
	writeFile(t, filepath.Join(owned, "tasks", "tasks", "notes.md"), "# Nested notes\n\nNot a task record.\n")
	writeFile(t, filepath.Join(owned, "tasks", "tasks", "notes-with-id.md"), `---
id: 777
title: Note with a mismatched id
status: Pending
priority: P2
effort: S
labels: -
depends_on: -
---
# Note with a mismatched id
`)
	// A matching id is not enough: the record must parse, including its enum
	// values, before it counts as a stranded record.
	writeFile(t, filepath.Join(owned, "tasks", "tasks", "invalid-enum.md"), `---
id: invalid-enum
title: Invalid enum
status: completed
priority: P2
effort: S
labels: -
depends_on: -
---
# Invalid enum
`)
	writeFile(t, filepath.Join(owned, "tasks", "index.md.tmp"), "---\nid: 778\n---\n")
	writeTaskFile(t, filepath.Join(owned, ".lock", "workflow-records", "001.md"), "001", "Locked task", "Pending", "depends_on: -\n")

	// A symlinked record is not followed: its content lives outside the owned
	// root, and validation must not read there.
	outside := filepath.Join(t.TempDir(), "outside.md")
	writeTaskFile(t, outside, "linked", "Outside record", "Pending", "depends_on: -\n")
	symlinked := false
	if err := os.Symlink(outside, filepath.Join(owned, "tasks", "tasks", "linked.md")); err == nil {
		symlinked = true
	}

	// The one real finding sits three directories below the owned root, which
	// is the nesting the walk must descend through.
	writeTaskFile(t, filepath.Join(owned, "tasks", "tasks", "completed", "002.md"), "002", "Stranded task", "Completed", "depends_on: -\n")

	stdout, stderr, code := runCLI(t, "--root", root, "--json", "status")
	if code != 1 {
		t.Fatalf("status code = %d, want 1: stdout=%q stderr=%q", code, stdout, stderr)
	}
	if got := strings.Count(stdout, `"code": "task_record_outside_bucket"`); got != 1 {
		t.Fatalf("task_record_outside_bucket findings = %d, want 1:\n%s", got, stdout)
	}
	assertContainsAll(t, stdout, `"path": "store:tasks/tasks/completed/002.md"`)
	notFindings := []string{
		`"path": "store:tasks/active/001.md"`,
		`"path": "store:project.json"`,
		`"path": "store:.gitignore"`,
		`"path": "store:tasks/notes.md"`,
		`"path": "store:tasks/tasks/notes.md"`,
		`"path": "store:tasks/tasks/notes-with-id.md"`,
		`"path": "store:tasks/tasks/invalid-enum.md"`,
		`"path": "store:tasks/index.md"`,
		`"path": "store:tasks/index.md.tmp"`,
		`"path": "store:.lock/workflow-records/001.md"`,
	}
	if symlinked {
		notFindings = append(notFindings, `"path": "store:tasks/tasks/linked.md"`)
	}
	for _, notFinding := range notFindings {
		if strings.Contains(stdout, notFinding) {
			t.Errorf("unexpected finding path %s:\n%s", notFinding, stdout)
		}
	}
}

// TestTaskRecordOutsideTheBucketsReportsAFileUnderTheRecordsRoot covers the
// two shallower shapes: a record directly inside tasks/ and one directly inside
// the owned state directory.
func TestTaskRecordOutsideTheBucketsReportsAFileUnderTheRecordsRoot(t *testing.T) {
	setStoreHome(t)
	root := newGitRepo(t)
	initHomeProject(t, root)
	store, err := resolveStore(root)
	if err != nil {
		t.Fatal(err)
	}
	writeTaskFile(t, filepath.Join(store.ProjectDir, "tasks", "003.md"), "003", "Root record", "Pending", "depends_on: -\n")
	writeTaskFile(t, filepath.Join(store.ProjectDir, "004.md"), "004", "Owned root record", "Completed", "depends_on: -\n")

	stdout, stderr, code := runCLI(t, "--root", root, "--json", "status")
	if code != 1 {
		t.Fatalf("status code = %d, want 1: stdout=%q stderr=%q", code, stdout, stderr)
	}
	if got := strings.Count(stdout, `"code": "task_record_outside_bucket"`); got != 2 {
		t.Fatalf("task_record_outside_bucket findings = %d, want 2:\n%s", got, stdout)
	}
	assertContainsAll(t, stdout,
		`"path": "store:tasks/003.md"`,
		"move it to store:tasks/active/003.md",
		`"path": "store:004.md"`,
		"move it to store:tasks/completed/004.md",
	)
}

// TestTaskRecordOutsideTheBucketsReportsNestedUnderABucket covers a record in
// a subdirectory of a real bucket: the direct child is read by the task scan,
// but a nested record is not.
func TestTaskRecordOutsideTheBucketsReportsNestedUnderABucket(t *testing.T) {
	setStoreHome(t)
	root := newGitRepo(t)
	initHomeProject(t, root)
	store, err := resolveStore(root)
	if err != nil {
		t.Fatal(err)
	}
	stray := filepath.Join(store.ProjectDir, "tasks", "active", "nested", "002.md")
	writeTaskFile(t, stray, "002", "Nested task", "Pending", "depends_on: -\n")

	stdout, stderr, code := runCLI(t, "--root", root, "--json", "status")
	if code != 1 {
		t.Fatalf("status code = %d, want 1: stdout=%q stderr=%q", code, stdout, stderr)
	}
	if got := strings.Count(stdout, `"code": "task_record_outside_bucket"`); got != 1 {
		t.Fatalf("task_record_outside_bucket findings = %d, want 1:\n%s", got, stdout)
	}
	assertContainsAll(t, stdout,
		`"path": "store:tasks/active/nested/002.md"`,
		"move it to store:tasks/active/002.md and run 'ahm index'",
	)
}

// TestTaskRecordOutsideTheBucketsIgnoresCaseRenamedBuckets covers a
// case-insensitive filesystem, where tasks/Active is the same directory the
// task scan reads through tasks/active. The walk must identify the bucket by
// filesystem identity rather than spelling.
func TestTaskRecordOutsideTheBucketsIgnoresCaseRenamedBuckets(t *testing.T) {
	setStoreHome(t)
	root := newGitRepo(t)
	initHomeProject(t, root)
	store, err := resolveStore(root)
	if err != nil {
		t.Fatal(err)
	}
	if !caseInsensitiveFilesystem(t, store.ProjectDir) {
		t.Skip("filesystem is case-sensitive")
	}

	renameKeepingCase(t, filepath.Join(store.ProjectDir, "tasks", "active"), filepath.Join(store.ProjectDir, "tasks", "Active"))
	stdout, stderr, code := runCLI(t, "--root", root, "--json", "status")
	if code != 0 {
		t.Fatalf("status code = %d, want 0: stdout=%q stderr=%q", code, stdout, stderr)
	}
	assertNotContains(t, stdout, "task_record_outside_bucket")

	renameKeepingCase(t, filepath.Join(store.ProjectDir, "tasks"), filepath.Join(store.ProjectDir, "Tasks"))
	stdout, stderr, code = runCLI(t, "--root", root, "--json", "status")
	if code != 0 {
		t.Fatalf("status after renaming tasks code = %d, want 0: stdout=%q stderr=%q", code, stdout, stderr)
	}
	assertNotContains(t, stdout, "task_record_outside_bucket")
}

// renameKeepingCase renames from to to through a temporary name. A
// case-only rename is not portable as a single call on a case-insensitive
// filesystem.
func renameKeepingCase(t *testing.T, from string, to string) {
	t.Helper()
	temporary := from + "-case-rename"
	if err := os.Rename(from, temporary); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(temporary, to); err != nil {
		t.Fatal(err)
	}
}

// TestTaskRecordOutsideTheBucketsReportsUnreadableSubdirectoryOnce proves an
// unreadable directory under a bucket produces one error-tier finding, and that
// walking past it still finds a record elsewhere in the owned root.
func TestTaskRecordOutsideTheBucketsReportsUnreadableSubdirectoryOnce(t *testing.T) {
	setStoreHome(t)
	root := newGitRepo(t)
	initHomeProject(t, root)
	store, err := resolveStore(root)
	if err != nil {
		t.Fatal(err)
	}
	locked := filepath.Join(store.ProjectDir, "tasks", "active", "locked")
	if err := os.MkdirAll(locked, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	if _, err := os.ReadDir(locked); err == nil {
		t.Skip("directory permissions do not deny reads on this platform")
	}

	// The unreadable directory alone must fail validation: the finding is
	// error-tier, not a warning that a stray record happens to make fatal.
	stdout, stderr, code := runCLI(t, "--root", root, "--json", "status")
	if code != 1 {
		t.Fatalf("status code = %d, want 1: stdout=%q stderr=%q", code, stdout, stderr)
	}
	if got := strings.Count(stdout, `"code": "task_dir_unreadable"`); got != 1 {
		t.Fatalf("task_dir_unreadable findings = %d, want 1:\n%s", got, stdout)
	}
	assertContainsAll(t, stdout, `"path": "store:tasks/active/locked"`)
	assertNotContains(t, stdout, "task_record_outside_bucket")

	// A record elsewhere in a bucket subdirectory is still found after the
	// unreadable directory, so the walk did not abort.
	writeTaskFile(t, filepath.Join(store.ProjectDir, "tasks", "active", "nested", "002.md"), "002", "Nested task", "Pending", "depends_on: -\n")
	stdout, stderr, code = runCLI(t, "--root", root, "--json", "status")
	if code != 1 {
		t.Fatalf("status code = %d, want 1: stdout=%q stderr=%q", code, stdout, stderr)
	}
	if got := strings.Count(stdout, `"code": "task_dir_unreadable"`); got != 1 {
		t.Fatalf("task_dir_unreadable findings = %d, want 1:\n%s", got, stdout)
	}
	if got := strings.Count(stdout, `"code": "task_record_outside_bucket"`); got != 1 {
		t.Fatalf("task_record_outside_bucket findings = %d, want 1 after the unreadable directory:\n%s", got, stdout)
	}
	assertContainsAll(t, stdout,
		`"path": "store:tasks/active/locked"`,
		`"path": "store:tasks/active/nested/002.md"`,
	)
}
