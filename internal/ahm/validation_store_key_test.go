package ahm

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// addOrigin names the project's origin remote without touching the network, so
// identity resolution derives a remote key from the test repository.
func addOrigin(t *testing.T, root string, url string) {
	t.Helper()
	git(t, root, "remote", "add", "origin", url)
}

// initHomeProject initializes a home-mode project through the CLI and creates
// one active task there.
func initHomeProject(t *testing.T, root string) {
	t.Helper()
	if _, stderr, code := runCLI(t, "--root", root, "init"); code != 0 {
		t.Fatalf("init: %s", stderr)
	}
	if _, stderr, code := runCLI(t, "--root", root, "task", "create", "Stored task"); code != 0 {
		t.Fatalf("task create: %s", stderr)
	}
}

// TestStatusDoctorAndPrimeReportAChangedStoreKey covers the incident's shape: a
// path-keyed project gains an origin remote, the derived key moves to a new,
// empty store directory, and the old directory still holds the backlog. Status
// and doctor exit 1 with the error-tier finding, and prime lists it in text and
// JSON without exiting nonzero.
func TestStatusDoctorAndPrimeReportAChangedStoreKey(t *testing.T) {
	setStoreHome(t)
	root := newGitRepo(t)
	initHomeProject(t, root)

	oldStore, err := resolveStore(root)
	if err != nil {
		t.Fatal(err)
	}
	if oldStore.Kind != storeKindPath {
		t.Fatalf("initial store kind = %q, want %q", oldStore.Kind, storeKindPath)
	}

	addOrigin(t, root, "git@github.com:travisennis/store-key-change.git")
	newKey, newKind, _, err := projectKeyFor(root)
	if err != nil {
		t.Fatal(err)
	}
	if newKind != storeKindRemote {
		t.Fatalf("new store kind = %q, want %q", newKind, storeKindRemote)
	}
	oldRecords := oldStore.displayPath(oldStore.recordsDir())
	newRecords := "store:projects/" + storeDirName(newKey) + "/tasks"

	for _, command := range []string{"status", "doctor"} {
		stdout, stderr, code := runCLI(t, "--root", root, "--json", command)
		if code != 1 {
			t.Fatalf("%s code = %d, want 1: stdout=%q stderr=%q", command, code, stdout, stderr)
		}
		assertContainsAll(t, stdout,
			`"code": "store_key_changed"`,
			`"path": "store:tasks"`,
			oldStore.Key,
			newKey,
			"1 task record",
			oldRecords,
			newRecords,
			"ahm store list",
			"ahm index",
			"ahm store unregister --project "+oldStore.Key,
		)
		assertNotContains(t, stdout, "store_dir_unreadable")
	}

	// A dry-run prime leaves the new directory absent, so its report proves the
	// suppression as well as the text rendering. The normal prime then lays the
	// empty directories down and still reports the finding.
	stdout, stderr, code := runCLI(t, "--root", root, "--dry-run", "prime")
	if code != 0 {
		t.Fatalf("prime --dry-run code = %d, want 0: stdout=%q stderr=%q", code, stdout, stderr)
	}
	assertContainsAll(t, stdout,
		"store_key_changed",
		oldStore.Key,
		newKey,
		"1 task record",
		"ahm store list",
		"ahm store unregister --project "+oldStore.Key,
	)
	assertNotContains(t, stdout, "store_dir_unreadable")

	stdout, stderr, code = runCLI(t, "--root", root, "--json", "prime")
	if code != 0 {
		t.Fatalf("prime code = %d, want 0: stdout=%q stderr=%q", code, stdout, stderr)
	}
	assertContainsAll(t, stdout, `"code": "store_key_changed"`, oldStore.Key, newKey)
	assertNotContains(t, stdout, "store_dir_unreadable")
}

// TestStatusReportsAChangedStoreKeyAfterRemoteRepoint covers a remote-keyed
// project whose origin URL now derives a different key while the old entry
// keeps the records.
func TestStatusReportsAChangedStoreKeyAfterRemoteRepoint(t *testing.T) {
	setStoreHome(t)
	root := newGitRepo(t)
	addOrigin(t, root, "git@github.com:travisennis/first-key.git")
	initHomeProject(t, root)

	oldStore, err := resolveStore(root)
	if err != nil {
		t.Fatal(err)
	}
	if oldStore.Kind != storeKindRemote {
		t.Fatalf("initial store kind = %q, want %q", oldStore.Kind, storeKindRemote)
	}
	git(t, root, "remote", "set-url", "origin", "git@github.com:travisennis/second-key.git")
	newKey, _, _, err := projectKeyFor(root)
	if err != nil {
		t.Fatal(err)
	}

	stdout, stderr, code := runCLI(t, "--root", root, "--json", "status")
	if code != 1 {
		t.Fatalf("status code = %d, want 1: stdout=%q stderr=%q", code, stdout, stderr)
	}
	assertContainsAll(t, stdout,
		`"code": "store_key_changed"`,
		oldStore.Key,
		newKey,
		"1 task record",
		"ahm store unregister --project "+oldStore.Key,
	)
	assertNotContains(t, stdout, "store_dir_unreadable")
}

// TestStatusReportsEveryStaleStoreKeyWithRecords covers two backlogs stranded
// by one re-key: a path key and an intermediate remote key. Both findings name
// their own record count and repair, so moving the first backlog cannot hide
// the second.
func TestStatusReportsEveryStaleStoreKeyWithRecords(t *testing.T) {
	setStoreHome(t)
	root := newGitRepo(t)
	initHomeProject(t, root)

	pathKey, _, _, err := projectKeyFor(root)
	if err != nil {
		t.Fatal(err)
	}
	addOrigin(t, root, "git@github.com:travisennis/intermediate-key.git")
	if _, stderr, code := runCLI(t, "--root", root, "store", "path"); code != 0 {
		t.Fatalf("store path: %s", stderr)
	}
	for _, title := range []string{"Intermediate task one", "Intermediate task two"} {
		if _, stderr, code := runCLI(t, "--root", root, "task", "create", title); code != 0 {
			t.Fatalf("task create %q: %s", title, stderr)
		}
	}
	intermediateKey, _, _, err := projectKeyFor(root)
	if err != nil {
		t.Fatal(err)
	}
	git(t, root, "remote", "set-url", "origin", "git@github.com:travisennis/final-key.git")
	finalKey, _, _, err := projectKeyFor(root)
	if err != nil {
		t.Fatal(err)
	}

	stdout, stderr, code := runCLI(t, "--root", root, "--json", "status")
	if code != 1 {
		t.Fatalf("status code = %d, want 1: stdout=%q stderr=%q", code, stdout, stderr)
	}
	if got := strings.Count(stdout, `"code": "store_key_changed"`); got != 2 {
		t.Fatalf("store_key_changed findings = %d, want 2:\n%s", got, stdout)
	}
	assertContainsAll(t, stdout,
		pathKey,
		intermediateKey,
		"the project key changed from "+pathKey+" to "+finalKey+":",
		"the project key changed from "+intermediateKey+" to "+finalKey+":",
		"1 task record",
		"2 task records",
		"ahm store unregister --project "+pathKey,
		"ahm store unregister --project "+intermediateKey,
	)
	assertNotContains(t, stdout, "store_dir_unreadable")
}

// TestStatusDoesNotReportAChangedStoreKeyForOneKeyWithSeveralPaths covers a
// second checkout that shares one remote key: the registry entry records both
// paths, but the current path belongs to the current key, so no key change is
// reported. The output stays byte-identical when another path is observed on
// the same entry.
func TestStatusDoesNotReportAChangedStoreKeyForOneKeyWithSeveralPaths(t *testing.T) {
	setStoreHome(t)
	sharedURL := "git@github.com:travisennis/shared-key.git"
	first := newGitRepo(t)
	addOrigin(t, first, sharedURL)
	initHomeProject(t, first)

	second := newGitRepo(t)
	addOrigin(t, second, sharedURL)
	if _, stderr, code := runCLI(t, "--root", second, "init"); code != 0 {
		t.Fatalf("second checkout init: %s", stderr)
	}
	store, err := resolveStore(second)
	if err != nil {
		t.Fatal(err)
	}
	reg, err := loadRegistry(store.Root)
	if err != nil {
		t.Fatal(err)
	}
	entry := reg.Projects[store.Key]
	if len(entry.Paths) < 2 {
		t.Fatalf("shared entry paths = %v, want both checkouts", entry.Paths)
	}

	before, stderr, code := runCLI(t, "--root", second, "--json", "status")
	if code != 0 {
		t.Fatalf("status code = %d, want 0: stdout=%q stderr=%q", code, before, stderr)
	}
	assertNotContains(t, before, "store_key_changed", "store_dir_unreadable")

	entry.Paths = append(entry.Paths, filepath.Join(t.TempDir(), "third-checkout"))
	reg.Projects[store.Key] = entry
	writeRegistryFile(t, store.Root, reg)
	after, stderr, code := runCLI(t, "--root", second, "--json", "status")
	if code != 0 {
		t.Fatalf("status code = %d, want 0: stdout=%q stderr=%q", code, after, stderr)
	}
	if after != before {
		t.Errorf("status output changed when one key observed another path:\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

// TestStatusDoesNotReportAChangedStoreKeyForAPathKeyedProject covers the
// baseline the finding must not disturb: a path-keyed project that never gained
// a remote reports no key change and no unreadable store.
func TestStatusDoesNotReportAChangedStoreKeyForAPathKeyedProject(t *testing.T) {
	setStoreHome(t)
	root := newGitRepo(t)
	initHomeProject(t, root)

	stdout, stderr, code := runCLI(t, "--root", root, "--json", "status")
	if code != 0 {
		t.Fatalf("status code = %d, want 0: stdout=%q stderr=%q", code, stdout, stderr)
	}
	assertNotContains(t, stdout, "store_key_changed", "store_dir_unreadable")
	if !strings.Contains(stdout, `"records_mode": "home"`) {
		t.Errorf("status did not report the home layout:\n%s", stdout)
	}
}

// TestStatusDoesNotReportAChangedStoreKeyWhenTheCurrentKeyHasRecords covers the
// other half of the trigger: records under the current key mean the backlog did
// not disappear, so the old entry is not reported as a stale key.
func TestStatusDoesNotReportAChangedStoreKeyWhenTheCurrentKeyHasRecords(t *testing.T) {
	setStoreHome(t)
	root := newGitRepo(t)
	addOrigin(t, root, "git@github.com:travisennis/first-key.git")
	initHomeProject(t, root)
	git(t, root, "remote", "set-url", "origin", "git@github.com:travisennis/second-key.git")
	if _, stderr, code := runCLI(t, "--root", root, "task", "create", "Current key task"); code != 0 {
		t.Fatalf("task create under the new key: %s", stderr)
	}

	stdout, stderr, code := runCLI(t, "--root", root, "--json", "status")
	if code != 0 {
		t.Fatalf("status code = %d, want 0: stdout=%q stderr=%q", code, stdout, stderr)
	}
	assertNotContains(t, stdout, "store_key_changed", "store_dir_unreadable")
}

// TestStatusKeepsStoreDirUnreadableWhenNoStaleBacklogProvesAKeyChange pins the
// limits of the suppression: a different key that does not claim this checkout
// and a claimed entry with no records are not evidence of a key change, so the
// missing current directory is still reported as unreadable.
func TestStatusKeepsStoreDirUnreadableWhenNoStaleBacklogProvesAKeyChange(t *testing.T) {
	setStoreHome(t)
	root := newGitRepo(t)
	addOrigin(t, root, "git@github.com:travisennis/current-key.git")
	if _, stderr, code := runCLI(t, "--root", root, "init"); code != 0 {
		t.Fatalf("init: %s", stderr)
	}
	store, err := resolveStore(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(store.recordsDir()); err != nil {
		t.Fatal(err)
	}

	reg, err := loadRegistry(store.Root)
	if err != nil {
		t.Fatal(err)
	}
	unrelatedKey := "github.com/travisennis/unrelated"
	unrelatedDir := storeDirName(unrelatedKey)
	writeTaskFile(t,
		filepath.Join(store.Root, storeProjectsDirName, unrelatedDir, storeRecordsDirName, "active", "001.md"),
		"001", "Unrelated backlog", "Pending", "")
	reg.Projects[unrelatedKey] = projectEntry{
		Key:   unrelatedKey,
		Kind:  storeKindRemote,
		Dir:   unrelatedDir,
		Paths: []string{filepath.Join(t.TempDir(), "unrelated-checkout")},
	}
	emptyKey := "github.com/travisennis/empty-old-key"
	reg.Projects[emptyKey] = projectEntry{
		Key:   emptyKey,
		Kind:  storeKindRemote,
		Dir:   storeDirName(emptyKey),
		Paths: []string{store.resolvedPath},
	}
	writeRegistryFile(t, store.Root, reg)

	stdout, stderr, code := runCLI(t, "--root", root, "--json", "status")
	if code != 1 {
		t.Fatalf("status code = %d, want 1: stdout=%q stderr=%q", code, stdout, stderr)
	}
	assertContainsAll(t, stdout, `"code": "store_dir_unreadable"`, `"path": "store:tasks"`)
	assertNotContains(t, stdout, "store_key_changed")
}
