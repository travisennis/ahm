package ahm

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateLabelCatalogRecordsFindings(t *testing.T) {
	root := projectRoot(t)
	paths := workflowPathsFor(root)
	writeTaskFileWithBody(t, paths.taskFile("active", "001"), "001", "First", "Pending", "P2", "type:task, area:ghost", "## Summary\n\nTODO.\n")
	writeTaskFileWithBody(t, paths.taskFile("active", "002"), "002", "Second", "Pending", "P2", "type:task, area:ghost", "## Summary\n\nTODO.\n")
	writeFile(t, paths.labelCatalogPath(), `{
  "version": 1,
  "labels": [
    {"name": "area:docs"},
    {"name": "type:task", "description": "A unit of work."}
  ]
}
`)
	tasks, err := collectTasksForPaths(paths)
	if err != nil {
		t.Fatal(err)
	}

	report := newValidationReport(nil, nil)
	validateLabelCatalogRecords(paths, tasks, &report)

	if len(report.Errors) != 0 {
		t.Errorf("errors = %+v, want none", report.Errors)
	}
	if len(report.Warnings) != 1 {
		t.Fatalf("warnings = %+v, want one task_label_unknown", report.Warnings)
	}
	warning := report.Warnings[0]
	if warning.Code != "task_label_unknown" || warning.Path != ".ahm/labels.json" {
		t.Errorf("warning = %+v, want task_label_unknown at the catalog path", warning)
	}
	assertContainsAll(t, warning.Message, `label "area:ghost"`, "2 task records", ".ahm/labels.json", "ahm label init")
	if len(report.Info) != 1 {
		t.Fatalf("info = %+v, want one label_description_missing", report.Info)
	}
	info := report.Info[0]
	if info.Code != "label_description_missing" || info.Path != ".ahm/labels.json" {
		t.Errorf("info = %+v, want label_description_missing at the catalog path", info)
	}
	assertContainsAll(t, info.Message, "1 label definition", ".ahm/labels.json")
}

func TestValidateLabelCatalogRecordsMalformedCatalog(t *testing.T) {
	root := projectRoot(t)
	paths := workflowPathsFor(root)
	writeTaskFileWithBody(t, paths.taskFile("active", "001"), "001", "First", "Pending", "P2", "type:task", "## Summary\n\nTODO.\n")
	writeFile(t, paths.labelCatalogPath(), "{")
	tasks, err := collectTasksForPaths(paths)
	if err != nil {
		t.Fatal(err)
	}

	report := newValidationReport(nil, nil)
	validateLabelCatalogRecords(paths, tasks, &report)

	if len(report.Errors) != 1 || report.Errors[0].Code != "label_catalog_malformed" {
		t.Fatalf("errors = %+v, want one label_catalog_malformed", report.Errors)
	}
	if report.Errors[0].Path != ".ahm/labels.json" {
		t.Errorf("error path = %q, want .ahm/labels.json", report.Errors[0].Path)
	}
	if len(report.Warnings) != 0 || len(report.Info) != 0 {
		t.Errorf("malformed catalog also produced warnings/info: %+v / %+v", report.Warnings, report.Info)
	}
}

func TestValidateLabelCatalogRecordsWithoutCatalog(t *testing.T) {
	root := projectRoot(t)
	paths := workflowPathsFor(root)
	writeTaskFileWithBody(t, paths.taskFile("active", "001"), "001", "First", "Pending", "P2", "type:task, area:ghost", "## Summary\n\nTODO.\n")
	tasks, err := collectTasksForPaths(paths)
	if err != nil {
		t.Fatal(err)
	}

	report := newValidationReport(nil, nil)
	validateLabelCatalogRecords(paths, tasks, &report)

	if len(report.Errors)+len(report.Warnings)+len(report.Info) != 0 {
		t.Errorf("missing catalog produced findings: %+v", report)
	}
}

func TestValidateLabelCatalogRecordsSkipsRecordsOnlyAndLinksScopes(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, labelCatalogRelPath), "{")

	recordsOnly := workflowPathsForSelection(root, testStorePaths(t))
	report := newValidationReport(nil, nil)
	validateLabelCatalogRecords(recordsOnly, nil, &report)
	if len(report.Errors)+len(report.Warnings)+len(report.Info) != 0 {
		t.Errorf("records-only layout read the project catalog: %+v", report)
	}

	project := workflowPathsFor(root)
	report, _ = validateWorkflowScopedForPaths(root, []string{CheckScopeLinks}, project)
	for _, findings := range [][]validationFinding{report.Errors, report.Warnings, report.Info} {
		for _, finding := range findings {
			if strings.HasPrefix(finding.Code, "label_") || finding.Code == "task_label_unknown" {
				t.Errorf("links scope read the catalog and reported %+v", finding)
			}
		}
	}
}

func TestValidateWorkflowStateReportsLabelCatalogFindings(t *testing.T) {
	root := projectRoot(t)
	paths := workflowPathsFor(root)
	writeFile(t, paths.taskFile("active", "001"), `---
id: 001
title: First
status: Pending
priority: P2
effort: S
labels: type:task, area:ghost
exec_plan: -
depends_on: -
---
# First

## Summary

TODO.
`)
	writeFile(t, paths.labelCatalogPath(), `{
  "version": 1,
  "labels": [{"name": "type:task", "description": "A unit of work."}, {"name": "area:docs"}]
}
`)
	tasks, err := collectTasksForPaths(paths)
	if err != nil {
		t.Fatal(err)
	}
	writes, err := indexWritesForPaths(root, tasks, paths, nil)
	if err != nil {
		t.Fatal(err)
	}
	report := validateWorkflowStateForPaths(root, paths, tasks, writes, nil, nil)
	if !hasFinding(report.Warnings, "task_label_unknown") {
		t.Errorf("reused mutation validation did not report task_label_unknown: %+v", report)
	}
	if !hasFinding(report.Info, "label_description_missing") {
		t.Errorf("reused mutation validation did not report label_description_missing: %+v", report)
	}
}

func TestValidateWorkflowStateReportsMalformedLabelCatalog(t *testing.T) {
	root := projectRoot(t)
	paths := workflowPathsFor(root)
	writeFile(t, paths.taskFile("active", "001"), `---
id: 001
title: First
status: Pending
priority: P2
effort: S
labels: type:task
exec_plan: -
depends_on: -
---
# First

## Summary

TODO.
`)
	writeFile(t, paths.labelCatalogPath(), "{")
	tasks, err := collectTasksForPaths(paths)
	if err != nil {
		t.Fatal(err)
	}
	writes, err := indexWritesForPaths(root, tasks, paths, nil)
	if err != nil {
		t.Fatal(err)
	}
	report := validateWorkflowStateForPaths(root, paths, tasks, writes, nil, nil)
	if !hasFinding(report.Errors, "label_catalog_malformed") {
		t.Errorf("reused mutation validation did not report label_catalog_malformed: %+v", report)
	}
}

func TestTaskCreatePostMutationCatalogWarnings(t *testing.T) {
	t.Run("malformed catalog", func(t *testing.T) {
		root := projectRoot(t)
		writeFile(t, filepath.Join(root, labelCatalogRelPath), "{")

		stdout, stderr, code := runCLI(t, "--root", root, "task", "create", "New work")
		if code != 0 {
			t.Fatalf("exit code = %d, stdout = %q, stderr = %q, want 0", code, stdout, stderr)
		}
		assertContainsAll(t, stderr, "label catalog is malformed", ".ahm/labels.json")
		if _, err := os.Stat(filepath.Join(root, ".ahm", "tasks", "active", "001.md")); err != nil {
			t.Errorf("task was not created: %v", err)
		}
	})

	t.Run("undefined default label", func(t *testing.T) {
		root := projectRoot(t)
		writeFile(t, filepath.Join(root, labelCatalogRelPath), `{"version":1,"labels":[{"name":"type:task","description":"A unit of work."}]}`+"\n")

		stdout, stderr, code := runCLI(t, "--root", root, "task", "create", "New work")
		if code != 0 {
			t.Fatalf("exit code = %d, stdout = %q, stderr = %q, want 0", code, stdout, stderr)
		}
		assertContainsAll(t, stderr, `"area:unknown"`, "not defined in .ahm/labels.json")
	})
}

func TestStatusDoctorAndPrimeReportLabelCatalogFindings(t *testing.T) {
	root := projectRoot(t)
	var installOut strings.Builder
	installer := app{opts: options{root: root}, out: &installOut}
	if err := installer.install(); err != nil {
		t.Fatal(err)
	}
	paths := workflowPathsFor(root)
	writeFile(t, paths.taskFile("active", "001"), `---
id: 001
title: First
status: Pending
priority: P2
effort: S
labels: type:task, area:ghost
exec_plan: -
depends_on: -
---
# First

## Summary

TODO.
`)
	writeFile(t, paths.labelCatalogPath(), `{
  "version": 1,
  "labels": [{"name": "type:task", "description": "A unit of work."}, {"name": "area:docs"}]
}
`)
	if _, stderr, code := runCLI(t, "--root", root, "index"); code != 0 {
		t.Fatalf("index exit code = %d, stderr = %q", code, stderr)
	}

	for _, command := range []string{"status", "doctor"} {
		stdout, stderr, code := runCLI(t, "--root", root, "--json", command)
		if code != 0 {
			t.Fatalf("%s exit code = %d, stderr = %q; stdout = %s", command, code, stderr, stdout)
		}
		assertContainsAll(t, stdout, `"code": "task_label_unknown"`, `"code": "label_description_missing"`)
	}

	stdout, stderr, code := runCLI(t, "--root", root, "--json", "prime")
	if code != 0 {
		t.Fatalf("prime exit code = %d, stderr = %q", code, stderr)
	}
	assertContainsAll(t, stdout, `"code": "task_label_unknown"`, `"severity": "warning"`)
	assertNotContains(t, stdout, "label_description_missing")

	writeFile(t, paths.labelCatalogPath(), "{")
	for _, command := range []string{"status", "doctor"} {
		stdout, stderr, code := runCLI(t, "--root", root, "--json", command)
		if code != 1 {
			t.Fatalf("%s with malformed catalog exit code = %d, want 1; stdout = %q stderr = %q", command, code, stdout, stderr)
		}
		assertContainsAll(t, stdout, `"code": "label_catalog_malformed"`)
	}
	stdout, stderr, code = runCLI(t, "--root", root, "--json", "prime")
	if code != 0 {
		t.Fatalf("prime with malformed catalog exit code = %d, stderr = %q", code, stderr)
	}
	assertContainsAll(t, stdout, `"code": "label_catalog_malformed"`, `"severity": "error"`)
}
