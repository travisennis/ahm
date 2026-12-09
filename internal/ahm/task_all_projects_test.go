package ahm

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeAllProjectsTask writes one home-store record with the fields the
// cross-store view reads. It bypasses task create so a test can set IDs,
// priorities, efforts, labels, and dependencies directly.
func writeAllProjectsTask(t *testing.T, store storePaths, bucket string, id string, title string, status string, priority string, effort string, labels string, extraFrontMatter string) {
	t.Helper()
	if labels == "" {
		labels = "type:task"
	}
	content := "---\n" +
		"id: " + id + "\n" +
		"title: " + title + "\n" +
		"status: " + status + "\n" +
		"priority: " + priority + "\n" +
		"effort: " + effort + "\n" +
		"labels: " + labels + "\n" +
		"created: 2026-12-01T00:00:00Z\n" +
		"updated: 2026-12-02T00:00:00Z\n" +
		extraFrontMatter +
		"---\n" +
		"# " + title + "\n\n" +
		"## Summary\n\nTODO.\n"
	writeFile(t, filepath.Join(store.recordsDir(), bucket, id+".md"), content)
}

func TestTaskListAllProjectsOrdersByProjectThenPriorityAndID(t *testing.T) {
	home := setStoreHome(t)
	alpha := registerStoreProject(t, home, "example.com/alpha", "alpha-1111aaaa", "")
	zeta := registerStoreProject(t, home, "example.com/zeta", "zeta-2222bbbb", "")
	writeAllProjectsTask(t, alpha, "active", "001", "Alpha one", "Pending", "P1", "M", "area:cli", "")
	writeAllProjectsTask(t, alpha, "active", "002", "Alpha two", "Pending", "P1", "S", "area:cli", "")
	writeAllProjectsTask(t, zeta, "active", "001", "Zeta one", "Pending", "P2", "M", "area:cli", "")
	writeAllProjectsTask(t, zeta, "active", "002", "Zeta two", "Pending", "P0", "L", "area:cli", "")

	before := snapshotTree(t, home)
	stdout, stderr, code := runCLIFromDir(t, t.TempDir(), "task", "list", "--all-projects")
	if code != 0 {
		t.Fatalf("task list --all-projects exited %d: %s", code, stderr)
	}
	assertOrderedStrings(t, stdout,
		"example.com/alpha/001 [Pending] P1 M Alpha one",
		"example.com/alpha/002 [Pending] P1 S Alpha two",
		"example.com/zeta/002 [Pending] P0 L Zeta two",
		"example.com/zeta/001 [Pending] P2 M Zeta one",
	)

	stdout, stderr, code = runCLIFromDir(t, t.TempDir(), "--json", "task", "list", "--all-projects")
	if code != 0 {
		t.Fatalf("task list --all-projects --json exited %d: %s", code, stderr)
	}
	var tasks []crossStoreTaskJSON
	if err := json.Unmarshal([]byte(stdout), &tasks); err != nil {
		t.Fatalf("unmarshal %q: %v", stdout, err)
	}
	if len(tasks) != 4 {
		t.Fatalf("tasks = %d, want 4:\n%s", len(tasks), stdout)
	}
	if tasks[0].Project != "example.com/alpha" || tasks[0].ID != "001" {
		t.Errorf("first task = %+v", tasks[0])
	}
	if tasks[2].Project != "example.com/zeta" || tasks[2].ID != "002" {
		t.Errorf("third task = %+v", tasks[2])
	}
	assertContainsAll(t, stdout, `"project": "example.com/alpha"`, `"path": "store:tasks/active/001.md"`)
	assertNotContains(t, stdout, home)

	stdout, stderr, code = runCLIFromDir(t, t.TempDir(), "--plain", "task", "list", "--all-projects")
	if code != 0 {
		t.Fatalf("task list --all-projects --plain exited %d: %s", code, stderr)
	}
	wantPlain := "example.com/alpha/001 [Pending] P1 M Alpha one\n" +
		"example.com/alpha/002 [Pending] P1 S Alpha two\n" +
		"example.com/zeta/002 [Pending] P0 L Zeta two\n" +
		"example.com/zeta/001 [Pending] P2 M Zeta one\n"
	if stdout != wantPlain {
		t.Errorf("plain output:\n got: %q\nwant: %q", stdout, wantPlain)
	}
	assertTreeUnchanged(t, home, before)
}

func TestTaskReadyAllProjectsComputesDependenciesPerProject(t *testing.T) {
	home := setStoreHome(t)
	alpha := registerStoreProject(t, home, "example.com/alpha", "alpha-1111aaaa", "")
	zeta := registerStoreProject(t, home, "example.com/zeta", "zeta-2222bbbb", "")
	writeAllProjectsTask(t, alpha, "active", "001", "Alpha ready", "Pending", "P1", "M", "tracker:demo", "")
	writeAllProjectsTask(t, alpha, "completed", "002", "Alpha completed", "Completed", "P1", "S", "tracker:demo", "")
	// Zeta 001 depends on zeta 002, which is pending. Alpha 002 has the same
	// ID but is completed: a combined task set would wrongly mark zeta 001
	// ready, so this fixture proves readiness stays inside each store.
	writeAllProjectsTask(t, zeta, "active", "001", "Zeta waiting", "Pending", "P1", "M", "tracker:demo", "depends_on: 002\n")
	writeAllProjectsTask(t, zeta, "active", "002", "Zeta prerequisite", "Pending", "P1", "S", "tracker:demo", "")

	stdout, stderr, code := runCLIFromDir(t, t.TempDir(), "task", "ready", "--all-projects", "--fields", "project,id,status,priority,effort,title")
	if code != 0 {
		t.Fatalf("task ready --all-projects exited %d: %s", code, stderr)
	}
	assertContainsAll(t, stdout, "PROJECT", "ID", "STATUS", "PRIORITY", "EFFORT", "TITLE", "example.com/alpha", "Alpha ready", "Zeta prerequisite")
	assertNotContains(t, stdout, "Zeta waiting")

	stdout, stderr, code = runCLIFromDir(t, t.TempDir(), "task", "ready", "--all-projects")
	if code != 0 {
		t.Fatalf("task ready --all-projects text exited %d: %s", code, stderr)
	}
	assertContainsAll(t, stdout, "example.com/alpha/001 [Pending] P1 M Alpha ready", "example.com/zeta/002 [Pending] P1 S Zeta prerequisite")

	stdout, stderr, code = runCLIFromDir(t, t.TempDir(), "--plain", "task", "ready", "--all-projects", "--fields", "project,id,title")
	if code != 0 {
		t.Fatalf("task ready --all-projects --plain --fields exited %d: %s", code, stderr)
	}
	assertContainsAll(t, stdout, "example.com/alpha\t001\tAlpha ready")

	stdout, stderr, code = runCLIFromDir(t, t.TempDir(), "task", "ready", "--all-projects", "--label", "tracker:demo", "--json")
	if code != 0 {
		t.Fatalf("task ready --all-projects --json exited %d: %s", code, stderr)
	}
	var tasks []crossStoreTaskJSON
	if err := json.Unmarshal([]byte(stdout), &tasks); err != nil {
		t.Fatalf("unmarshal %q: %v", stdout, err)
	}
	if len(tasks) != 2 {
		t.Fatalf("ready tasks = %d, want 2: %+v", len(tasks), tasks)
	}
	if tasks[0].Project != "example.com/alpha" || tasks[0].ID != "001" {
		t.Errorf("first ready task = %+v", tasks[0])
	}
	if tasks[1].Project != "example.com/zeta" || tasks[1].ID != "002" {
		t.Errorf("second ready task = %+v", tasks[1])
	}
}

func TestTaskListAllProjectsAppliesFiltersAndSort(t *testing.T) {
	home := setStoreHome(t)
	alpha := registerStoreProject(t, home, "example.com/alpha", "alpha-1111aaaa", "")
	zeta := registerStoreProject(t, home, "example.com/zeta", "zeta-2222bbbb", "")
	writeAllProjectsTask(t, alpha, "active", "001", "Alpha match", "Pending", "P1", "M", "area:cli", "")
	writeAllProjectsTask(t, alpha, "active", "002", "Alpha wrong priority", "Pending", "P2", "M", "area:cli", "")
	writeAllProjectsTask(t, alpha, "active", "003", "Alpha wrong status", "Blocked", "P1", "M", "area:cli", "")
	writeAllProjectsTask(t, zeta, "active", "001", "Zeta match", "Pending", "P1", "M", "area:cli", "")
	writeAllProjectsTask(t, zeta, "active", "002", "Zeta other label", "Pending", "P0", "M", "area:other", "")

	stdout, stderr, code := runCLIFromDir(t, t.TempDir(), "task", "list", "--all-projects",
		"--status", "pending", "--label", "area:cli", "--priority", "P1", "--effort", "M")
	if code != 0 {
		t.Fatalf("filtered task list exited %d: %s", code, stderr)
	}
	assertContainsAll(t, stdout, "example.com/alpha/001", "example.com/zeta/001")
	assertNotContains(t, stdout, "Alpha wrong priority", "Alpha wrong status", "Zeta other label")

	stdout, stderr, code = runCLIFromDir(t, t.TempDir(), "task", "list", "--all-projects", "--sort", "priority")
	if code != 0 {
		t.Fatalf("priority-sorted task list exited %d: %s", code, stderr)
	}
	assertOrderedStrings(t, stdout, "Zeta other label", "Alpha match", "Zeta match", "Alpha wrong status", "Alpha wrong priority")

	stdout, stderr, code = runCLIFromDir(t, t.TempDir(), "task", "list", "--all-projects", "--sort", "id", "--reverse")
	if code != 0 {
		t.Fatalf("reverse-id task list exited %d: %s", code, stderr)
	}
	assertOrderedStrings(t, stdout, "example.com/alpha/003", "example.com/zeta/002", "example.com/alpha/002", "example.com/zeta/001", "example.com/alpha/001")
}

func TestTaskListAllProjectsFieldProjection(t *testing.T) {
	home := setStoreHome(t)
	alpha := registerStoreProject(t, home, "example.com/alpha", "alpha-1111aaaa", "")
	writeAllProjectsTask(t, alpha, "active", "001", "Alpha task", "Pending", "P1", "M", "area:cli", "updated: 2026-12-03T00:00:00Z\ndepends_on: 002\n")

	fields := "project,id,status,priority,effort,title"
	stdout, stderr, code := runCLIFromDir(t, t.TempDir(), "task", "list", "--all-projects", "--fields", fields)
	if code != 0 {
		t.Fatalf("text fields exited %d: %s", code, stderr)
	}
	assertContainsAll(t, stdout, "PROJECT", "ID", "STATUS", "PRIORITY", "EFFORT", "TITLE")
	assertContainsAll(t, stdout, "example.com/alpha", "001", "Pending", "P1", "M", "Alpha task")
	assertNotContains(t, stdout, "DEPENDS_ON", "UPDATED")

	stdout, stderr, code = runCLIFromDir(t, t.TempDir(), "--plain", "task", "list", "--all-projects", "--fields", fields)
	if code != 0 {
		t.Fatalf("plain fields exited %d: %s", code, stderr)
	}
	wantPlain := "example.com/alpha\t001\tPending\tP1\tM\tAlpha task\n"
	if stdout != wantPlain {
		t.Errorf("plain fields:\n got: %q\nwant: %q", stdout, wantPlain)
	}

	stdout, stderr, code = runCLIFromDir(t, t.TempDir(), "--json", "task", "list", "--all-projects", "--fields", fields)
	if code != 0 {
		t.Fatalf("json fields exited %d: %s", code, stderr)
	}
	assertOrderedStrings(t, stdout, `"project"`, `"id"`, `"status"`, `"priority"`, `"effort"`, `"title"`)
	assertContainsAll(t, stdout, `"project": "example.com/alpha"`, `"id": "001"`)

	stdout, stderr, code = runCLIFromDir(t, t.TempDir(), "task", "list", "--all-projects", "--fields", "depends_on,updated")
	if code != 0 {
		t.Fatalf("dependency fields exited %d: %s", code, stderr)
	}
	assertContainsAll(t, stdout, "PROJECT", "DEPENDS_ON", "UPDATED", "002", "2026-12-03T00:00:00Z")
	assertNotContains(t, stdout, "ID", "STATUS")

	stdout, stderr, code = runCLIFromDir(t, t.TempDir(), "task", "list", "--all-projects", "--fields", "id,title")
	if code != 0 {
		t.Fatalf("implicit project field exited %d: %s", code, stderr)
	}
	assertContainsAll(t, stdout, "PROJECT", "ID", "TITLE")

	stdout, stderr, code = runCLIFromDir(t, t.TempDir(), "task", "list", "--all-projects", "--fields", "ID,id,Title,project")
	if code != 0 {
		t.Fatalf("project column position exited %d: %s", code, stderr)
	}
	assertOrderedStrings(t, stdout, "PROJECT", "ID", "TITLE")
}

func TestTaskListAllProjectsJSONDependencyShape(t *testing.T) {
	home := setStoreHome(t)
	alpha := registerStoreProject(t, home, "example.com/alpha", "alpha-1111aaaa", "")
	zeta := registerStoreProject(t, home, "example.com/zeta", "zeta-2222bbbb", "")
	writeAllProjectsTask(t, alpha, "active", "001", "No dependencies", "Pending", "P1", "M", "area:cli", "")
	writeAllProjectsTask(t, zeta, "active", "001", "With dependencies", "Pending", "P1", "M", "area:cli", "depends_on: 002\n")

	stdout, stderr, code := runCLIFromDir(t, t.TempDir(), "--json", "task", "list", "--all-projects", "--fields", "project,id,depends_on")
	if code != 0 {
		t.Fatalf("dependency JSON exited %d: %s", code, stderr)
	}
	assertContainsAll(t, stdout, `"depends_on": []`, `"depends_on": [`, `"002"`)
	assertNotContains(t, stdout, `"depends_on": null`)
}

func TestTaskListAllProjectsUsesDerivedDirWhenRegistryOmitsIt(t *testing.T) {
	home := setStoreHome(t)
	key := "example.com/fallback"
	dir := storeDirName(key)
	store := registerStoreProject(t, home, key, dir, "")
	writeAllProjectsTask(t, store, "active", "001", "Fallback task", "Pending", "P1", "M", "area:cli", "")

	reg, err := loadRegistry(home)
	if err != nil {
		t.Fatal(err)
	}
	entry := reg.Projects[key]
	entry.Dir = ""
	reg.Projects[key] = entry
	writeRegistryFile(t, home, reg)

	stdout, stderr, code := runCLIFromDir(t, t.TempDir(), "task", "list", "--all-projects")
	if code != 0 {
		t.Fatalf("fallback dir exit code = %d; stderr = %s", code, stderr)
	}
	assertContainsAll(t, stdout, key+"/001 [Pending] P1 M Fallback task")
}

func TestTaskListAllProjectsWarnsAndKeepsHealthyResults(t *testing.T) {
	home := setStoreHome(t)
	healthy := registerStoreProject(t, home, "example.com/healthy", "healthy-1111aaaa", "")
	writeAllProjectsTask(t, healthy, "active", "001", "Healthy task", "Pending", "P1", "M", "area:cli", "")

	missing := registerStoreProject(t, home, "example.com/missing", "missing-2222bbbb", "")
	if err := os.RemoveAll(missing.ProjectDir); err != nil {
		t.Fatal(err)
	}

	broken := registerStoreProject(t, home, "example.com/broken", "broken-3333cccc", "")
	// A regular file where the records directory belongs makes the bucket scan
	// fail without depending on chmod semantics.
	writeFile(t, filepath.Join(broken.ProjectDir, storeRecordsDirName), "not a directory\n")

	notDir := registerStoreProject(t, home, "example.com/notdir", "notdir-6666ffff", "")
	if err := os.RemoveAll(notDir.ProjectDir); err != nil {
		t.Fatal(err)
	}
	writeFile(t, notDir.ProjectDir, "not a directory\n")

	malformed := registerStoreProject(t, home, "example.com/malformed", "malformed-5555eeee", "")
	badRecord := filepath.Join(malformed.recordsDir(), "active", "bad.md")
	writeFile(t, badRecord, "this is not a task record\n")

	orphan := filepath.Join(home, storeProjectsDirName, "orphan-4444dddd")
	writeAllProjectsTask(t, storePaths{ProjectDir: orphan}, "active", "001", "Orphan task", "Pending", "P1", "M", "area:cli", "")

	stdout, stderr, code := runCLIFromDir(t, t.TempDir(), "task", "list", "--all-projects")
	if code != 0 {
		t.Fatalf("task list with unhealthy stores exited %d: %s", code, stderr)
	}
	assertContainsAll(t, stdout, "example.com/healthy/001 [Pending] P1 M Healthy task")
	assertNotContains(t, stdout, "Orphan task")
	assertContainsAll(t, stderr,
		"project example.com/missing: store directory",
		"is missing",
		"project example.com/broken:",
		"not a directory",
		"project example.com/notdir: store path",
		"is not a directory",
		"project example.com/malformed: some task files could not be parsed",
		"store directory",
		"is not registered",
	)
	assertNotContains(t, stderr, badRecord)
}

func TestTaskListAllProjectsUsageAndStoreFailures(t *testing.T) {
	setStoreHome(t)
	dir := t.TempDir()

	cases := []struct {
		name string
		args []string
		want string
	}{
		{
			name: "project conflict",
			args: []string{"--project", "example.com/alpha", "task", "list", "--all-projects"},
			want: "--all-projects cannot be combined with --project",
		},
		{
			name: "root conflict",
			args: []string{"--root", dir, "task", "list", "--all-projects"},
			want: "--all-projects reads the home store",
		},
		{
			name: "root and project conflict",
			args: []string{"--root", dir, "--project", "example.com/alpha", "task", "list", "--all-projects"},
			want: "--project and --root are mutually exclusive",
		},
		{
			name: "fields without all projects",
			args: []string{"task", "list", "--fields", "project,id"},
			want: "--fields requires --all-projects",
		},
		{
			name: "unknown field",
			args: []string{"task", "list", "--all-projects", "--fields", "project,nope"},
			want: "unsupported task field",
		},
		{
			name: "empty fields with all projects",
			args: []string{"task", "list", "--all-projects", "--fields="},
			want: "requires at least one field",
		},
		{
			name: "whitespace fields with all projects",
			args: []string{"task", "list", "--all-projects", "--fields", "   "},
			want: "requires at least one field",
		},
		{
			name: "empty fields without all projects",
			args: []string{"task", "list", "--fields="},
			want: "--fields requires --all-projects",
		},
		{
			name: "blocked does not accept all projects",
			args: []string{"task", "blocked", "--all-projects"},
			want: "unknown flag: --all-projects",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, stderr, code := runCLIFromDir(t, dir, tc.args...)
			if code != 2 {
				t.Fatalf("exit code = %d, want 2; stderr = %s", code, stderr)
			}
			assertContainsAll(t, stderr, tc.want)
		})
	}
}

func TestTaskListAllProjectsEmptyStoreAndCorruptRegistry(t *testing.T) {
	t.Run("empty store", func(t *testing.T) {
		setStoreHome(t)
		stdout, stderr, code := runCLIFromDir(t, t.TempDir(), "task", "list", "--all-projects")
		if code != 0 {
			t.Fatalf("empty store exited %d: %s", code, stderr)
		}
		assertContainsAll(t, stdout, "No tasks found.")

		stdout, stderr, code = runCLIFromDir(t, t.TempDir(), "--json", "task", "list", "--all-projects")
		if code != 0 {
			t.Fatalf("empty store json exited %d: %s", code, stderr)
		}
		if strings.TrimSpace(stdout) != "[]" {
			t.Errorf("empty store json = %q, want []", stdout)
		}
	})

	t.Run("unreadable projects directory warns", func(t *testing.T) {
		home := setStoreHome(t)
		writeFile(t, filepath.Join(home, storeProjectsDirName), "not a directory\n")
		stdout, stderr, code := runCLIFromDir(t, t.TempDir(), "task", "list", "--all-projects")
		if code != 0 {
			t.Fatalf("unreadable projects directory exit code = %d, want 0; stderr = %s", code, stderr)
		}
		assertContainsAll(t, stdout, "No tasks found.")
		assertContainsAll(t, stderr, "cannot read store projects directory")
	})

	t.Run("corrupt registry", func(t *testing.T) {
		home := setStoreHome(t)
		writeFile(t, filepath.Join(home, storeRegistryFileName), "{not json\n")
		_, stderr, code := runCLIFromDir(t, t.TempDir(), "task", "list", "--all-projects")
		if code != 1 {
			t.Fatalf("corrupt registry exit code = %d, want 1; stderr = %s", code, stderr)
		}
		assertContainsAll(t, stderr, "corrupt store registry")
	})

	t.Run("no readable store", func(t *testing.T) {
		home := setStoreHome(t)
		store := registerStoreProject(t, home, "example.com/missing", "missing-1111aaaa", "")
		if err := os.RemoveAll(store.ProjectDir); err != nil {
			t.Fatal(err)
		}
		_, stderr, code := runCLIFromDir(t, t.TempDir(), "task", "list", "--all-projects")
		if code != 1 {
			t.Fatalf("missing store exit code = %d, want 1; stderr = %s", code, stderr)
		}
		assertContainsAll(t, stderr, "is missing", "no registered project store could be read")
	})

	t.Run("malformed records still count as readable", func(t *testing.T) {
		home := setStoreHome(t)
		store := registerStoreProject(t, home, "example.com/malformed", "malformed-1111aaaa", "")
		writeFile(t, filepath.Join(store.recordsDir(), "active", "bad.md"), "this is not a task record\n")
		stdout, stderr, code := runCLIFromDir(t, t.TempDir(), "task", "list", "--all-projects")
		if code != 0 {
			t.Fatalf("malformed store exit code = %d, want 0; stderr = %s", code, stderr)
		}
		assertContainsAll(t, stdout, "No tasks found.")
		assertContainsAll(t, stderr, "some task files could not be parsed")
	})
}
