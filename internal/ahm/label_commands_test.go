package ahm

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func writeLabelCatalogForTest(t *testing.T, root string, labels ...labelDefinition) {
	t.Helper()
	data, err := json.MarshalIndent(labelCatalog{Version: 1, Labels: labels}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, labelCatalogRelPath), string(data)+"\n")
}

// writeLabelRenameTask writes a task record with every field validation needs,
// so a rename test can assert on stderr without missing-field noise.
func writeLabelRenameTask(t *testing.T, path string, id string, title string, status string, priority string, labels string, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	content := "---\n" +
		"id: " + id + "\n" +
		"title: " + title + "\n" +
		"status: " + status + "\n" +
		"priority: " + priority + "\n" +
		"effort: S\n" +
		"labels: " + labels + "\n" +
		"depends_on: -\n" +
		"---\n" +
		"# " + title + "\n\n" +
		body + "\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func labelNames(cat labelCatalog) []string {
	names := make([]string, 0, len(cat.Labels))
	for _, definition := range cat.Labels {
		names = append(names, definition.Name)
	}
	return names
}

func TestLabelInitCreatesCatalogFromUsageAndDefaults(t *testing.T) {
	root := projectRoot(t)
	active := filepath.Join(root, ".ahm", "tasks", "active")
	first := filepath.Join(active, "001.md")
	second := filepath.Join(active, "002.md")
	writeTaskFileWithBody(t, first, "001", "CLI task", "Open", "P2", "type:task, area:cli", "## Summary\n\nCLI work.")
	writeTaskFileWithBody(t, second, "002", "Another CLI task", "Pending", "P2", "area:cli, type:task", "## Summary\n\nMore CLI work.")
	beforeFirst := mustRead(t, first)
	beforeSecond := mustRead(t, second)

	stdout, stderr, code := runCLI(t, "--root", root, "label", "init")
	if code != 0 {
		t.Fatalf("label init code = %d, stderr = %q", code, stderr)
	}
	if stderr != "" {
		t.Errorf("label init stderr = %q, want empty", stderr)
	}
	wantOutput := "created .ahm/labels.json\n" +
		"  add area:cli\n" +
		"  add area:unknown\n" +
		"  add type:task\n" +
		"total: 3\n"
	if stdout != wantOutput {
		t.Errorf("label init output = %q, want %q", stdout, wantOutput)
	}

	cat, present, err := readLabelCatalog(workflowPathsFor(root))
	if err != nil {
		t.Fatalf("readLabelCatalog: %v", err)
	}
	if !present {
		t.Fatal("label init did not create the catalog")
	}
	if got, want := labelNames(cat), []string{"area:cli", "area:unknown", "type:task"}; !slices.Equal(got, want) {
		t.Errorf("catalog labels = %v, want %v", got, want)
	}
	if got := mustRead(t, first); got != beforeFirst {
		t.Errorf("label init rewrote %s", first)
	}
	if got := mustRead(t, second); got != beforeSecond {
		t.Errorf("label init rewrote %s", second)
	}
	if _, err := os.Stat(filepath.Join(root, ".ahm", "tasks", "index.md")); !os.IsNotExist(err) {
		t.Errorf("label init created a task index, stat error = %v", err)
	}
}

func TestLabelInitPreservesExistingCatalogAndIsIdempotent(t *testing.T) {
	root := projectRoot(t)
	taskPath := filepath.Join(root, ".ahm", "tasks", "active", "001.md")
	writeTaskFileWithBody(t, taskPath, "001", "CLI task", "Open", "P2", "area:cli, area:new, type:task", "## Summary\n\nCLI work.")
	catalogPath := filepath.Join(root, ".ahm", "labels.json")
	writeFile(t, catalogPath, `{
  "version": 1,
  "labels": [
    {"name": "zeta", "description": "keep zeta"},
    {"name": "area:cli", "description": "Command-line work."}
  ]
}
`)

	stdout, stderr, code := runCLI(t, "--root", root, "label", "init")
	if code != 0 {
		t.Fatalf("label init code = %d, stderr = %q", code, stderr)
	}
	wantOutput := "updated .ahm/labels.json\n" +
		"  add area:new\n" +
		"  add area:unknown\n" +
		"  add type:task\n" +
		"total: 5\n"
	if stdout != wantOutput {
		t.Errorf("label init output = %q, want %q", stdout, wantOutput)
	}

	cat, _, err := readLabelCatalog(workflowPathsFor(root))
	if err != nil {
		t.Fatalf("readLabelCatalog: %v", err)
	}
	wantLabels := []labelDefinition{
		{Name: "zeta", Description: "keep zeta"},
		{Name: "area:cli", Description: "Command-line work."},
		{Name: "area:new"},
		{Name: "area:unknown"},
		{Name: "type:task"},
	}
	if !slices.Equal(cat.Labels, wantLabels) {
		t.Errorf("catalog labels = %#v, want %#v", cat.Labels, wantLabels)
	}

	before := snapshotTree(t, root)
	stdout, stderr, code = runCLI(t, "--root", root, "label", "init")
	if code != 0 {
		t.Fatalf("repeated label init code = %d, stderr = %q", code, stderr)
	}
	wantOutput = "unchanged .ahm/labels.json\ntotal: 5\n"
	if stdout != wantOutput {
		t.Errorf("repeated label init output = %q, want %q", stdout, wantOutput)
	}
	assertTreeUnchanged(t, root, before)
}

func TestLabelInitDryRunWritesNothing(t *testing.T) {
	root := projectRoot(t)
	taskPath := filepath.Join(root, ".ahm", "tasks", "active", "001.md")
	writeTaskFileWithBody(t, taskPath, "001", "CLI task", "Open", "P2", "type:task, area:cli", "## Summary\n\nCLI work.")
	before := relativeTreePaths(t, root)

	stdout, stderr, code := runCLI(t, "--root", root, "--dry-run", "label", "init")
	if code != 0 {
		t.Fatalf("label init --dry-run code = %d, stderr = %q", code, stderr)
	}
	if stderr != "" {
		t.Errorf("label init --dry-run stderr = %q, want empty", stderr)
	}
	wantOutput := "would create .ahm/labels.json\n" +
		"  add area:cli\n" +
		"  add area:unknown\n" +
		"  add type:task\n" +
		"total: 3\n"
	if stdout != wantOutput {
		t.Errorf("label init --dry-run output = %q, want %q", stdout, wantOutput)
	}
	if after := relativeTreePaths(t, root); !slices.Equal(after, before) {
		t.Errorf("label init --dry-run changed the tree:\nbefore: %v\nafter:  %v", before, after)
	}
	if _, err := os.Stat(filepath.Join(root, ".ahm", "labels.json")); !os.IsNotExist(err) {
		t.Errorf("label init --dry-run created the catalog, stat error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, ".ahm", ".lock")); !os.IsNotExist(err) {
		t.Errorf("label init --dry-run created the lock directory, stat error = %v", err)
	}
}

func TestLabelInitDryRunReportsUnchangedCatalog(t *testing.T) {
	root := projectRoot(t)
	catalogPath := filepath.Join(root, ".ahm", "labels.json")
	writeFile(t, catalogPath, `{
  "version": 1,
  "labels": [
    {"name": "area:unknown"},
    {"name": "type:task"}
  ]
}
`)
	before := snapshotTree(t, root)

	stdout, stderr, code := runCLI(t, "--root", root, "--dry-run", "label", "init")
	if code != 0 {
		t.Fatalf("label init --dry-run code = %d, stderr = %q", code, stderr)
	}
	wantOutput := "would leave .ahm/labels.json unchanged\ntotal: 2\n"
	if stdout != wantOutput {
		t.Errorf("label init --dry-run output = %q, want %q", stdout, wantOutput)
	}
	assertTreeUnchanged(t, root, before)
}

func TestLabelInitStructuredOutput(t *testing.T) {
	t.Run("json", func(t *testing.T) {
		root := projectRoot(t)
		stdout, stderr, code := runCLI(t, "--root", root, "--json", "--dry-run", "label", "init")
		if code != 0 {
			t.Fatalf("label init --json code = %d, stderr = %q", code, stderr)
		}
		var report labelInitReport
		if err := json.Unmarshal([]byte(stdout), &report); err != nil {
			t.Fatalf("label init --json output is not JSON: %v\n%s", err, stdout)
		}
		want := labelInitReport{
			Path:    ".ahm/labels.json",
			DryRun:  true,
			Created: true,
			Added:   []string{"area:unknown", "type:task"},
			Total:   2,
		}
		if !slices.Equal(report.Added, want.Added) || report.Path != want.Path || report.DryRun != want.DryRun || report.Created != want.Created || report.Total != want.Total {
			t.Errorf("report = %#v, want %#v", report, want)
		}
		if report.Added == nil {
			t.Error("added = null, want an empty or populated array")
		}
	})

	t.Run("plain", func(t *testing.T) {
		root := projectRoot(t)
		stdout, stderr, code := runCLI(t, "--root", root, "--plain", "--dry-run", "label", "init")
		if code != 0 {
			t.Fatalf("label init --plain code = %d, stderr = %q", code, stderr)
		}
		trimmed := strings.TrimSpace(stdout)
		if strings.Contains(trimmed, "\n") {
			t.Errorf("label init --plain emitted multiple lines:\n%s", stdout)
		}
		var report labelInitReport
		if err := json.Unmarshal([]byte(trimmed), &report); err != nil {
			t.Fatalf("label init --plain output is not JSON: %v\n%s", err, stdout)
		}
		if !slices.Equal(report.Added, []string{"area:unknown", "type:task"}) || report.Total != 2 || !report.Created || !report.DryRun {
			t.Errorf("plain report = %#v", report)
		}
	})

	t.Run("unchanged added array", func(t *testing.T) {
		root := projectRoot(t)
		writeFile(t, filepath.Join(root, ".ahm", "labels.json"), `{"version":1,"labels":[{"name":"area:unknown"},{"name":"type:task"}]}`)
		stdout, stderr, code := runCLI(t, "--root", root, "--json", "label", "init")
		if code != 0 {
			t.Fatalf("label init --json unchanged code = %d, stderr = %q", code, stderr)
		}
		var report labelInitReport
		if err := json.Unmarshal([]byte(stdout), &report); err != nil {
			t.Fatalf("label init --json unchanged output is not JSON: %v\n%s", err, stdout)
		}
		if report.Added == nil || len(report.Added) != 0 {
			t.Errorf("added = %#v, want an empty array", report.Added)
		}
		if report.Created || report.Total != 2 {
			t.Errorf("report = %#v, want created=false total=2", report)
		}
	})
}

func TestLabelInitMalformedCatalogWritesNothing(t *testing.T) {
	root := projectRoot(t)
	taskPath := filepath.Join(root, ".ahm", "tasks", "active", "001.md")
	writeTaskFileWithBody(t, taskPath, "001", "CLI task", "Open", "P2", "type:task, area:cli", "## Summary\n\nCLI work.")
	catalogPath := filepath.Join(root, ".ahm", "labels.json")
	before := `{"version":2,"labels":[]}`
	writeFile(t, catalogPath, before)

	stdout, stderr, code := runCLI(t, "--root", root, "label", "init")
	if code != 1 {
		t.Fatalf("label init malformed catalog code = %d, want 1; stdout = %q, stderr = %q", code, stdout, stderr)
	}
	assertContainsAll(t, stderr, "label catalog", "version 2")
	if got := mustRead(t, catalogPath); got != before {
		t.Errorf("malformed catalog was rewritten:\n%s", got)
	}
	if _, err := os.Stat(filepath.Join(root, ".ahm", "labels.json.tmp")); !os.IsNotExist(err) {
		t.Errorf("label init left a temp file, stat error = %v", err)
	}
}

func TestLabelInitWarnsOnPartialParseAndSeedsReadableRecords(t *testing.T) {
	root := projectRoot(t)
	active := filepath.Join(root, ".ahm", "tasks", "active")
	writeTaskFileWithBody(t, filepath.Join(active, "001.md"), "001", "CLI task", "Open", "P2", "type:task, area:cli", "## Summary\n\nCLI work.")
	badPath := filepath.Join(active, "002.md")
	writeTaskFileWithBody(t, badPath, "002", "Broken task", "NotAStatus", "P2", "type:task, area:broken", "## Summary\n\nBroken.")
	beforeBad := mustRead(t, badPath)

	stdout, stderr, code := runCLI(t, "--root", root, "label", "init")
	if code != 0 {
		t.Fatalf("label init partial parse code = %d, stderr = %q", code, stderr)
	}
	assertContainsAll(t, stderr, "some task files could not be parsed and were skipped")
	if !strings.HasPrefix(stdout, "created .ahm/labels.json\n") {
		t.Errorf("label init output = %q, want a created catalog", stdout)
	}
	if got := mustRead(t, badPath); got != beforeBad {
		t.Errorf("label init rewrote the unparseable record")
	}
	cat, _, err := readLabelCatalog(workflowPathsFor(root))
	if err != nil {
		t.Fatalf("readLabelCatalog: %v", err)
	}
	if got, want := labelNames(cat), []string{"area:cli", "area:unknown", "type:task"}; !slices.Equal(got, want) {
		t.Errorf("catalog labels = %v, want %v", got, want)
	}
}

func TestLabelInitSkipsUnrepresentableUsedLabel(t *testing.T) {
	root := projectRoot(t)
	taskPath := filepath.Join(root, ".ahm", "tasks", "active", "001.md")
	writeTaskFileWithBody(t, taskPath, "001", "Bracket task", "Open", "P2", "type:task, [wip]", "## Summary\n\nBracket label.")
	before := mustRead(t, taskPath)

	stdout, stderr, code := runCLI(t, "--root", root, "label", "init")
	if code != 0 {
		t.Fatalf("label init unrepresentable label code = %d, stderr = %q", code, stderr)
	}
	assertContainsAll(t, stderr, `used label "[wip"`, "1 task record(s)", "skipped")
	if !strings.HasPrefix(stdout, "created .ahm/labels.json\n") {
		t.Errorf("label init output = %q, want a created catalog", stdout)
	}
	cat, _, err := readLabelCatalog(workflowPathsFor(root))
	if err != nil {
		t.Fatalf("readLabelCatalog: %v", err)
	}
	if got, want := labelNames(cat), []string{"area:unknown", "type:task"}; !slices.Equal(got, want) {
		t.Errorf("catalog labels = %v, want %v", got, want)
	}
	if got := mustRead(t, taskPath); got != before {
		t.Errorf("label init rewrote the record carrying the skipped label")
	}
}

func TestLabelInitFailsWhenRecordsCannotBeRead(t *testing.T) {
	root := projectRoot(t)
	writeFile(t, filepath.Join(root, ".ahm", "tasks", "active"), "not a directory")

	stdout, stderr, code := runCLI(t, "--root", root, "label", "init")
	if code != 1 {
		t.Fatalf("label init unreadable records code = %d, want 1; stdout = %q, stderr = %q", code, stdout, stderr)
	}
	assertContainsAll(t, stderr, "reading .ahm/tasks/active", "not a directory")
	if _, err := os.Stat(filepath.Join(root, ".ahm", "labels.json")); !os.IsNotExist(err) {
		t.Errorf("label init wrote a catalog after a record read failure, stat error = %v", err)
	}
}

func TestLabelInitHomeModeWritesProjectCatalogOnly(t *testing.T) {
	root := initHomeModeRepository(t)
	id := createTask(t, root, "Home task", "--labels", "type:task, area:store")
	record := storeTaskFile(t, root, "active", id)
	beforeRecord := mustRead(t, record)

	stdout, stderr, code := runCLI(t, "--root", root, "label", "init")
	if code != 0 {
		t.Fatalf("label init home mode code = %d, stderr = %q", code, stderr)
	}
	wantOutput := "created .ahm/labels.json\n" +
		"  add area:store\n" +
		"  add area:unknown\n" +
		"  add type:task\n" +
		"total: 3\n"
	if stdout != wantOutput {
		t.Errorf("label init home mode output = %q, want %q", stdout, wantOutput)
	}

	projectCatalog := filepath.Join(root, ".ahm", "labels.json")
	cat, present, err := readLabelCatalog(workflowPathsFor(root))
	if err != nil {
		t.Fatalf("readLabelCatalog: %v", err)
	}
	if !present {
		t.Fatalf("home-mode label init did not write %s", projectCatalog)
	}
	if got, want := labelNames(cat), []string{"area:store", "area:unknown", "type:task"}; !slices.Equal(got, want) {
		t.Errorf("catalog labels = %v, want %v", got, want)
	}
	storeCatalog := filepath.Join(storePathsOf(t, root).ProjectDir, "labels.json")
	if _, err := os.Stat(storeCatalog); !os.IsNotExist(err) {
		t.Errorf("label init wrote a catalog in the store, stat error = %v", err)
	}
	if got := mustRead(t, record); got != beforeRecord {
		t.Errorf("home-mode label init rewrote the store record")
	}
	if _, err := os.Stat(filepath.Join(root, ".ahm", "tasks")); !os.IsNotExist(err) {
		t.Errorf("home-mode label init created project task records, stat error = %v", err)
	}
}

func TestLabelCommandGroupRefusesMissingSubcommandAndProjectSelection(t *testing.T) {
	t.Run("missing subcommand", func(t *testing.T) {
		stdout, stderr, code := runCLI(t, "label")
		if code != 2 {
			t.Fatalf("label code = %d, want 2; stdout = %q, stderr = %q", code, stdout, stderr)
		}
		assertContainsAll(t, stderr, "label requires a subcommand", "ahm label init", "ahm label rename <old> <new>")
	})

	t.Run("project selection", func(t *testing.T) {
		stdout, stderr, code := runCLI(t, "--project", "ahm", "label", "init")
		if code != 2 {
			t.Fatalf("label init --project code = %d, want 2; stdout = %q, stderr = %q", code, stdout, stderr)
		}
		assertContainsAll(t, stderr, "--project selects task records only", "needs a checkout")
	})
}

func TestLabelRenameRewritesEveryBucketAndCatalog(t *testing.T) {
	root := projectRoot(t)
	active := filepath.Join(root, ".ahm", "tasks", "active")
	completed := filepath.Join(root, ".ahm", "tasks", "completed")
	cancelled := filepath.Join(root, ".ahm", "tasks", "cancelled")
	first := filepath.Join(active, "001.md")
	second := filepath.Join(completed, "002.md")
	third := filepath.Join(cancelled, "003.md")
	unrelated := filepath.Join(active, "004.md")
	writeLabelRenameTask(t, first, "001", "CLI task", "Open", "P2", "type:task, area:cli, area:docs", "## Summary\n\nCLI work.")
	const previousUpdated = "2020-01-01T00:00:00Z"
	writeFile(t, first, strings.Replace(mustRead(t, first), "depends_on: -\n", "depends_on: -\nupdated: "+previousUpdated+"\n", 1))
	writeLabelRenameTask(t, second, "002", "Completed task", "Completed", "P2", "area:cli, type:task", "## Summary\n\nDone.\n\n## Acceptance Criteria\n\n- [x] Done.")
	writeLabelRenameTask(t, third, "003", "Cancelled task", "Cancelled", "P3", "type:task, area:cli, area:command-line", "## Summary\n\nDropped.")
	writeLabelRenameTask(t, unrelated, "004", "Unrelated task", "Open", "P2", "type:task, area:docs", "## Summary\n\nUnrelated.")
	beforeUnrelated := mustRead(t, unrelated)
	writeLabelCatalogForTest(t, root,
		labelDefinition{Name: "zeta", Description: "keep zeta"},
		labelDefinition{Name: "area:cli", Description: "Command-line work."},
		labelDefinition{Name: "area:docs"},
		labelDefinition{Name: "type:task"},
	)

	stdout, stderr, code := runCLI(t, "--root", root, "label", "rename", "area:cli", "area:command-line")
	if code != 0 {
		t.Fatalf("label rename code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
	if stderr != "" {
		t.Errorf("label rename stderr = %q, want empty", stderr)
	}
	paths := workflowPathsFor(root)
	wantOutput := "rename area:cli -> area:command-line\n" +
		"records: 3\n" +
		"  " + paths.displayPath(first) + "\n" +
		"  " + paths.displayPath(second) + "\n" +
		"  " + paths.displayPath(third) + "\n" +
		"catalog: updated .ahm/labels.json\n"
	if stdout != wantOutput {
		t.Errorf("label rename output = %q, want %q", stdout, wantOutput)
	}

	wantRecords := []struct {
		path   string
		bucket string
		labels string
	}{
		{first, "active", "type:task, area:command-line, area:docs"},
		{second, "completed", "area:command-line, type:task"},
		{third, "cancelled", "type:task, area:command-line"},
	}
	for _, want := range wantRecords {
		task, err := parseTask(want.path, want.bucket)
		if err != nil {
			t.Fatalf("parseTask %s: %v", want.path, err)
		}
		if task.Labels != want.labels {
			t.Errorf("%s labels = %q, want %q", want.path, task.Labels, want.labels)
		}
		if task.Updated == "" {
			t.Errorf("%s has no updated timestamp", want.path)
		} else if _, err := time.Parse(time.RFC3339, task.Updated); err != nil {
			t.Errorf("%s updated = %q, want RFC3339: %v", want.path, task.Updated, err)
		}
	}
	firstTask, err := parseTask(first, "active")
	if err != nil {
		t.Fatalf("parseTask %s: %v", first, err)
	}
	if firstTask.Updated == previousUpdated {
		t.Errorf("label rename did not replace the pre-existing updated timestamp")
	}
	if got := mustRead(t, unrelated); got != beforeUnrelated {
		t.Errorf("label rename rewrote an unrelated record")
	}

	cat, _, err := readLabelCatalog(workflowPathsFor(root))
	if err != nil {
		t.Fatalf("readLabelCatalog: %v", err)
	}
	wantCatalog := []labelDefinition{
		{Name: "zeta", Description: "keep zeta"},
		{Name: "area:command-line", Description: "Command-line work."},
		{Name: "area:docs"},
		{Name: "type:task"},
	}
	if !slices.Equal(cat.Labels, wantCatalog) {
		t.Errorf("catalog labels = %#v, want %#v", cat.Labels, wantCatalog)
	}

	for _, indexPath := range []string{
		filepath.Join(root, ".ahm", "tasks", "active", "index.md"),
		filepath.Join(root, ".ahm", "tasks", "completed", "index.md"),
		filepath.Join(root, ".ahm", "tasks", "cancelled", "index.md"),
	} {
		assertFileContainsAll(t, indexPath, "area:command-line")
		assertNotContains(t, mustRead(t, indexPath), "area:cli")
	}
}

func TestLabelRenamePreservesExistingNewDescription(t *testing.T) {
	root := projectRoot(t)
	taskPath := filepath.Join(root, ".ahm", "tasks", "active", "001.md")
	writeLabelRenameTask(t, taskPath, "001", "CLI task", "Open", "P2", "area:cli", "## Summary\n\nCLI work.")
	writeLabelCatalogForTest(t, root,
		labelDefinition{Name: "area:cli", Description: "old description"},
		labelDefinition{Name: "area:new", Description: "new description"},
	)

	stdout, stderr, code := runCLI(t, "--root", root, "label", "rename", "area:cli", "area:new")
	if code != 0 {
		t.Fatalf("label rename code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
	assertContainsAll(t, stdout, "records: 1", "catalog: updated .ahm/labels.json")
	cat, _, err := readLabelCatalog(workflowPathsFor(root))
	if err != nil {
		t.Fatalf("readLabelCatalog: %v", err)
	}
	want := []labelDefinition{{Name: "area:new", Description: "new description"}}
	if !slices.Equal(cat.Labels, want) {
		t.Errorf("catalog labels = %#v, want %#v", cat.Labels, want)
	}
	assertFileContainsAll(t, taskPath, "labels: area:new")
}

func TestLabelRenameDefinedUnusedChangesCatalogOnly(t *testing.T) {
	root := projectRoot(t)
	taskPath := filepath.Join(root, ".ahm", "tasks", "active", "001.md")
	writeLabelRenameTask(t, taskPath, "001", "Unrelated task", "Open", "P2", "type:task", "## Summary\n\nUnrelated.")
	before := mustRead(t, taskPath)
	writeLabelCatalogForTest(t, root,
		labelDefinition{Name: "area:cli", Description: "Command-line work."},
		labelDefinition{Name: "type:task"},
	)

	stdout, stderr, code := runCLI(t, "--root", root, "label", "rename", "area:cli", "area:command-line")
	if code != 0 {
		t.Fatalf("label rename code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
	assertContainsAll(t, stdout, "records: 0", "catalog: updated .ahm/labels.json")
	if got := mustRead(t, taskPath); got != before {
		t.Errorf("catalog-only rename rewrote a task record")
	}
	cat, _, err := readLabelCatalog(workflowPathsFor(root))
	if err != nil {
		t.Fatalf("readLabelCatalog: %v", err)
	}
	want := []labelDefinition{
		{Name: "area:command-line", Description: "Command-line work."},
		{Name: "type:task"},
	}
	if !slices.Equal(cat.Labels, want) {
		t.Errorf("catalog labels = %#v, want %#v", cat.Labels, want)
	}
	if _, err := os.Stat(filepath.Join(root, ".ahm", "tasks", "active", "index.md")); err != nil {
		t.Errorf("catalog-only rename did not regenerate indexes: %v", err)
	}
}

func TestLabelRenameValidationAndRefusals(t *testing.T) {
	t.Run("missing catalog", func(t *testing.T) {
		root := projectRoot(t)
		stdout, stderr, code := runCLI(t, "--root", root, "label", "rename", "old", "new")
		if code != 2 {
			t.Fatalf("code = %d, want 2; stdout = %q, stderr = %q", code, stdout, stderr)
		}
		assertContainsAll(t, stderr, "label rename requires a label catalog", "ahm label init")
		if _, err := os.Stat(workflowPathsFor(root).lockDir()); !os.IsNotExist(err) {
			t.Errorf("missing-catalog rename created the lock directory, stat error = %v", err)
		}
	})

	t.Run("same label", func(t *testing.T) {
		root := projectRoot(t)
		writeLabelCatalogForTest(t, root, labelDefinition{Name: "old"})
		stdout, stderr, code := runCLI(t, "--root", root, "label", "rename", "old", "old")
		if code != 2 {
			t.Fatalf("code = %d, want 2; stdout = %q, stderr = %q", code, stdout, stderr)
		}
		assertContainsAll(t, stderr, "two different labels")
	})

	t.Run("invalid new name", func(t *testing.T) {
		root := projectRoot(t)
		writeLabelCatalogForTest(t, root, labelDefinition{Name: "old"})
		stdout, stderr, code := runCLI(t, "--root", root, "label", "rename", "old", "bad,name")
		if code != 2 {
			t.Fatalf("code = %d, want 2; stdout = %q, stderr = %q", code, stdout, stderr)
		}
		assertContainsAll(t, stderr, "new label", "comma")
	})

	t.Run("invalid old name", func(t *testing.T) {
		root := projectRoot(t)
		writeLabelCatalogForTest(t, root, labelDefinition{Name: "new"})
		stdout, stderr, code := runCLI(t, "--root", root, "label", "rename", "bad,name", "new")
		if code != 2 {
			t.Fatalf("code = %d, want 2; stdout = %q, stderr = %q", code, stdout, stderr)
		}
		assertContainsAll(t, stderr, "old label", "comma")
	})

	t.Run("neither label exists", func(t *testing.T) {
		root := projectRoot(t)
		writeLabelCatalogForTest(t, root, labelDefinition{Name: "other"})
		stdout, stderr, code := runCLI(t, "--root", root, "label", "rename", "old", "new")
		if code != 2 {
			t.Fatalf("code = %d, want 2; stdout = %q, stderr = %q", code, stdout, stderr)
		}
		assertContainsAll(t, stderr, `label "old" is not defined`, "ahm label init")
	})

	t.Run("used but undefined old label", func(t *testing.T) {
		root := projectRoot(t)
		taskPath := filepath.Join(root, ".ahm", "tasks", "active", "001.md")
		writeLabelRenameTask(t, taskPath, "001", "Old label task", "Open", "P2", "type:task, area:old", "## Summary\n\nOld.")
		writeLabelCatalogForTest(t, root, labelDefinition{Name: "area:new"}, labelDefinition{Name: "type:task"})
		beforeTask := mustRead(t, taskPath)
		beforeCatalog := mustRead(t, filepath.Join(root, labelCatalogRelPath))
		stdout, stderr, code := runCLI(t, "--root", root, "label", "rename", "area:old", "area:new")
		if code != 2 {
			t.Fatalf("code = %d, want 2; stdout = %q, stderr = %q", code, stdout, stderr)
		}
		assertContainsAll(t, stderr, `label "area:old" is not defined`, "ahm label init")
		if got := mustRead(t, taskPath); got != beforeTask {
			t.Errorf("used-but-undefined rename rewrote the task record")
		}
		if got := mustRead(t, filepath.Join(root, labelCatalogRelPath)); got != beforeCatalog {
			t.Errorf("used-but-undefined rename rewrote the catalog")
		}
	})

	t.Run("malformed catalog", func(t *testing.T) {
		root := projectRoot(t)
		taskPath := filepath.Join(root, ".ahm", "tasks", "active", "001.md")
		writeLabelRenameTask(t, taskPath, "001", "Task", "Open", "P2", "old", "## Summary\n\nTask.")
		catalogPath := filepath.Join(root, labelCatalogRelPath)
		writeFile(t, catalogPath, `{"version":2,"labels":[]}`)
		before := snapshotTree(t, root)
		stdout, stderr, code := runCLI(t, "--root", root, "label", "rename", "old", "new")
		if code != 1 {
			t.Fatalf("code = %d, want 1; stdout = %q, stderr = %q", code, stdout, stderr)
		}
		assertContainsAll(t, stderr, "label catalog", "version 2")
		assertTreeUnchanged(t, root, before)
	})

	t.Run("unparseable task blocks the rename", func(t *testing.T) {
		root := projectRoot(t)
		taskPath := filepath.Join(root, ".ahm", "tasks", "active", "001.md")
		brokenPath := filepath.Join(root, ".ahm", "tasks", "active", "002.md")
		writeLabelRenameTask(t, taskPath, "001", "Task", "Open", "P2", "old", "## Summary\n\nTask.")
		writeLabelRenameTask(t, brokenPath, "002", "Broken task", "NotAStatus", "P2", "old", "## Summary\n\nBroken.")
		writeLabelCatalogForTest(t, root, labelDefinition{Name: "old"})
		beforeTask := mustRead(t, taskPath)
		beforeBroken := mustRead(t, brokenPath)
		beforeCatalog := mustRead(t, filepath.Join(root, labelCatalogRelPath))
		stdout, stderr, code := runCLI(t, "--root", root, "label", "rename", "old", "new")
		if code != 1 {
			t.Fatalf("code = %d, want 1; stdout = %q, stderr = %q", code, stdout, stderr)
		}
		assertContainsAll(t, stderr, "cannot scan all task records", "NotAStatus")
		if got := mustRead(t, taskPath); got != beforeTask {
			t.Errorf("unparseable-record refusal rewrote a readable record")
		}
		if got := mustRead(t, brokenPath); got != beforeBroken {
			t.Errorf("unparseable-record refusal rewrote the broken record")
		}
		if got := mustRead(t, filepath.Join(root, labelCatalogRelPath)); got != beforeCatalog {
			t.Errorf("unparseable-record refusal rewrote the catalog")
		}
	})

	t.Run("home-mode parse error uses a display path", func(t *testing.T) {
		root := initHomeModeRepository(t)
		brokenPath := storeTaskFile(t, root, "active", "002")
		writeLabelRenameTask(t, brokenPath, "002", "Broken task", "NotAStatus", "P2", "old", "## Summary\n\nBroken.")
		writeLabelCatalogForTest(t, root, labelDefinition{Name: "old"})
		beforeBroken := mustRead(t, brokenPath)
		beforeCatalog := mustRead(t, filepath.Join(root, labelCatalogRelPath))
		stdout, stderr, code := runCLI(t, "--root", root, "label", "rename", "old", "new")
		if code != 1 {
			t.Fatalf("code = %d, want 1; stdout = %q, stderr = %q", code, stdout, stderr)
		}
		assertContainsAll(t, stderr, "store:tasks/active/002.md", "unsupported task status")
		assertNotContains(t, stderr, storePathsOf(t, root).ProjectDir)
		if got := mustRead(t, brokenPath); got != beforeBroken {
			t.Errorf("home-mode parse refusal rewrote the broken record")
		}
		if got := mustRead(t, filepath.Join(root, labelCatalogRelPath)); got != beforeCatalog {
			t.Errorf("home-mode parse refusal rewrote the catalog")
		}
	})

	t.Run("wrong argument count", func(t *testing.T) {
		stdout, stderr, code := runCLI(t, "label", "rename", "old")
		if code != 2 {
			t.Fatalf("code = %d, want 2; stdout = %q, stderr = %q", code, stdout, stderr)
		}
		assertContainsAll(t, stderr, "requires an old and new label")
	})

	t.Run("project selection", func(t *testing.T) {
		stdout, stderr, code := runCLI(t, "--project", "ahm", "label", "rename", "old", "new")
		if code != 2 {
			t.Fatalf("code = %d, want 2; stdout = %q, stderr = %q", code, stdout, stderr)
		}
		assertContainsAll(t, stderr, "--project selects task records only", "needs a checkout")
	})
}

func TestLabelRenameDryRunWritesNothing(t *testing.T) {
	root := projectRoot(t)
	active := filepath.Join(root, ".ahm", "tasks", "active")
	completed := filepath.Join(root, ".ahm", "tasks", "completed")
	first := filepath.Join(active, "001.md")
	second := filepath.Join(completed, "002.md")
	writeLabelRenameTask(t, first, "001", "CLI task", "Open", "P2", "area:cli, type:task", "## Summary\n\nCLI.")
	writeLabelRenameTask(t, second, "002", "Done task", "Completed", "P2", "type:task, area:cli", "## Summary\n\nDone.\n\n## Acceptance Criteria\n\n- [x] Done.")
	writeLabelCatalogForTest(t, root, labelDefinition{Name: "area:cli", Description: "Command-line work."}, labelDefinition{Name: "type:task"})
	before := snapshotTree(t, root)

	stdout, stderr, code := runCLI(t, "--root", root, "--dry-run", "label", "rename", "area:cli", "area:command-line")
	if code != 0 {
		t.Fatalf("dry-run code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
	if stderr != "" {
		t.Errorf("dry-run stderr = %q, want empty", stderr)
	}
	paths := workflowPathsFor(root)
	wantOutput := "would rename area:cli -> area:command-line\n" +
		"records: 2\n" +
		"  " + paths.displayPath(first) + "\n" +
		"  " + paths.displayPath(second) + "\n" +
		"catalog: would update .ahm/labels.json\n"
	if stdout != wantOutput {
		t.Errorf("dry-run output = %q, want %q", stdout, wantOutput)
	}
	assertTreeUnchanged(t, root, before)
	if _, err := os.Stat(workflowPathsFor(root).lockDir()); !os.IsNotExist(err) {
		t.Errorf("dry-run created the lock directory, stat error = %v", err)
	}
}

func TestLabelRenameStructuredOutput(t *testing.T) {
	root := projectRoot(t)
	taskPath := filepath.Join(root, ".ahm", "tasks", "active", "001.md")
	writeLabelRenameTask(t, taskPath, "001", "CLI task", "Open", "P2", "area:cli", "## Summary\n\nCLI.")
	writeLabelCatalogForTest(t, root, labelDefinition{Name: "area:cli"})

	t.Run("json", func(t *testing.T) {
		stdout, stderr, code := runCLI(t, "--root", root, "--json", "--dry-run", "label", "rename", "area:cli", "area:command-line")
		if code != 0 {
			t.Fatalf("json code = %d, stderr = %q", code, stderr)
		}
		var report labelRenameReport
		if err := json.Unmarshal([]byte(stdout), &report); err != nil {
			t.Fatalf("json output: %v\n%s", err, stdout)
		}
		if report.Old != "area:cli" || report.New != "area:command-line" || report.Catalog != ".ahm/labels.json" || !report.DryRun || !report.Changed || !report.CatalogChanged {
			t.Errorf("report = %#v", report)
		}
		wantRecord := workflowPathsFor(root).displayPath(taskPath)
		if len(report.Records) != 1 || report.Records[0] != wantRecord {
			t.Errorf("records = %#v, want [%s]", report.Records, wantRecord)
		}
		if report.Records == nil {
			t.Error("records = null, want an array")
		}
	})

	t.Run("plain", func(t *testing.T) {
		stdout, stderr, code := runCLI(t, "--root", root, "--plain", "--dry-run", "label", "rename", "area:cli", "area:command-line")
		if code != 0 {
			t.Fatalf("plain code = %d, stderr = %q", code, stderr)
		}
		trimmed := strings.TrimSpace(stdout)
		if strings.Contains(trimmed, "\n") {
			t.Errorf("plain output is not one line:\n%s", stdout)
		}
		var report labelRenameReport
		if err := json.Unmarshal([]byte(trimmed), &report); err != nil {
			t.Fatalf("plain output: %v\n%s", err, stdout)
		}
		if !report.DryRun || !report.Changed || len(report.Records) != 1 {
			t.Errorf("report = %#v", report)
		}
	})
}

func TestLabelRenameAlreadyRenamedIsNoOp(t *testing.T) {
	root := projectRoot(t)
	taskPath := filepath.Join(root, ".ahm", "tasks", "active", "001.md")
	writeLabelRenameTask(t, taskPath, "001", "CLI task", "Open", "P2", "area:command-line", "## Summary\n\nCLI.")
	writeLabelCatalogForTest(t, root, labelDefinition{Name: "area:command-line"})

	stdout, stderr, code := runCLI(t, "--root", root, "label", "rename", "area:cli", "area:command-line")
	if code != 0 {
		t.Fatalf("code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
	wantOutput := "rename area:cli -> area:command-line\nrecords: 0\ncatalog: unchanged .ahm/labels.json\n"
	if stdout != wantOutput {
		t.Errorf("output = %q, want %q", stdout, wantOutput)
	}
	assertFileContainsAll(t, filepath.Join(root, ".ahm", "tasks", "active", "index.md"), "area:command-line")

	stdout, stderr, code = runCLI(t, "--root", root, "--json", "--dry-run", "label", "rename", "area:cli", "area:command-line")
	if code != 0 {
		t.Fatalf("json no-op code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
	var report labelRenameReport
	if err := json.Unmarshal([]byte(stdout), &report); err != nil {
		t.Fatalf("json no-op output: %v\n%s", err, stdout)
	}
	if report.Changed || report.CatalogChanged || report.Records == nil || len(report.Records) != 0 {
		t.Errorf("no-op report = %#v, want changed=false, catalog_changed=false, records=[]", report)
	}
}

func TestLabelRenameRetryAfterRecordWrites(t *testing.T) {
	root := projectRoot(t)
	first := filepath.Join(root, ".ahm", "tasks", "active", "001.md")
	second := filepath.Join(root, ".ahm", "tasks", "completed", "002.md")
	writeLabelRenameTask(t, first, "001", "CLI task", "Open", "P2", "area:cli", "## Summary\n\nCLI.")
	writeLabelRenameTask(t, second, "002", "Done task", "Completed", "P2", "area:cli", "## Summary\n\nDone.\n\n## Acceptance Criteria\n\n- [x] Done.")
	writeLabelCatalogForTest(t, root, labelDefinition{Name: "area:cli", Description: "Command-line work."}, labelDefinition{Name: "type:task"})

	original := labelRenameHook
	t.Cleanup(func() { labelRenameHook = original })
	labelRenameHook = func(stage string) error {
		if stage == "after-records" {
			return errors.New("interrupted after records")
		}
		return nil
	}
	stdout, stderr, code := runCLI(t, "--root", root, "label", "rename", "area:cli", "area:command-line")
	if code != 1 {
		t.Fatalf("first run code = %d, want 1; stdout = %q, stderr = %q", code, stdout, stderr)
	}
	assertContainsAll(t, stderr, "interrupted after records")
	assertFileContainsAll(t, first, "labels: area:command-line")
	assertFileContainsAll(t, second, "labels: area:command-line")
	cat, _, err := readLabelCatalog(workflowPathsFor(root))
	if err != nil {
		t.Fatalf("readLabelCatalog after interruption: %v", err)
	}
	if got := labelNames(cat); !slices.Equal(got, []string{"area:cli", "type:task"}) {
		t.Errorf("catalog after record interruption = %v, want old definition still present", got)
	}

	labelRenameHook = original
	stdout, stderr, code = runCLI(t, "--root", root, "label", "rename", "area:cli", "area:command-line")
	if code != 0 {
		t.Fatalf("retry code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
	assertContainsAll(t, stdout, "records: 0", "catalog: updated .ahm/labels.json")
	cat, _, err = readLabelCatalog(workflowPathsFor(root))
	if err != nil {
		t.Fatalf("readLabelCatalog after retry: %v", err)
	}
	want := []labelDefinition{{Name: "area:command-line", Description: "Command-line work."}, {Name: "type:task"}}
	if !slices.Equal(cat.Labels, want) {
		t.Errorf("catalog after retry = %#v, want %#v", cat.Labels, want)
	}
	assertFileContainsAll(t, filepath.Join(root, ".ahm", "tasks", "active", "index.md"), "area:command-line")
	assertFileContainsAll(t, filepath.Join(root, ".ahm", "tasks", "completed", "index.md"), "area:command-line")
}

func TestLabelRenameFinishesPartialRecordRewrite(t *testing.T) {
	root := projectRoot(t)
	first := filepath.Join(root, ".ahm", "tasks", "active", "001.md")
	second := filepath.Join(root, ".ahm", "tasks", "completed", "002.md")
	writeLabelRenameTask(t, first, "001", "CLI task", "Open", "P2", "area:cli", "## Summary\n\nCLI.")
	writeLabelRenameTask(t, second, "002", "Done task", "Completed", "P2", "area:cli", "## Summary\n\nDone.\n\n## Acceptance Criteria\n\n- [x] Done.")
	writeLabelCatalogForTest(t, root, labelDefinition{Name: "area:cli", Description: "Command-line work."}, labelDefinition{Name: "type:task"})

	// Simulate an interruption after one record write: the first record already
	// carries the new label, while the catalog still defines only the old one.
	task, err := parseTask(first, "active")
	if err != nil {
		t.Fatal(err)
	}
	task.Labels = "area:command-line"
	task.Updated = "2020-01-01T00:00:00Z"
	writeFile(t, first, renderTask(task))
	beforeFirst := mustRead(t, first)

	stdout, stderr, code := runCLI(t, "--root", root, "label", "rename", "area:cli", "area:command-line")
	if code != 0 {
		t.Fatalf("code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
	assertContainsAll(t, stdout, "records: 1", pathsDisplayPath(root, second), "catalog: updated .ahm/labels.json")
	assertNotContains(t, stdout, pathsDisplayPath(root, first))
	if got := mustRead(t, first); got != beforeFirst {
		t.Errorf("partial-rewrite retry rewrote the already-renamed record")
	}
	assertFileContainsAll(t, second, "labels: area:command-line")
	cat, _, err := readLabelCatalog(workflowPathsFor(root))
	if err != nil {
		t.Fatalf("readLabelCatalog: %v", err)
	}
	want := []labelDefinition{{Name: "area:command-line", Description: "Command-line work."}, {Name: "type:task"}}
	if !slices.Equal(cat.Labels, want) {
		t.Errorf("catalog after partial rewrite = %#v, want %#v", cat.Labels, want)
	}
}

func pathsDisplayPath(root string, path string) string {
	return workflowPathsFor(root).displayPath(path)
}

func TestLabelRenameRetryAfterCatalogWritesRegeneratesIndexes(t *testing.T) {
	root := projectRoot(t)
	taskPath := filepath.Join(root, ".ahm", "tasks", "active", "001.md")
	writeLabelRenameTask(t, taskPath, "001", "CLI task", "Open", "P2", "area:cli", "## Summary\n\nCLI.")
	writeLabelCatalogForTest(t, root, labelDefinition{Name: "area:cli", Description: "Command-line work."}, labelDefinition{Name: "type:task"})
	if _, stderr, code := runCLI(t, "--root", root, "index"); code != 0 {
		t.Fatalf("initial index code = %d, stderr = %q", code, stderr)
	}
	indexPath := filepath.Join(root, ".ahm", "tasks", "active", "index.md")
	beforeIndex := mustRead(t, indexPath)
	assertContainsAll(t, beforeIndex, "area:cli")

	original := labelRenameHook
	t.Cleanup(func() { labelRenameHook = original })
	labelRenameHook = func(stage string) error {
		if stage == "after-catalog" {
			return errors.New("interrupted after catalog")
		}
		return nil
	}
	stdout, stderr, code := runCLI(t, "--root", root, "label", "rename", "area:cli", "area:command-line")
	if code != 1 {
		t.Fatalf("first run code = %d, want 1; stdout = %q, stderr = %q", code, stdout, stderr)
	}
	assertContainsAll(t, stderr, "interrupted after catalog")
	assertFileContainsAll(t, taskPath, "labels: area:command-line")
	cat, _, err := readLabelCatalog(workflowPathsFor(root))
	if err != nil {
		t.Fatalf("readLabelCatalog after interruption: %v", err)
	}
	if got := labelNames(cat); !slices.Equal(got, []string{"area:command-line", "type:task"}) {
		t.Errorf("catalog after catalog interruption = %v", got)
	}
	if got := mustRead(t, indexPath); got != beforeIndex {
		t.Errorf("index changed before the after-catalog interruption: %q", got)
	}

	labelRenameHook = original
	stdout, stderr, code = runCLI(t, "--root", root, "label", "rename", "area:cli", "area:command-line")
	if code != 0 {
		t.Fatalf("retry code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
	assertContainsAll(t, stdout, "records: 0", "catalog: unchanged .ahm/labels.json")
	assertFileContainsAll(t, indexPath, "area:command-line")
	assertNotContains(t, mustRead(t, indexPath), "area:cli")
}

func TestLabelRenameHomeModeRewritesStoreAndProjectCatalog(t *testing.T) {
	root := initHomeModeRepository(t)
	id := createTask(t, root, "Home task", "--labels", "type:task, area:store")
	record := storeTaskFile(t, root, "active", id)
	writeLabelCatalogForTest(t, root, labelDefinition{Name: "area:store", Description: "Store work."}, labelDefinition{Name: "type:task"})

	stdout, stderr, code := runCLI(t, "--root", root, "label", "rename", "area:store", "area:storage")
	if code != 0 {
		t.Fatalf("home-mode rename code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
	assertContainsAll(t, stderr, "shared across branches")
	assertContainsAll(t, stdout, "records: 1", "catalog: updated .ahm/labels.json")
	assertFileContainsAll(t, record, "labels: type:task, area:storage", "updated: ")
	cat, _, err := readLabelCatalog(workflowPathsFor(root))
	if err != nil {
		t.Fatalf("readLabelCatalog: %v", err)
	}
	want := []labelDefinition{{Name: "area:storage", Description: "Store work."}, {Name: "type:task"}}
	if !slices.Equal(cat.Labels, want) {
		t.Errorf("catalog labels = %#v, want %#v", cat.Labels, want)
	}
	if _, err := os.Stat(filepath.Join(storePathsOf(t, root).ProjectDir, "labels.json")); !os.IsNotExist(err) {
		t.Errorf("home-mode rename wrote a catalog in the store, stat error = %v", err)
	}
	assertFileContainsAll(t, storeTaskFile(t, root, "active", "index"), "area:storage")
}
