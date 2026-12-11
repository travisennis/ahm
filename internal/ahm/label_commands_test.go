package ahm

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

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
		assertContainsAll(t, stderr, "label requires a subcommand", "ahm label init")
	})

	t.Run("project selection", func(t *testing.T) {
		stdout, stderr, code := runCLI(t, "--project", "ahm", "label", "init")
		if code != 2 {
			t.Fatalf("label init --project code = %d, want 2; stdout = %q, stderr = %q", code, stdout, stderr)
		}
		assertContainsAll(t, stderr, "--project selects task records only", "needs a checkout")
	})
}
