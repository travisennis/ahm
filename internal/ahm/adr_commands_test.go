package ahm

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"
)

func TestADRCreateCreatesDirectoryOnDemand(t *testing.T) {
	root := t.TempDir()
	stdout, stderr, code := runCLI(t, "--root", root, "init")
	if code != 0 {
		t.Fatalf("init exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
	}
	if _, err := os.Stat(filepath.Join(root, "docs", "adr")); !os.IsNotExist(err) {
		t.Fatalf("init created docs/adr without any ADRs: %v", err)
	}

	stdout, stderr, code = runCLI(t, "--root", root, "adr", "create", "First Decision")
	if code != 0 || strings.TrimSpace(stdout) != "001" {
		t.Fatalf("adr create stdout = %q, stderr = %q, code = %d", stdout, stderr, code)
	}
	if _, err := os.Stat(filepath.Join(root, "docs", "adr")); err != nil {
		t.Errorf("adr create did not create docs/adr: %v", err)
	}
	assertFileContainsAll(t, filepath.Join(root, "docs", "adr", "index.md"),
		"# ADR Index",
		"ADR-001",
		"First Decision",
	)
}

func TestADRCreateWritesParseableRecord(t *testing.T) {
	root := t.TempDir()
	stdout, stderr, code := runCLI(t, "--root", root, "init")
	if code != 0 {
		t.Errorf("init exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
	}

	stdout, stderr, code = runCLI(t, "--root", root, "adr", "create", "Choose Storage Layout",
		"--description", "We need a durable storage decision.",
		"--status", "accepted",
		"--decision-makers", "Travis Ennis")
	if code != 0 || strings.TrimSpace(stdout) != "001" {
		t.Errorf("create stdout = %q, stderr = %q, code = %d", stdout, stderr, code)
	}

	path := filepath.Join(root, "docs", "adr", "001-choose-storage-layout.md")
	content := mustRead(t, path)
	assertContainsAll(t, content,
		"status: accepted",
		"date: ",
		"decision-makers: Travis Ennis",
		"# Choose Storage Layout",
		"## Context and Problem Statement",
		"We need a durable storage decision.",
		"## Decision Drivers",
		"## Decision Outcome",
	)
	adr, err := parseADR(path)
	if err != nil {
		t.Errorf("parse created ADR: %v\n%s", err, content)
	}
	if adr.ID != "001" || adr.Slug != "choose-storage-layout" || adr.Title != "Choose Storage Layout" {
		t.Errorf("created ADR identity = %#v", adr)
	}
}

func TestADRCreateRoundTripSpecialChars(t *testing.T) {
	root := t.TempDir()
	_, stderr, code := runCLI(t, "--root", root, "init")
	if code != 0 {
		t.Fatalf("init exit code = %d, stderr = %s", code, stderr)
	}

	// ADR with quoted value in decision-makers — should round-trip.
	stdout, stderr, code := runCLI(t, "--root", root, "adr", "create", "Quoted DM",
		"--decision-makers", `"Alice"`)
	if code != 0 {
		t.Fatalf("create exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
	}
	path := filepath.Join(root, "docs", "adr", "001-quoted-dm.md")
	adr, err := parseADR(path)
	if err != nil {
		t.Fatalf("parse created ADR: %v", err)
	}
	if adr.DecisionMakers != `"Alice"` {
		t.Errorf("decision-makers round-trip: got %q, want %q", adr.DecisionMakers, `"Alice"`)
	}

	// ADR with colon in decision-makers — should round-trip.
	stdout, stderr, code = runCLI(t, "--root", root, "adr", "create", "Colon DM",
		"--decision-makers", "Group: Team A")
	if code != 0 {
		t.Fatalf("create exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
	}
	path2 := filepath.Join(root, "docs", "adr", "002-colon-dm.md")
	adr2, err := parseADR(path2)
	if err != nil {
		t.Fatalf("parse created ADR: %v", err)
	}
	if adr2.DecisionMakers != "Group: Team A" {
		t.Errorf("decision-makers round-trip: got %q, want %q", adr2.DecisionMakers, "Group: Team A")
	}

	// Verify both ADRs appear in adr list without malformed warnings.
	_, stderr, code = runCLI(t, "--root", root, "adr", "list")
	if code != 0 {
		t.Errorf("adr list exit code = %d, stderr = %s", code, stderr)
	}
	if strings.Contains(stderr, "malformed") || strings.Contains(stderr, "skipped") {
		t.Errorf("adr list should not report malformed ADRs, stderr = %s", stderr)
	}
}

func TestADRCreateBodyFile(t *testing.T) {
	root := t.TempDir()
	stdout, stderr, code := runCLI(t, "--root", root, "init")
	if code != 0 {
		t.Errorf("init exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
	}

	bodyPath := filepath.Join(root, "body.md")
	body := "# Body File ADR\n\n## Context and Problem Statement\n\nCustom body.\n"
	if err := os.WriteFile(bodyPath, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	stdout, stderr, code = runCLI(t, "--root", root, "adr", "create", "Body File ADR", "--body-file", bodyPath)
	if code != 0 || strings.TrimSpace(stdout) != "001" {
		t.Errorf("create stdout = %q, stderr = %q, code = %d", stdout, stderr, code)
	}

	content := mustRead(t, filepath.Join(root, "docs", "adr", "001-body-file-adr.md"))
	if got := strings.Count(content, "# Body File ADR"); got != 1 {
		t.Errorf("expected one generated H1, got %d:\n%s", got, content)
	}
	assertContainsAll(t, content, "status: proposed", "## Context and Problem Statement", "Custom body.")
	assertNotContains(t, content, "Chosen option: TODO")
	assertSingleTrailingNewline(t, content)
}

// TestADRCreateEndsWithSingleNewline guards the file shape that Markdown lint
// enforces: docs/adr files are linted, so a trailing blank line fails
// `just docs-md-lint` with MD012 for every ADR ahm creates.
func TestADRCreateEndsWithSingleNewline(t *testing.T) {
	root := t.TempDir()
	stdout, stderr, code := runCLI(t, "--root", root, "init")
	if code != 0 {
		t.Errorf("init exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
	}

	bodyPath := filepath.Join(root, "body.md")
	body := "## Context and Problem Statement\n\nBody with trailing blanks.\n\n  \n"
	if err := os.WriteFile(bodyPath, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	stdout, stderr, code = runCLI(t, "--root", root, "adr", "create", "Trailing Newline", "--body-file", bodyPath)
	if code != 0 || strings.TrimSpace(stdout) != "001" {
		t.Errorf("create stdout = %q, stderr = %q, code = %d", stdout, stderr, code)
	}

	assertSingleTrailingNewline(t, mustRead(t, filepath.Join(root, "docs", "adr", "001-trailing-newline.md")))
}

func TestADRCreateBodyFileFromStdin(t *testing.T) {
	root := projectRoot(t)
	var installOut strings.Builder
	installer := app{opts: options{root: root}, out: &installOut}
	if err := installer.install(); err != nil {
		t.Fatal(err)
	}

	var out strings.Builder
	a := app{opts: options{root: root}, out: &out, in: strings.NewReader("## Context and Problem Statement\n\nFrom stdin.\n")}
	if err := a.adrCreateParsed(adrCreateArgs{title: "Stdin ADR", status: "proposed", bodyFile: "-"}); err != nil {
		t.Error(err)
	}
	if strings.TrimSpace(out.String()) != "001" {
		t.Errorf("create stdout = %q, want 001", out.String())
	}
	assertFileContainsAll(t, filepath.Join(root, "docs", "adr", "001-stdin-adr.md"), "From stdin.")
}

func TestADRCreateDryRun(t *testing.T) {
	root := t.TempDir()
	stdout, stderr, code := runCLI(t, "--root", root, "init")
	if code != 0 {
		t.Errorf("init exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
	}

	stdout, stderr, code = runCLI(t, "--root", root, "--dry-run", "adr", "create", "Preview ADR")
	if code != 0 {
		t.Errorf("dry-run exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
	}
	assertContainsAll(t, stdout, "create: ", "docs/adr/001-preview-adr.md", "id: 001")
	if _, err := os.Stat(filepath.Join(root, "docs", "adr", "001-preview-adr.md")); !os.IsNotExist(err) {
		t.Errorf("dry-run should not create ADR, err = %v", err)
	}
}

func TestADRCreateErrors(t *testing.T) {
	root := t.TempDir()
	stdout, stderr, code := runCLI(t, "--root", root, "init")
	if code != 0 {
		t.Errorf("init exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
	}

	tests := []struct {
		name string
		args []string
		code int
		want string
	}{
		{name: "empty title", args: []string{"adr", "create", "   "}, code: 2, want: "adr create requires a title"},
		{name: "unsupported status", args: []string{"adr", "create", "Bad Status", "--status", "doing"}, code: 2, want: `unsupported ADR status "doing"`},
		{name: "unreadable body file", args: []string{"adr", "create", "Missing Body", "--body-file", filepath.Join(root, "missing.md")}, code: 1, want: "reading ADR body from"},
		{name: "conflicting body inputs", args: []string{"adr", "create", "Conflict", "--description", "summary", "--body-file", filepath.Join(root, "missing.md")}, code: 2, want: "--body-file or --description"},
		{name: "title with newline", args: []string{"adr", "create", "Bad\ntitle"}, code: 2, want: "adr create title must not contain newlines"},
		{name: "title with CRLF", args: []string{"adr", "create", "Bad\r\ntitle"}, code: 2, want: "adr create title must not contain newlines"},
		{name: "decision-makers with newline", args: []string{"adr", "create", "Bad DM", "--decision-makers", "Travis\nAlice"}, code: 2, want: "adr create decision-makers must not contain newlines"},
		{name: "decision-makers pipe block scalar", args: []string{"adr", "create", "Pipe DM", "--decision-makers", "| Alice"}, code: 2, want: "unsupported block scalar in front matter field"},
		{name: "decision-makers gt block scalar", args: []string{"adr", "create", "Gt DM", "--decision-makers", "> Bob"}, code: 2, want: "unsupported block scalar in front matter field"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, stderr, code := runCLI(t, append([]string{"--root", root}, tt.args...)...)
			if code != tt.code {
				t.Errorf("exit code = %d, stderr = %s", code, stderr)
			}
			if !strings.Contains(stderr, tt.want) {
				t.Errorf("stderr = %q, want %q", stderr, tt.want)
			}
		})
	}

	bodyPath := filepath.Join(root, "empty.md")
	if err := os.WriteFile(bodyPath, []byte("   \n\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, stderr, code = runCLI(t, "--root", root, "adr", "create", "Empty Body", "--body-file", bodyPath)
	if code != 2 {
		t.Errorf("exit code = %d, stderr = %s", code, stderr)
	}
	if !strings.Contains(stderr, "is empty") {
		t.Errorf("stderr = %q, want empty body error", stderr)
	}
}

func TestADRNextMatchesCreateAllocation(t *testing.T) {
	root := projectRoot(t)
	writeADRRecord(t, root, "001-first.md", "001")
	writeADRRecord(t, root, "002-second.md", "002")
	before := snapshotTree(t, root)

	stdout, stderr, code := runCLI(t, "--root", root, "adr", "next")
	if code != 0 || strings.TrimSpace(stdout) != "003" {
		t.Fatalf("adr next stdout = %q, stderr = %q, code = %d, want 003", stdout, stderr, code)
	}
	if strings.TrimSpace(stderr) != "" {
		t.Errorf("adr next stderr = %q, want empty", stderr)
	}
	assertTreeUnchanged(t, root, before)

	stdout, stderr, code = runCLI(t, "--root", root, "--plain", "adr", "next")
	if code != 0 {
		t.Fatalf("plain adr next exit code = %d, stderr = %s", code, stderr)
	}
	if got := strings.TrimSpace(stdout); got != `{"id":"003","max_existing":2,"source":"current","warnings":[]}` {
		t.Errorf("plain adr next = %q", got)
	}

	stdout, stderr, code = runCLI(t, "--root", root, "--json", "adr", "next")
	if code != 0 {
		t.Fatalf("json adr next exit code = %d, stderr = %s", code, stderr)
	}
	assertContainsAll(t, stdout, `"id": "003"`, `"max_existing": 2`, `"source": "current"`, `"warnings": []`)

	stdout, stderr, code = runCLI(t, "--root", root, "adr", "create", "Next Decision")
	if code != 0 || strings.TrimSpace(stdout) != "003" {
		t.Fatalf("adr create stdout = %q, stderr = %q, code = %d, want 003", stdout, stderr, code)
	}
	assertFileContainsAll(t, filepath.Join(root, "docs", "adr", "003-next-decision.md"), "# Next Decision")
}

func TestADRNextMinFloor(t *testing.T) {
	root := projectRoot(t)
	writeADRRecord(t, root, "001-first.md", "001")
	writeADRRecord(t, root, "002-second.md", "002")

	tests := []struct {
		min  string
		want string
	}{
		{min: "0", want: "003"},
		{min: "1", want: "003"},
		{min: "2", want: "003"},
		{min: "3", want: "003"},
		{min: "4", want: "004"},
		{min: "10", want: "010"},
		{min: "060", want: "060"},
	}
	for _, tt := range tests {
		t.Run("min "+tt.min, func(t *testing.T) {
			stdout, stderr, code := runCLI(t, "--root", root, "adr", "next", "--min", tt.min)
			if code != 0 || strings.TrimSpace(stdout) != tt.want {
				t.Errorf("adr next --min %s stdout = %q, stderr = %q, code = %d, want %s", tt.min, stdout, stderr, code, tt.want)
			}
		})
	}

	stdout, stderr, code := runCLI(t, "--root", root, "--json", "adr", "next", "--min", "10")
	if code != 0 {
		t.Fatalf("json adr next --min exit code = %d, stderr = %s", code, stderr)
	}
	assertContainsAll(t, stdout, `"id": "010"`, `"max_existing": 2`, `"source": "min"`)

	stdout, stderr, code = runCLI(t, "--root", root, "adr", "create", "Floor Decision", "--min", "10")
	if code != 0 || strings.TrimSpace(stdout) != "010" {
		t.Fatalf("adr create --min stdout = %q, stderr = %q, code = %d, want 010", stdout, stderr, code)
	}
	assertFileContainsAll(t, filepath.Join(root, "docs", "adr", "010-floor-decision.md"), "# Floor Decision")

	stdout, stderr, code = runCLI(t, "--root", root, "--dry-run", "adr", "create", "Padded Floor", "--min", "060")
	if code != 0 {
		t.Fatalf("padded --min dry-run exit code = %d, stderr = %s", code, stderr)
	}
	assertContainsAll(t, stdout, "060-padded-floor.md", "id: 060")

	stdout, stderr, code = runCLI(t, "--root", root, "adr", "next")
	if code != 0 || strings.TrimSpace(stdout) != "011" {
		t.Errorf("adr next after floored create = %q, stderr = %q, code = %d, want 011", stdout, stderr, code)
	}

	for _, min := range []string{"-1", "1000"} {
		_, stderr, code = runCLI(t, "--root", root, "adr", "next", "--min", min)
		if code != 2 {
			t.Errorf("adr next --min %s exit code = %d, want 2", min, code)
		}
		assertContainsAll(t, stderr, "--min must be between 0 and 999")
	}
}

func TestADRCreateMinRefusesExistingID(t *testing.T) {
	root := projectRoot(t)
	writeADRFile(t, root, "005-Existing.md", "# Not an ADR record\n")

	stdout, stderr, code := runCLI(t, "--root", root, "adr", "next", "--min", "5")
	if code != 0 || strings.TrimSpace(stdout) != "005" {
		t.Fatalf("adr next --min 5 stdout = %q, stderr = %q, code = %d", stdout, stderr, code)
	}
	assertContainsAll(t, stderr, "warning:", "adr id 005 is already used by docs/adr/005-Existing.md")

	_, stderr, code = runCLI(t, "--root", root, "adr", "create", "Conflicting Decision", "--min", "5")
	if code != 1 {
		t.Fatalf("adr create --min conflict exit code = %d, stderr = %s", code, stderr)
	}
	assertContainsAll(t, stderr,
		"adr id 005 already exists at docs/adr/005-Existing.md",
		"rename or remove the claimed file",
		"higher --min",
	)
	if _, err := os.Stat(filepath.Join(root, "docs", "adr", "005-conflicting-decision.md")); !os.IsNotExist(err) {
		t.Errorf("conflict created a record: %v", err)
	}
}

func TestADRNextAllWorktrees(t *testing.T) {
	root := newGitRepo(t)
	writeAHMConfig(t, root)
	writeADRRecord(t, root, "001-main.md", "001")
	writeADRRecord(t, root, "002-main.md", "002")
	writeFile(t, filepath.Join(root, "README.md"), "# Repository\n")
	git(t, root, "add", "-A")
	git(t, root, "commit", "-qm", "initial")

	linked := filepath.Join(t.TempDir(), "linked")
	git(t, root, "worktree", "add", "-q", "-b", "linked", linked)
	writeADRRecord(t, linked, "007-linked.md", "007")

	t.Run("current checkout only", func(t *testing.T) {
		stdout, stderr, code := runCLI(t, "--root", root, "--json", "adr", "next")
		if code != 0 {
			t.Fatalf("adr next exit code = %d, stderr = %s", code, stderr)
		}
		report := decodeADRNextReport(t, stdout)
		if report.ID != "003" || report.MaxExisting != 2 || report.Source != "current" {
			t.Errorf("adr next = %#v, want id 003, max 2, source current", report)
		}
	})

	t.Run("includes linked worktree", func(t *testing.T) {
		before := snapshotTree(t, linked)
		stdout, stderr, code := runCLI(t, "--root", root, "--json", "adr", "next", "--all-worktrees")
		if code != 0 {
			t.Fatalf("adr next --all-worktrees exit code = %d, stderr = %s", code, stderr)
		}
		report := decodeADRNextReport(t, stdout)
		if report.ID != "008" || report.MaxExisting != 7 {
			t.Errorf("adr next --all-worktrees = %#v, want id 008, max 7", report)
		}
		if canonicalTestPath(t, report.Source) != canonicalTestPath(t, linked) {
			t.Errorf("source = %q, want worktree %q", report.Source, linked)
		}
		if len(report.Warnings) != 0 {
			t.Errorf("warnings = %v, want none", report.Warnings)
		}
		assertTreeUnchanged(t, linked, before)
	})

	t.Run("linked worktree is current", func(t *testing.T) {
		stdout, stderr, code := runCLI(t, "--root", linked, "--json", "adr", "next", "--all-worktrees")
		if code != 0 {
			t.Fatalf("adr next from linked worktree exit code = %d, stderr = %s", code, stderr)
		}
		report := decodeADRNextReport(t, stdout)
		if report.ID != "008" || report.MaxExisting != 7 || report.Source != "current" {
			t.Errorf("linked worktree allocation = %#v, want id 008, max 7, source current", report)
		}
	})

	t.Run("dry run reports worktree allocation", func(t *testing.T) {
		stdout, stderr, code := runCLI(t, "--root", root, "--dry-run", "adr", "create", "Worktree Preview", "--all-worktrees", "--min", "20")
		if code != 0 {
			t.Fatalf("dry-run create exit code = %d, stderr = %s", code, stderr)
		}
		assertContainsAll(t, stdout, "020-worktree-preview.md", "id: 020")
		if _, err := os.Stat(filepath.Join(root, "docs", "adr", "020-worktree-preview.md")); !os.IsNotExist(err) {
			t.Errorf("dry run wrote the ADR: %v", err)
		}
	})

	t.Run("create uses worktree allocation", func(t *testing.T) {
		stdout, stderr, code := runCLI(t, "--root", root, "adr", "create", "Linked Decision", "--all-worktrees")
		if code != 0 || strings.TrimSpace(stdout) != "008" {
			t.Fatalf("adr create --all-worktrees stdout = %q, stderr = %q, code = %d, want 008", stdout, stderr, code)
		}
		assertFileContainsAll(t, filepath.Join(root, "docs", "adr", "008-linked-decision.md"), "# Linked Decision")
	})
}

func TestADRNextAllWorktreesWarnsAndSkipsMissing(t *testing.T) {
	root := newGitRepo(t)
	writeAHMConfig(t, root)
	writeFile(t, filepath.Join(root, "README.md"), "# Repository\n")
	git(t, root, "add", "-A")
	git(t, root, "commit", "-qm", "initial")

	good := filepath.Join(t.TempDir(), "good")
	git(t, root, "worktree", "add", "-q", "-b", "good", good)
	writeADRRecord(t, good, "006-good.md", "006")

	gone := filepath.Join(t.TempDir(), "gone")
	git(t, root, "worktree", "add", "-q", "-b", "gone", gone)
	if err := os.RemoveAll(gone); err != nil {
		t.Fatal(err)
	}

	broken := filepath.Join(t.TempDir(), "broken")
	git(t, root, "worktree", "add", "-q", "-b", "broken", broken)
	writeFile(t, filepath.Join(broken, "docs", "adr"), "not a directory\n")

	stdout, stderr, code := runCLI(t, "--root", root, "--json", "adr", "next", "--all-worktrees")
	if code != 0 {
		t.Fatalf("adr next --all-worktrees exit code = %d, stderr = %s", code, stderr)
	}
	report := decodeADRNextReport(t, stdout)
	if report.ID != "007" || report.MaxExisting != 6 {
		t.Errorf("adr next = %#v, want id 007, max 6 from the readable worktree", report)
	}
	if len(report.Warnings) != 2 {
		t.Fatalf("warnings = %v, want one missing and one unreadable worktree warning", report.Warnings)
	}
	for _, name := range []string{filepath.Base(gone), filepath.Base(broken)} {
		found := false
		for _, warning := range report.Warnings {
			if strings.Contains(warning, "skipping worktree") && strings.Contains(warning, name) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("warnings = %v, want one warning naming %s", report.Warnings, name)
		}
	}
	if got := strings.Count(stderr, "warning:"); got != 2 {
		t.Errorf("stderr warning count = %d, stderr = %s", got, stderr)
	}
	assertContainsAll(t, stderr, "skipping worktree", filepath.Base(gone), filepath.Base(broken))
}

func TestADRNextAllWorktreesRequiresGitRepository(t *testing.T) {
	root := projectRoot(t)
	for _, args := range [][]string{
		{"--root", root, "adr", "next", "--all-worktrees"},
		{"--root", root, "adr", "create", "No Git", "--all-worktrees"},
	} {
		_, stderr, code := runCLI(t, args...)
		if code != 1 {
			t.Errorf("%v exit code = %d, want 1", args, code)
		}
		assertContainsAll(t, stderr, "--all-worktrees requires a Git repository")
	}
	if _, err := os.Stat(filepath.Join(root, "docs", "adr")); !os.IsNotExist(err) {
		t.Errorf("failed allocation created docs/adr: %v", err)
	}
}

func writeADRRecord(t *testing.T, root string, name string, id string) {
	t.Helper()
	writeADRFile(t, root, name, "---\nstatus: proposed\ndate: 2026-06-01\n---\n# ADR "+id+"\n\nBody.\n")
}

func decodeADRNextReport(t *testing.T, stdout string) adrAllocationReport {
	t.Helper()
	var report adrAllocationReport
	if err := json.Unmarshal([]byte(stdout), &report); err != nil {
		t.Fatalf("decode adr next report: %v\n%s", err, stdout)
	}
	return report
}

func TestADRCreateDefaultRefusesMalformedClaim(t *testing.T) {
	root := projectRoot(t)
	writeADRRecord(t, root, "001-first.md", "001")
	writeADRFile(t, root, "002_notes.md", "not an ADR record\n")

	_, stderr, code := runCLI(t, "--root", root, "adr", "create", "New Thing")
	if code != 1 {
		t.Fatalf("adr create exit code = %d, stderr = %s", code, stderr)
	}
	assertContainsAll(t, stderr, "adr id 002 already exists at docs/adr/002_notes.md", "higher --min")
	if _, err := os.Stat(filepath.Join(root, "docs", "adr", "002-new-thing.md")); !os.IsNotExist(err) {
		t.Errorf("default conflict created a record: %v", err)
	}
}

func TestADRAllocationExhaustedAt999(t *testing.T) {
	root := projectRoot(t)
	writeADRRecord(t, root, "999-last.md", "999")

	stdout, stderr, code := runCLI(t, "--root", root, "adr", "next")
	if code != 1 {
		t.Fatalf("adr next at 999 exit code = %d, stdout = %q, stderr = %s", code, stdout, stderr)
	}
	if strings.TrimSpace(stdout) != "" {
		t.Errorf("adr next at 999 stdout = %q, want empty", stdout)
	}
	assertContainsAll(t, stderr, "ADR numbering space is exhausted", "1000", "000-999")

	stdout, stderr, code = runCLI(t, "--root", root, "adr", "create", "Overflow")
	if code != 1 {
		t.Fatalf("adr create at 999 exit code = %d, stderr = %s", code, stderr)
	}
	if strings.TrimSpace(stdout) != "" {
		t.Errorf("adr create at 999 stdout = %q, want empty", stdout)
	}
	assertContainsAll(t, stderr, "ADR numbering space is exhausted")
	if files, err := filepath.Glob(filepath.Join(root, "docs", "adr", "1000-*")); err != nil || len(files) != 0 {
		t.Errorf("exhausted allocation wrote files %v (err %v)", files, err)
	}

	root = projectRoot(t)
	stdout, stderr, code = runCLI(t, "--root", root, "adr", "create", "Last ID", "--min", "999")
	if code != 0 || strings.TrimSpace(stdout) != "999" {
		t.Fatalf("adr create --min 999 stdout = %q, stderr = %q, code = %d", stdout, stderr, code)
	}
	_, stderr, code = runCLI(t, "--root", root, "adr", "next")
	if code != 1 {
		t.Errorf("adr next after 999 exit code = %d, stderr = %s", code, stderr)
	}
	assertContainsAll(t, stderr, "ADR numbering space is exhausted")

	_, stderr, code = runCLI(t, "--root", root, "adr", "create", "Overflow Min", "--min", "999")
	if code != 1 {
		t.Errorf("adr create --min 999 after 999 exit code = %d, stderr = %s", code, stderr)
	}
	assertContainsAll(t, stderr, "ADR numbering space is exhausted")

	for _, min := range []string{"abc", "1.5", ""} {
		_, stderr, code = runCLI(t, "--root", root, "adr", "next", "--min", min)
		if code != 2 {
			t.Errorf("adr next --min %q exit code = %d, want 2", min, code)
		}
		if strings.TrimSpace(stderr) == "" {
			t.Errorf("adr next --min %q reported no usage error", min)
		}
	}
}

func TestADRNextAllWorktreesSeesMainFromLinked(t *testing.T) {
	root := newGitRepo(t)
	writeAHMConfig(t, root)
	writeADRRecord(t, root, "001-main.md", "001")
	writeFile(t, filepath.Join(root, "README.md"), "# Repository\n")
	git(t, root, "add", "-A")
	git(t, root, "commit", "-qm", "initial")

	linked := filepath.Join(t.TempDir(), "linked")
	git(t, root, "worktree", "add", "-q", "-b", "linked", linked)
	writeADRRecord(t, root, "009-main-high.md", "009")
	writeADRRecord(t, linked, "002-linked.md", "002")

	stdout, stderr, code := runCLI(t, "--root", linked, "--json", "adr", "next", "--all-worktrees")
	if code != 0 {
		t.Fatalf("adr next from linked exit code = %d, stderr = %s", code, stderr)
	}
	report := decodeADRNextReport(t, stdout)
	if report.ID != "010" || report.MaxExisting != 9 {
		t.Errorf("adr next from linked = %#v, want id 010, max 9", report)
	}
	if canonicalTestPath(t, report.Source) != canonicalTestPath(t, root) {
		t.Errorf("source = %q, want the main worktree %q", report.Source, root)
	}

	claim := filepath.Join(root, "docs", "adr", "010_notes.md")
	writeADRFile(t, root, "010_notes.md", "not an ADR record\n")
	claimPath := filepath.ToSlash(canonicalTestPath(t, claim))

	stdout, stderr, code = runCLI(t, "--root", linked, "adr", "next", "--all-worktrees", "--min", "10")
	if code != 0 || strings.TrimSpace(stdout) != "010" {
		t.Fatalf("adr next with cross-worktree claim stdout = %q, stderr = %q, code = %d", stdout, stderr, code)
	}
	assertContainsAll(t, stderr, "warning:", "adr id 010 is already used by "+claimPath)

	_, stderr, code = runCLI(t, "--root", linked, "adr", "create", "Cross Conflict", "--all-worktrees", "--min", "10")
	if code != 1 {
		t.Fatalf("cross-worktree conflict exit code = %d, stderr = %s", code, stderr)
	}
	assertContainsAll(t, stderr, "adr id 010 already exists at "+claimPath, "higher --min")
	if _, err := os.Stat(filepath.Join(linked, "docs", "adr", "010-cross-conflict.md")); !os.IsNotExist(err) {
		t.Errorf("cross-worktree conflict created a record: %v", err)
	}
}

func canonicalTestPath(t *testing.T, path string) string {
	t.Helper()
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatalf("resolve %s: %v", path, err)
	}
	return filepath.Clean(resolved)
}

func TestADRListOutputModesAndStatusFiltering(t *testing.T) {
	root := t.TempDir()
	writeADRFile(t, root, "001-legacy-decision.md", "# ADR 001: Legacy Decision\n\n**Status:** Accepted\n**Date:** 2026-06-01\n\n## Context\n\nLegacy body.\n")
	writeADRFile(t, root, "002-proposed-decision.md", "---\nstatus: proposed\ndate: 2026-06-02\n---\n# Proposed Decision\n\nBody.\n")
	writeADRFile(t, root, "003-superseded-decision.md", "---\nstatus: superseded by ADR-004\ndate: 2026-06-03\n---\n# Superseded Decision\n\nBody.\n")

	t.Run("text", func(t *testing.T) {
		stdout, stderr, code := runCLI(t, "--root", root, "adr", "list")
		if code != 0 {
			t.Errorf("list exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
		}
		assertContainsAll(t, stdout,
			"001 [Accepted] 2026-06-01 Legacy Decision",
			"002 [proposed] 2026-06-02 Proposed Decision",
			"003 [superseded by ADR-004] 2026-06-03 Superseded Decision",
		)
	})

	t.Run("plain", func(t *testing.T) {
		stdout, stderr, code := runCLI(t, "--root", root, "--plain", "adr", "list", "--status", "proposed")
		if code != 0 {
			t.Errorf("list exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
		}
		got := strings.TrimSpace(stdout)
		assertContainsAll(t, got, `"id":"002"`, `"title":"Proposed Decision"`, `"status":"proposed"`, `"date":"2026-06-02"`)
		assertNotContains(t, got, "Legacy Decision", "Superseded Decision")
	})

	t.Run("json superseded prefix", func(t *testing.T) {
		stdout, stderr, code := runCLI(t, "--root", root, "--json", "adr", "list", "--status", "superseded")
		if code != 0 {
			t.Errorf("list exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
		}
		assertContainsAll(t, stdout,
			`"id": "003"`,
			`"title": "Superseded Decision"`,
			`"status": "superseded by ADR-004"`,
		)
		assertNotContains(t, stdout, "Legacy Decision", "Proposed Decision")
	})
}

func TestADRShowOutputModes(t *testing.T) {
	root := t.TempDir()
	writeADRFile(t, root, "009-madr-adr-management.md", "---\nstatus: accepted\ndate: 2026-06-14\n---\n# MADR ADR Management\n\n## Context\n\nBody.\n")

	t.Run("text prints markdown", func(t *testing.T) {
		stdout, stderr, code := runCLI(t, "--root", root, "adr", "show", "9")
		if code != 0 {
			t.Errorf("show exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
		}
		assertContainsAll(t, stdout, "status: accepted", "# MADR ADR Management", "## Context")
	})

	t.Run("plain prints compact json", func(t *testing.T) {
		stdout, stderr, code := runCLI(t, "--root", root, "--plain", "adr", "show", "009-madr-adr-management")
		if code != 0 {
			t.Errorf("show exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
		}
		got := strings.TrimSpace(stdout)
		assertContainsAll(t, got, `"ID":"009"`, `"Title":"MADR ADR Management"`, `"Status":"accepted"`)
		assertNotContains(t, got, "\n  ")
	})

	t.Run("json prints parsed record", func(t *testing.T) {
		stdout, stderr, code := runCLI(t, "--root", root, "--json", "adr", "show", "009")
		if code != 0 {
			t.Errorf("show exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
		}
		assertContainsAll(t, stdout, `"ID": "009"`, `"Title": "MADR ADR Management"`, `"Status": "accepted"`)
	})
}

func TestADRListAndShowReportUnreadablePath(t *testing.T) {
	tests := []struct {
		name    string
		blocked string
		args    []string
		want    string
	}{
		{name: "list docs ancestor", blocked: "docs", args: []string{"adr", "list"}, want: "reading docs: not a directory"},
		{name: "list json docs ancestor", blocked: "docs", args: []string{"--json", "adr", "list"}, want: "reading docs: not a directory"},
		{name: "list adr path", blocked: filepath.Join("docs", "adr"), args: []string{"adr", "list"}, want: "reading docs/adr: not a directory"},
		{name: "show docs ancestor", blocked: "docs", args: []string{"adr", "show", "001"}, want: "reading docs: not a directory"},
		{name: "show json docs ancestor", blocked: "docs", args: []string{"--json", "adr", "show", "001"}, want: "reading docs: not a directory"},
		{name: "show adr path", blocked: filepath.Join("docs", "adr"), args: []string{"adr", "show", "001"}, want: "reading docs/adr: not a directory"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			writeFile(t, filepath.Join(root, tt.blocked), "not a directory\n")
			stdout, stderr, code := runCLI(t, append([]string{"--root", root}, tt.args...)...)
			if code != 1 {
				t.Errorf("exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
			}
			if stdout != "" {
				t.Errorf("stdout = %q, want empty", stdout)
			}
			assertContainsAll(t, stderr, tt.want)
			assertNotContains(t, stderr, "some ADR files could not be parsed and were skipped")
		})
	}
}

func TestADRListAndShowReportUnreadableRecordFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file permissions do not make a file unreadable on Windows")
	}
	if os.Geteuid() == 0 {
		t.Skip("test relies on filesystem permissions; root bypasses them")
	}
	root := t.TempDir()
	writeADRFile(t, root, "001-good-decision.md", "---\nstatus: accepted\ndate: 2026-06-01\n---\n# Good Decision\n\nBody.\n")
	writeADRFile(t, root, "002-unreadable-decision.md", "---\nstatus: proposed\ndate: 2026-06-02\n---\n# Unreadable Decision\n\nBody.\n")
	writeADRFile(t, root, "003-also-unreadable.md", "---\nstatus: proposed\ndate: 2026-06-03\n---\n# Also Unreadable\n\nBody.\n")
	for _, name := range []string{"002-unreadable-decision.md", "003-also-unreadable.md"} {
		path := filepath.Join(root, "docs", "adr", name)
		if err := os.Chmod(path, 0o000); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(path, 0o600) })
	}

	t.Run("list warns with the path error", func(t *testing.T) {
		stdout, stderr, code := runCLI(t, "--root", root, "adr", "list")
		if code != 0 {
			t.Errorf("exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
		}
		assertContainsAll(t, stdout, "001 [accepted] 2026-06-01 Good Decision")
		assertContainsAll(t, stderr,
			"warning: reading docs/adr/002-unreadable-decision.md:",
			"warning: reading docs/adr/003-also-unreadable.md:",
		)
		assertNotContains(t, stderr, "some ADR files could not be parsed and were skipped")
	})

	t.Run("show valid record warns with the path error", func(t *testing.T) {
		stdout, stderr, code := runCLI(t, "--root", root, "adr", "show", "001")
		if code != 0 {
			t.Errorf("exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
		}
		assertContainsAll(t, stdout, "# Good Decision")
		assertContainsAll(t, stderr, "warning: reading docs/adr/002-unreadable-decision.md:")
		assertNotContains(t, stderr, "some ADR files could not be parsed and were skipped")
	})

	t.Run("show unreadable record returns the path error", func(t *testing.T) {
		stdout, stderr, code := runCLI(t, "--root", root, "adr", "show", "002")
		if code != 1 {
			t.Errorf("exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
		}
		if stdout != "" {
			t.Errorf("stdout = %q, want empty", stdout)
		}
		assertContainsAll(t, stderr,
			"warning: reading docs/adr/003-also-unreadable.md:",
			"error: reading docs/adr/002-unreadable-decision.md:",
		)
		assertNotContains(t, stderr,
			"warning: reading docs/adr/002-unreadable-decision.md",
			"some ADR files could not be parsed and were skipped",
			`ADR "002" not found`,
		)
	})

	t.Run("show json unreadable record returns the path error", func(t *testing.T) {
		stdout, stderr, code := runCLI(t, "--root", root, "--json", "adr", "show", "002")
		if code != 1 {
			t.Errorf("exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
		}
		if stdout != "" {
			t.Errorf("stdout = %q, want empty", stdout)
		}
		assertContainsAll(t, stderr, "error: reading docs/adr/002-unreadable-decision.md:")
		assertNotContains(t, stderr,
			"some ADR files could not be parsed and were skipped",
			`ADR "002" not found`,
		)
	})
}

func TestADRMutatingCommandsReportUnreadablePath(t *testing.T) {
	tests := []struct {
		name    string
		blocked string
		args    []string
		want    string
	}{
		{name: "create docs ancestor", blocked: "docs", args: []string{"adr", "create", "Decision"}, want: "reading docs: not a directory"},
		{name: "create adr path", blocked: filepath.Join("docs", "adr"), args: []string{"adr", "create", "Decision"}, want: "reading docs/adr: not a directory"},
		{name: "supersede docs ancestor", blocked: "docs", args: []string{"adr", "supersede", "001", "--by", "002"}, want: "reading docs: not a directory"},
		{name: "supersede adr path", blocked: filepath.Join("docs", "adr"), args: []string{"adr", "supersede", "001", "--by", "002"}, want: "reading docs/adr: not a directory"},
		{name: "accept docs ancestor", blocked: "docs", args: []string{"adr", "accept", "001"}, want: "reading docs: not a directory"},
		{name: "accept adr path", blocked: filepath.Join("docs", "adr"), args: []string{"adr", "accept", "001"}, want: "reading docs/adr: not a directory"},
		{name: "reject adr path", blocked: filepath.Join("docs", "adr"), args: []string{"adr", "reject", "001"}, want: "reading docs/adr: not a directory"},
		{name: "deprecate adr path", blocked: filepath.Join("docs", "adr"), args: []string{"adr", "deprecate", "001"}, want: "reading docs/adr: not a directory"},
		{name: "propose adr path", blocked: filepath.Join("docs", "adr"), args: []string{"adr", "propose", "001"}, want: "reading docs/adr: not a directory"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			writeFile(t, filepath.Join(root, tt.blocked), "not a directory\n")
			stdout, stderr, code := runCLI(t, append([]string{"--root", root}, tt.args...)...)
			if code != 1 {
				t.Errorf("exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
			}
			if stdout != "" {
				t.Errorf("stdout = %q, want empty", stdout)
			}
			assertContainsAll(t, stderr, tt.want)
			assertNotContains(t, stderr,
				"some ADR files could not be parsed and were skipped",
				`not found`,
			)
		})
	}
}

func TestADRMutatingCommandsReportUnreadableRecordFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file permissions do not make a file unreadable on Windows")
	}
	if os.Geteuid() == 0 {
		t.Skip("test relies on filesystem permissions; root bypasses them")
	}
	const unreadable = "docs/adr/003-unreadable-decision.md"
	newRoot := func(t *testing.T) string {
		t.Helper()
		root := t.TempDir()
		if _, stderr, code := runCLI(t, "--root", root, "init"); code != 0 {
			t.Fatalf("init exit code = %d, stderr = %s", code, stderr)
		}
		writeADRFile(t, root, "001-old-decision.md", "---\nstatus: accepted\ndate: 2026-06-01\n---\n# Old Decision\n\nBody.\n")
		writeADRFile(t, root, "002-new-decision.md", "---\nstatus: accepted\ndate: 2026-06-02\n---\n# New Decision\n\nBody.\n")
		writeADRFile(t, root, "003-unreadable-decision.md", "---\nstatus: accepted\ndate: 2026-06-03\n---\n# Unreadable Decision\n\nBody.\n")
		path := filepath.Join(root, filepath.FromSlash(unreadable))
		if err := os.Chmod(path, 0o000); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(path, 0o600) })
		return root
	}

	for _, command := range []string{"accept", "reject", "deprecate", "propose"} {
		t.Run(command+" requested unreadable record", func(t *testing.T) {
			root := newRoot(t)
			stdout, stderr, code := runCLI(t, "--root", root, "adr", command, "003")
			if code != 1 {
				t.Errorf("exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
			}
			if stdout != "" {
				t.Errorf("stdout = %q, want empty", stdout)
			}
			assertContainsAll(t, stderr, "error: reading "+unreadable+":")
			assertNotContains(t, stderr,
				"warning: reading "+unreadable,
				"some ADR files could not be parsed and were skipped",
				`not found`,
			)
		})
	}

	t.Run("supersede requested old record", func(t *testing.T) {
		root := newRoot(t)
		stdout, stderr, code := runCLI(t, "--root", root, "adr", "supersede", "003", "--by", "002")
		if code != 1 {
			t.Errorf("exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
		}
		if stdout != "" {
			t.Errorf("stdout = %q, want empty", stdout)
		}
		assertContainsAll(t, stderr, "error: reading "+unreadable+":")
		assertNotContains(t, stderr,
			"warning: reading "+unreadable,
			"some ADR files could not be parsed and were skipped",
			`not found`,
		)
	})

	t.Run("supersede requested replacement", func(t *testing.T) {
		root := newRoot(t)
		oldPath := filepath.Join(root, "docs", "adr", "001-old-decision.md")
		before := mustRead(t, oldPath)
		stdout, stderr, code := runCLI(t, "--root", root, "adr", "supersede", "001", "--by", "003")
		if code != 1 {
			t.Errorf("exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
		}
		if stdout != "" {
			t.Errorf("stdout = %q, want empty", stdout)
		}
		if after := mustRead(t, oldPath); after != before {
			t.Errorf("old ADR changed on fatal replacement error:\nbefore: %q\nafter:  %q", before, after)
		}
		assertContainsAll(t, stderr, "error: reading "+unreadable+":")
		assertNotContains(t, stderr,
			"warning: reading "+unreadable,
			"some ADR files could not be parsed and were skipped",
			`not found`,
		)
	})

	assertOneUnreadableWarning := func(t *testing.T, stderr string) {
		t.Helper()
		assertContainsAll(t, stderr, "warning: reading "+unreadable+":")
		if got := strings.Count(stderr, "warning: reading "+unreadable+":"); got != 1 {
			t.Errorf("unreadable warning count = %d, want 1; stderr = %s", got, stderr)
		}
		assertNotContains(t, stderr, "some ADR files could not be parsed and were skipped")
	}

	t.Run("lifecycle warns about unrelated unreadable record", func(t *testing.T) {
		root := newRoot(t)
		stdout, stderr, code := runCLI(t, "--root", root, "adr", "deprecate", "001")
		if code != 0 {
			t.Errorf("exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
		}
		assertContainsAll(t, stdout, "001 -> deprecated")
		assertOneUnreadableWarning(t, stderr)
	})

	t.Run("supersede warns about unrelated unreadable record", func(t *testing.T) {
		root := newRoot(t)
		stdout, stderr, code := runCLI(t, "--root", root, "adr", "supersede", "001", "--by", "002")
		if code != 0 {
			t.Errorf("exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
		}
		assertContainsAll(t, stdout, "001 -> superseded by ADR-002")
		assertOneUnreadableWarning(t, stderr)
	})

	t.Run("create warns about unrelated unreadable record", func(t *testing.T) {
		root := newRoot(t)
		stdout, stderr, code := runCLI(t, "--root", root, "adr", "create", "Another Decision")
		if code != 0 {
			t.Errorf("exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
		}
		assertContainsAll(t, stdout, "004")
		assertOneUnreadableWarning(t, stderr)
	})

	t.Run("unreadable duplicate reports its path over not found", func(t *testing.T) {
		root := t.TempDir()
		if _, stderr, code := runCLI(t, "--root", root, "init"); code != 0 {
			t.Fatalf("init exit code = %d, stderr = %s", code, stderr)
		}
		writeADRFile(t, root, "001-a-malformed.md", "---\nstatus: proposed\n# Missing close\n")
		writeADRFile(t, root, "001-z-unreadable.md", "---\nstatus: proposed\ndate: 2026-06-03\n---\n# Unreadable\n\nBody.\n")
		path := filepath.Join(root, "docs", "adr", "001-z-unreadable.md")
		if err := os.Chmod(path, 0o000); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(path, 0o600) })

		_, stderr, code := runCLI(t, "--root", root, "adr", "accept", "001")
		if code != 1 {
			t.Errorf("exit code = %d, stderr = %s", code, stderr)
		}
		assertContainsAll(t, stderr, "error: reading docs/adr/001-z-unreadable.md:")
		assertNotContains(t, stderr, `ADR "001" not found`)
	})
}

func TestADRStatusCommandsRewriteOnlyFrontMatter(t *testing.T) {
	root := t.TempDir()
	stdout, stderr, code := runCLI(t, "--root", root, "init")
	if code != 0 {
		t.Errorf("init exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
	}
	path := filepath.Join(root, "docs", "adr", "001-status-decision.md")
	body := "# Status Decision\n\n## Context\n\nBody with trailing spaces.  \n\n## More Information\n\n- Keep this.\n"
	writeADRFile(t, root, "001-status-decision.md", "---\nstatus: proposed\ndate: 2000-01-01\nsource: hand-authored\n---\n"+body)

	stdout, stderr, code = runCLI(t, "--root", root, "adr", "accept", "001")
	if code != 0 {
		t.Errorf("accept exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
	}
	assertContainsAll(t, stdout, "001 -> accepted")
	content := mustRead(t, path)
	assertContainsAll(t, content, "status: accepted", "date: ")
	assertNotContains(t, content, "date: 2000-01-01")
	if got := bodyAfterRawFrontMatter(t, content); got != body {
		t.Errorf("body changed\ngot:\n%q\nwant:\n%q", got, body)
	}
}

func TestADRStatusCommandNoOpPreservesFileAndReportsUnchanged(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want []string
	}{
		{name: "text", args: nil, want: []string{"001 already accepted"}},
		{name: "json", args: []string{"--json"}, want: []string{`"adr": "001"`, `"status": "accepted"`, `"date": "2000-01-01"`, `"changed": false`}},
		{name: "plain", args: []string{"--plain"}, want: []string{`"adr":"001"`, `"status":"accepted"`, `"date":"2000-01-01"`, `"changed":false`}},
		{name: "dry-run", args: []string{"--dry-run"}, want: []string{"adr: 001", "status: accepted", "date: 2000-01-01", "changed: false"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "docs", "adr", "001-accepted.md")
			writeADRFile(t, root, "001-accepted.md", "---\nstatus: accepted\ndate: 2000-01-01\n---\n# Accepted\n\nBody.\n")
			before := mustRead(t, path)

			args := append([]string{"--root", root}, tt.args...)
			args = append(args, "adr", "accept", "001")
			stdout, stderr, code := runCLI(t, args...)
			if code != 0 {
				t.Fatalf("exit code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
			}
			assertContainsAll(t, stdout, tt.want...)
			if after := mustRead(t, path); after != before {
				t.Errorf("ADR changed on no-op status update:\nbefore: %q\nafter:  %q", before, after)
			}
		})
	}
}

func TestADRSupersedeUpdatesBothRecordsAndIsIdempotent(t *testing.T) {
	root := t.TempDir()
	stdout, stderr, code := runCLI(t, "--root", root, "init")
	if code != 0 {
		t.Errorf("init exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
	}
	oldPath := filepath.Join(root, "docs", "adr", "001-old-decision.md")
	newPath := filepath.Join(root, "docs", "adr", "002-new-decision.md")
	writeADRFile(t, root, "001-old-decision.md", "---\nstatus: accepted\ndate: 2026-06-01\n---\n# Old Decision\n\n## Context\n\nOld body.\n\n## Supersession\n\nStale note.\n")
	writeADRFile(t, root, "002-new-decision.md", "---\nstatus: accepted\ndate: 2026-06-02\n---\n# New Decision\n\n## Context\n\nNew body.\n\n## More Information\n\n- Existing reference.\n")

	stdout, stderr, code = runCLI(t, "--root", root, "adr", "supersede", "001", "--by", "002")
	if code != 0 {
		t.Errorf("supersede exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
	}
	assertContainsAll(t, stdout, "001 -> superseded by ADR-002")

	oldContent := mustRead(t, oldPath)
	assertContainsAll(t, oldContent, "status: superseded by ADR-002", "## Supersession", "Superseded by [ADR-002](002-new-decision.md).")
	assertNotContains(t, oldContent, "Stale note.")
	newContent := mustRead(t, newPath)
	assertContainsAll(t, newContent, "## More Information", "- Existing reference.", "- Supersedes [ADR-001](001-old-decision.md).")

	stdout, stderr, code = runCLI(t, "--root", root, "adr", "supersede", "001", "--by", "002")
	if code != 0 {
		t.Errorf("rerun supersede exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
	}
	oldContent = mustRead(t, oldPath)
	newContent = mustRead(t, newPath)
	if got := strings.Count(oldContent, "Superseded by [ADR-002](002-new-decision.md)."); got != 1 {
		t.Errorf("old supersession note count = %d\n%s", got, oldContent)
	}
	if got := strings.Count(newContent, "- Supersedes [ADR-001](001-old-decision.md)."); got != 1 {
		t.Errorf("new supersession reference count = %d\n%s", got, newContent)
	}
}

func TestADRSupersedeKeepsSingleTrailingNewline(t *testing.T) {
	root := t.TempDir()
	stdout, stderr, code := runCLI(t, "--root", root, "init")
	if code != 0 {
		t.Errorf("init exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
	}
	// The replacement ADR's More Information section is last, which is the
	// shape where rebuilding the section used to drop the file's final newline.
	writeADRFile(t, root, "001-old-decision.md", "---\nstatus: accepted\ndate: 2026-06-01\n---\n# Old Decision\n\nBody.\n")
	writeADRFile(t, root, "002-new-decision.md", "---\nstatus: accepted\ndate: 2026-06-02\n---\n# New Decision\n\n## More Information\n\n- Existing reference.\n")

	stdout, stderr, code = runCLI(t, "--root", root, "adr", "supersede", "001", "--by", "002")
	if code != 0 {
		t.Errorf("supersede exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
	}

	newContent := mustRead(t, filepath.Join(root, "docs", "adr", "002-new-decision.md"))
	assertContainsAll(t, newContent, "- Supersedes [ADR-001](001-old-decision.md).")
	assertSingleTrailingNewline(t, newContent)
	assertSingleTrailingNewline(t, mustRead(t, filepath.Join(root, "docs", "adr", "001-old-decision.md")))
}

func TestADRSupersedePreservesCRLFBodyNewlines(t *testing.T) {
	root := t.TempDir()
	stdout, stderr, code := runCLI(t, "--root", root, "init")
	if code != 0 {
		t.Errorf("init exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
	}
	oldPath := filepath.Join(root, "docs", "adr", "001-old-decision.md")
	newPath := filepath.Join(root, "docs", "adr", "002-new-decision.md")
	writeADRFile(t, root, "001-old-decision.md", strings.ReplaceAll("---\nstatus: accepted\ndate: 2026-06-01\n---\n# Old Decision\n\n## Context\n\nOld body.\n", "\n", "\r\n"))
	writeADRFile(t, root, "002-new-decision.md", strings.ReplaceAll("---\nstatus: accepted\ndate: 2026-06-02\n---\n# New Decision\n\n## More Information\n\n- Existing reference.\n", "\n", "\r\n"))

	stdout, stderr, code = runCLI(t, "--root", root, "adr", "supersede", "001", "--by", "002")
	if code != 0 {
		t.Errorf("supersede exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
	}
	assertContainsAll(t, stdout, "001 -> superseded by ADR-002")

	oldContent := mustRead(t, oldPath)
	newContent := mustRead(t, newPath)
	assertContainsAll(t, oldContent, "status: superseded by ADR-002\r\n", "Superseded by [ADR-002](002-new-decision.md).")
	assertContainsAll(t, newContent, "- Existing reference.\r\n", "\r\n- Supersedes [ADR-001](001-old-decision.md).")
	if strings.Contains(strings.ReplaceAll(bodyAfterRawFrontMatter(t, oldContent), "\r\n", ""), "\n") {
		t.Errorf("old ADR body contains bare LF:\n%q", oldContent)
	}
	if strings.Contains(strings.ReplaceAll(bodyAfterRawFrontMatter(t, newContent), "\r\n", ""), "\n") {
		t.Errorf("new ADR body contains bare LF:\n%q", newContent)
	}
	if !strings.HasSuffix(newContent, "\r\n") || strings.HasSuffix(newContent, "\r\n\r\n") {
		t.Errorf("expected new ADR to end with exactly one CRLF, got %q", newContent[len(newContent)-16:])
	}
}

func TestADRSupersedeErrors(t *testing.T) {
	root := t.TempDir()
	stdout, stderr, code := runCLI(t, "--root", root, "init")
	if code != 0 {
		t.Errorf("init exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
	}
	writeADRFile(t, root, "001-old-decision.md", "---\nstatus: accepted\ndate: 2026-06-01\n---\n# Old Decision\n\nBody.\n")
	writeADRFile(t, root, "002-new-decision.md", "---\nstatus: accepted\ndate: 2026-06-02\n---\n# New Decision\n\nBody.\n")
	writeADRFile(t, root, "003-other-decision.md", "---\nstatus: accepted\ndate: 2026-06-03\n---\n# Other Decision\n\nBody.\n")
	writeADRFile(t, root, "004-superseded-decision.md", "---\nstatus: superseded by ADR-002\ndate: 2026-06-04\n---\n# Superseded Decision\n\nBody.\n")
	writeADRFile(t, root, "005-noncanonical-superseded.md", "---\nstatus: Superseded by ADR-002\ndate: 2026-06-05\n---\n# Non-Canonical Superseded\n\nBody.\n")
	writeADRFile(t, root, "006-proposed-old.md", "---\nstatus: proposed\ndate: 2026-06-06\n---\n# Proposed Old\n\nBody.\n")
	writeADRFile(t, root, "007-rejected-old.md", "---\nstatus: rejected\ndate: 2026-06-07\n---\n# Rejected Old\n\nBody.\n")
	writeADRFile(t, root, "008-deprecated-new.md", "---\nstatus: deprecated\ndate: 2026-06-08\n---\n# Deprecated New\n\nBody.\n")
	writeADRFile(t, root, "009-proposed-new.md", "---\nstatus: proposed\ndate: 2026-06-09\n---\n# Proposed New\n\nBody.\n")

	tests := []struct {
		name string
		args []string
		code int
		want string
	}{
		{name: "missing replacement", args: []string{"adr", "supersede", "001"}, code: 2, want: "adr supersede requires --by"},
		{name: "unknown old", args: []string{"adr", "supersede", "999", "--by", "002"}, code: 1, want: `ADR "999" not found`},
		{name: "unknown new", args: []string{"adr", "supersede", "001", "--by", "999"}, code: 1, want: `ADR "999" not found`},
		{name: "self", args: []string{"adr", "supersede", "001", "--by", "001"}, code: 2, want: "cannot supersede an ADR with itself"},
		{name: "already superseded elsewhere", args: []string{"adr", "supersede", "004", "--by", "003"}, code: 1, want: "ADR 004 is already superseded by ADR-002"},
		{name: "already superseded non-canonical casing", args: []string{"adr", "supersede", "005", "--by", "003"}, code: 1, want: "ADR 005 is already Superseded by ADR-002"},
		{name: "supersede from proposed", args: []string{"adr", "supersede", "006", "--by", "002"}, code: 1, want: "ADR 006 is proposed; only accepted ADRs can be superseded"},
		{name: "supersede from rejected", args: []string{"adr", "supersede", "007", "--by", "002"}, code: 1, want: "ADR 007 is rejected; only accepted ADRs can be superseded"},
		{name: "replacement is deprecated", args: []string{"adr", "supersede", "001", "--by", "008"}, code: 1, want: "replacement ADR 008 is deprecated; only accepted ADRs can be the replacement"},
		{name: "replacement is proposed", args: []string{"adr", "supersede", "001", "--by", "009"}, code: 1, want: "replacement ADR 009 is proposed; only accepted ADRs can be the replacement"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, stderr, code := runCLI(t, append([]string{"--root", root}, tt.args...)...)
			if code != tt.code {
				t.Errorf("exit code = %d, stderr = %s", code, stderr)
			}
			assertContainsAll(t, stderr, tt.want)
		})
	}
}

func TestADRCommandsTolerateMalformedRecords(t *testing.T) {
	root := t.TempDir()
	writeADRFile(t, root, "001-good-decision.md", "---\nstatus: accepted\ndate: 2026-06-01\n---\n# Good Decision\n\nBody.\n")
	writeADRFile(t, root, "002-bad-decision.md", "---\nstatus: accepted\n# Missing close\n")

	t.Run("list skips malformed record with warning", func(t *testing.T) {
		stdout, stderr, code := runCLI(t, "--root", root, "adr", "list")
		if code != 0 {
			t.Errorf("list exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
		}
		assertContainsAll(t, stdout, "001 [accepted] 2026-06-01 Good Decision")
		assertNotContains(t, stdout, "002")
		assertContainsAll(t, stderr, "warning:")
	})

	t.Run("show resolves valid record despite malformed record", func(t *testing.T) {
		stdout, stderr, code := runCLI(t, "--root", root, "adr", "show", "001")
		if code != 0 {
			t.Errorf("show exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
		}
		assertContainsAll(t, stdout, "# Good Decision")
		assertContainsAll(t, stderr, "warning:")
	})

	t.Run("show does not resolve malformed record", func(t *testing.T) {
		_, stderr, code := runCLI(t, "--root", root, "adr", "show", "002")
		if code != 1 {
			t.Errorf("show exit code = %d, stderr = %s", code, stderr)
		}
		assertContainsAll(t, stderr, `ADR "002" not found`)
	})
}

func TestADRMutatingCommandsTolerateMalformedRecords(t *testing.T) {
	newRoot := func(t *testing.T) string {
		t.Helper()
		root := t.TempDir()
		if _, stderr, code := runCLI(t, "--root", root, "init"); code != 0 {
			t.Fatalf("init exit code = %d, stderr = %s", code, stderr)
		}
		writeADRFile(t, root, "001-good-decision.md", "---\nstatus: accepted\ndate: 2026-06-01\n---\n# Good Decision\n\nBody.\n")
		writeADRFile(t, root, "002-bad-decision.md", "---\nstatus: accepted\n# Missing close\n")
		return root
	}

	t.Run("lifecycle updates readable record with parse warning", func(t *testing.T) {
		root := newRoot(t)
		stdout, stderr, code := runCLI(t, "--root", root, "adr", "deprecate", "001")
		if code != 0 {
			t.Errorf("exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
		}
		assertContainsAll(t, stdout, "001 -> deprecated")
		assertContainsAll(t, stderr, "warning: some ADR files could not be parsed and were skipped")
		assertNotContains(t, stderr, "warning: reading docs/adr/002-bad-decision.md")
	})

	t.Run("create allocates readable record with parse warning", func(t *testing.T) {
		root := newRoot(t)
		stdout, stderr, code := runCLI(t, "--root", root, "adr", "create", "Another Decision")
		if code != 0 {
			t.Errorf("exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
		}
		assertContainsAll(t, stdout, "003")
		assertContainsAll(t, stderr, "warning: some ADR files could not be parsed and were skipped")
		assertNotContains(t, stderr, "warning: reading docs/adr/002-bad-decision.md")
	})

	t.Run("requested malformed record is not found", func(t *testing.T) {
		root := newRoot(t)
		stdout, stderr, code := runCLI(t, "--root", root, "adr", "accept", "002")
		if code != 1 {
			t.Errorf("exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
		}
		if stdout != "" {
			t.Errorf("stdout = %q, want empty", stdout)
		}
		assertContainsAll(t, stderr,
			`ADR "002" not found`,
			"warning: some ADR files could not be parsed and were skipped",
		)
		assertNotContains(t, stderr, "warning: reading docs/adr/002-bad-decision.md")
	})
}

func bodyAfterRawFrontMatter(t *testing.T, text string) string {
	t.Helper()
	_, body, _, ok, err := splitRawFrontMatter(text)
	if err != nil {
		t.Errorf("splitRawFrontMatter returned error: %v", err)
	}
	if !ok {
		t.Errorf("missing front matter:\n%s", text)
	}
	return body
}

func TestADRCreateParallelAllocatesUniqueIDs(t *testing.T) {
	root := projectRoot(t)
	var installOut strings.Builder
	installer := app{opts: options{root: root}, out: &installOut}
	if err := installer.install(); err != nil {
		t.Fatal(err)
	}

	const creates = 5
	type result struct {
		id    string
		title string
	}
	var wg sync.WaitGroup
	results := make(chan result, creates)
	errs := make(chan error, creates)
	for i := 0; i < creates; i++ {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			var out strings.Builder
			a := app{opts: options{root: root}, out: &out}
			parsed := adrCreateArgs{
				title:  fmt.Sprintf("Parallel ADR %d", i+1),
				status: "proposed",
			}
			err := a.adrCreateParsed(parsed)
			if err != nil {
				errs <- err
				return
			}
			results <- result{id: strings.TrimSpace(out.String()), title: parsed.title}
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		t.Error(err)
	}

	var got []string
	seen := map[string]bool{}
	for r := range results {
		got = append(got, r.id)
		if seen[r.id] {
			t.Errorf("duplicate id %s", r.id)
		}
		seen[r.id] = true
		slug := adrSlug(r.title)
		path := filepath.Join(root, "docs", "adr", r.id+"-"+slug+".md")
		if _, err := os.Stat(path); err != nil {
			t.Errorf("adr %s (%s) not found at %s: %v", r.id, r.title, path, err)
		}
	}
	sort.Strings(got)
	want := []string{"001", "002", "003", "004", "005"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("parallel adr IDs = %v, want %v", got, want)
	}

	indexContent := mustRead(t, filepath.Join(root, "docs", "adr", "index.md"))
	for i := 0; i < creates; i++ {
		assertContainsAll(t, indexContent, fmt.Sprintf("Parallel ADR %d", i+1))
	}
}
func TestADRLifecycleTransitions(t *testing.T) {

	// Each transition group gets a unique ID range to avoid mutation
	// from earlier subtests leaking into later ones.

	t.Run("accept", func(t *testing.T) {
		root := t.TempDir()
		runCLI(t, "--root", root, "init")
		writeADRFile(t, root, "010-proposed.md", "---\nstatus: proposed\ndate: 2026-06-01\n---\n# Proposed\n\nBody.\n")
		writeADRFile(t, root, "011-accepted.md", "---\nstatus: accepted\ndate: 2026-06-02\n---\n# Accepted\n\nBody.\n")
		writeADRFile(t, root, "012-rejected.md", "---\nstatus: rejected\ndate: 2026-06-03\n---\n# Rejected\n\nBody.\n")
		writeADRFile(t, root, "013-deprecated.md", "---\nstatus: deprecated\ndate: 2026-06-04\n---\n# Deprecated\n\nBody.\n")
		writeADRFile(t, root, "014-superseded.md", "---\nstatus: superseded by ADR-011\ndate: 2026-06-05\n---\n# Superseded\n\nBody.\n")
		writeADRFile(t, root, "015-noncanonical.md", "---\nstatus: Superseded by ADR-011\ndate: 2026-06-06\n---\n# Non-Canonical\n\nBody.\n")

		tests := []struct {
			name string
			args []string
			code int
			want string
		}{
			{name: "from proposed", args: []string{"adr", "accept", "010"}, code: 0, want: "010 -> accepted"},
			{name: "idempotent", args: []string{"adr", "accept", "011"}, code: 0, want: "011 already accepted"},
			{name: "from rejected", args: []string{"adr", "accept", "012"}, code: 1, want: "ADR 012 is rejected; cannot set to accepted"},
			{name: "from deprecated", args: []string{"adr", "accept", "013"}, code: 1, want: "ADR 013 is deprecated; cannot set to accepted"},
			{name: "from superseded", args: []string{"adr", "accept", "014"}, code: 1, want: "ADR 014 is superseded by ADR-011; cannot set to accepted"},
			{name: "from noncanonical superseded", args: []string{"adr", "accept", "015"}, code: 1, want: "ADR 015 is Superseded by ADR-011; cannot set to accepted"},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				gotStdout, gotStderr, gotCode := runCLI(t, append([]string{"--root", root}, tt.args...)...)
				if gotCode != tt.code {
					t.Errorf("exit code = %d, stdout = %q, stderr = %q", gotCode, gotStdout, gotStderr)
				}
				if tt.code == 0 {
					if !strings.Contains(gotStdout, tt.want) {
						t.Errorf("stdout = %q, want %q", gotStdout, tt.want)
					}
				} else {
					if !strings.Contains(gotStderr, tt.want) {
						t.Errorf("stderr = %q, want %q", gotStderr, tt.want)
					}
				}
			})
		}
	})

	t.Run("reject", func(t *testing.T) {
		root := t.TempDir()
		runCLI(t, "--root", root, "init")
		writeADRFile(t, root, "020-proposed.md", "---\nstatus: proposed\ndate: 2026-06-01\n---\n# Proposed\n\nBody.\n")
		writeADRFile(t, root, "021-accepted.md", "---\nstatus: accepted\ndate: 2026-06-02\n---\n# Accepted\n\nBody.\n")
		writeADRFile(t, root, "022-rejected.md", "---\nstatus: rejected\ndate: 2026-06-03\n---\n# Rejected\n\nBody.\n")
		writeADRFile(t, root, "023-deprecated.md", "---\nstatus: deprecated\ndate: 2026-06-04\n---\n# Deprecated\n\nBody.\n")
		writeADRFile(t, root, "024-superseded.md", "---\nstatus: superseded by ADR-021\ndate: 2026-06-05\n---\n# Superseded\n\nBody.\n")

		tests := []struct {
			name string
			args []string
			code int
			want string
		}{
			{name: "from proposed", args: []string{"adr", "reject", "020"}, code: 0, want: "020 -> rejected"},
			{name: "idempotent", args: []string{"adr", "reject", "022"}, code: 0, want: "022 already rejected"},
			{name: "from accepted", args: []string{"adr", "reject", "021"}, code: 1, want: "ADR 021 is accepted; cannot set to rejected"},
			{name: "from deprecated", args: []string{"adr", "reject", "023"}, code: 1, want: "ADR 023 is deprecated; cannot set to rejected"},
			{name: "from superseded", args: []string{"adr", "reject", "024"}, code: 1, want: "ADR 024 is superseded by ADR-021; cannot set to rejected"},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				gotStdout, gotStderr, gotCode := runCLI(t, append([]string{"--root", root}, tt.args...)...)
				if gotCode != tt.code {
					t.Errorf("exit code = %d, stdout = %q, stderr = %q", gotCode, gotStdout, gotStderr)
				}
				if tt.code == 0 {
					if !strings.Contains(gotStdout, tt.want) {
						t.Errorf("stdout = %q, want %q", gotStdout, tt.want)
					}
				} else {
					if !strings.Contains(gotStderr, tt.want) {
						t.Errorf("stderr = %q, want %q", gotStderr, tt.want)
					}
				}
			})
		}
	})

	t.Run("deprecate", func(t *testing.T) {
		root := t.TempDir()
		runCLI(t, "--root", root, "init")
		writeADRFile(t, root, "030-proposed.md", "---\nstatus: proposed\ndate: 2026-06-01\n---\n# Proposed\n\nBody.\n")
		writeADRFile(t, root, "031-accepted.md", "---\nstatus: accepted\ndate: 2026-06-02\n---\n# Accepted\n\nBody.\n")
		writeADRFile(t, root, "032-rejected.md", "---\nstatus: rejected\ndate: 2026-06-03\n---\n# Rejected\n\nBody.\n")
		writeADRFile(t, root, "033-deprecated.md", "---\nstatus: deprecated\ndate: 2026-06-04\n---\n# Deprecated\n\nBody.\n")
		writeADRFile(t, root, "034-superseded.md", "---\nstatus: superseded by ADR-031\ndate: 2026-06-05\n---\n# Superseded\n\nBody.\n")

		tests := []struct {
			name string
			args []string
			code int
			want string
		}{
			{name: "from accepted", args: []string{"adr", "deprecate", "031"}, code: 0, want: "031 -> deprecated"},
			{name: "idempotent", args: []string{"adr", "deprecate", "033"}, code: 0, want: "033 already deprecated"},
			{name: "from proposed", args: []string{"adr", "deprecate", "030"}, code: 1, want: "ADR 030 is proposed; cannot set to deprecated"},
			{name: "from rejected", args: []string{"adr", "deprecate", "032"}, code: 1, want: "ADR 032 is rejected; cannot set to deprecated"},
			{name: "from superseded", args: []string{"adr", "deprecate", "034"}, code: 1, want: "ADR 034 is superseded by ADR-031; cannot set to deprecated"},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				gotStdout, gotStderr, gotCode := runCLI(t, append([]string{"--root", root}, tt.args...)...)
				if gotCode != tt.code {
					t.Errorf("exit code = %d, stdout = %q, stderr = %q", gotCode, gotStdout, gotStderr)
				}
				if tt.code == 0 {
					if !strings.Contains(gotStdout, tt.want) {
						t.Errorf("stdout = %q, want %q", gotStdout, tt.want)
					}
				} else {
					if !strings.Contains(gotStderr, tt.want) {
						t.Errorf("stderr = %q, want %q", gotStderr, tt.want)
					}
				}
			})
		}
	})

	t.Run("propose", func(t *testing.T) {
		root := t.TempDir()
		runCLI(t, "--root", root, "init")
		writeADRFile(t, root, "040-proposed.md", "---\nstatus: proposed\ndate: 2026-06-01\n---\n# Proposed\n\nBody.\n")
		writeADRFile(t, root, "041-accepted.md", "---\nstatus: accepted\ndate: 2026-06-02\n---\n# Accepted\n\nBody.\n")
		writeADRFile(t, root, "042-rejected.md", "---\nstatus: rejected\ndate: 2026-06-03\n---\n# Rejected\n\nBody.\n")
		writeADRFile(t, root, "043-deprecated.md", "---\nstatus: deprecated\ndate: 2026-06-04\n---\n# Deprecated\n\nBody.\n")
		writeADRFile(t, root, "044-superseded.md", "---\nstatus: superseded by ADR-041\ndate: 2026-06-05\n---\n# Superseded\n\nBody.\n")
		writeADRFile(t, root, "045-noncanonical.md", "---\nstatus: Superseded by ADR-041\ndate: 2026-06-06\n---\n# Non-Canonical\n\nBody.\n")

		tests := []struct {
			name string
			args []string
			code int
			want string
		}{
			{name: "from accepted", args: []string{"adr", "propose", "041"}, code: 0, want: "041 -> proposed"},
			{name: "idempotent", args: []string{"adr", "propose", "040"}, code: 0, want: "040 already proposed"},
			{name: "from rejected", args: []string{"adr", "propose", "042"}, code: 1, want: "ADR 042 is rejected; cannot set to proposed"},
			{name: "from deprecated", args: []string{"adr", "propose", "043"}, code: 1, want: "ADR 043 is deprecated; cannot set to proposed"},
			{name: "from superseded", args: []string{"adr", "propose", "044"}, code: 1, want: "ADR 044 is superseded by ADR-041; cannot set to proposed"},
			{name: "from noncanonical superseded", args: []string{"adr", "propose", "045"}, code: 1, want: "ADR 045 is Superseded by ADR-041; cannot set to proposed"},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				gotStdout, gotStderr, gotCode := runCLI(t, append([]string{"--root", root}, tt.args...)...)
				if gotCode != tt.code {
					t.Errorf("exit code = %d, stdout = %q, stderr = %q", gotCode, gotStdout, gotStderr)
				}
				if tt.code == 0 {
					if !strings.Contains(gotStdout, tt.want) {
						t.Errorf("stdout = %q, want %q", gotStdout, tt.want)
					}
				} else {
					if !strings.Contains(gotStderr, tt.want) {
						t.Errorf("stderr = %q, want %q", gotStderr, tt.want)
					}
				}
			})
		}
	})
}

func TestADRProposePreservesBodyAndRegeneratesIndex(t *testing.T) {
	root := t.TempDir()
	stdout, stderr, code := runCLI(t, "--root", root, "init")
	if code != 0 {
		t.Fatalf("init exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
	}
	path := filepath.Join(root, "docs", "adr", "001-status-decision.md")
	body := "# Status Decision\n\n## Context\n\nBody with trailing spaces.  \n\n## More Information\n\n- Keep this.\n"
	writeADRFile(t, root, "001-status-decision.md", "---\nstatus: accepted\ndate: 2000-01-01\nsource: hand-authored\n---\n"+body)

	stdout, stderr, code = runCLI(t, "--root", root, "adr", "propose", "001")
	if code != 0 {
		t.Fatalf("propose exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
	}
	assertContainsAll(t, stdout, "001 -> proposed")
	content := mustRead(t, path)
	assertContainsAll(t, content, "status: proposed", "date: ")
	assertNotContains(t, content, "date: 2000-01-01")
	if got := bodyAfterRawFrontMatter(t, content); got != body {
		t.Errorf("body changed\ngot:\n%q\nwant:\n%q", got, body)
	}

	// Verify index is regenerated
	indexContent := mustRead(t, filepath.Join(root, "docs", "adr", "index.md"))
	assertContainsAll(t, indexContent, "001", "proposed")
}

func TestADRProposeDryRun(t *testing.T) {
	root := t.TempDir()
	stdout, stderr, code := runCLI(t, "--root", root, "init")
	if code != 0 {
		t.Fatalf("init exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
	}
	writeADRFile(t, root, "001-accepted.md", "---\nstatus: accepted\ndate: 2026-06-01\n---\n# Accepted ADR\n\nBody.\n")

	stdout, stderr, code = runCLI(t, "--root", root, "--dry-run", "adr", "propose", "001")
	if code != 0 {
		t.Errorf("dry-run exit code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
	}
	assertContainsAll(t, stdout, "adr: 001", "status: proposed")
	content := mustRead(t, filepath.Join(root, "docs", "adr", "001-accepted.md"))
	assertContainsAll(t, content, "status: accepted")
	assertNotContains(t, content, "status: proposed")
}
