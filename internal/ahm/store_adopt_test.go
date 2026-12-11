package ahm

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestStoreAdoptMovesAPathKeyedBacklogToARemoteKey covers the incident's shape:
// a path-keyed project gains an origin remote, and adoption moves the old
// path-keyed backlog into the current remote-keyed store directory.
func TestStoreAdoptMovesAPathKeyedBacklogToARemoteKey(t *testing.T) {
	home := setStoreHome(t)
	root := newGitRepo(t)
	initHomeProject(t, root)

	oldStore, err := resolveStore(root)
	if err != nil {
		t.Fatal(err)
	}
	sourceRecord := filepath.Join(oldStore.recordsDir(), "active", "001.md")
	sourceIndex := filepath.Join(oldStore.recordsDir(), "index.md")
	assertFileContainsAll(t, sourceRecord, "title: Stored task")

	addOrigin(t, root, "git@github.com:travisennis/adopted-project.git")
	newStore, err := resolveStore(root)
	if err != nil {
		t.Fatal(err)
	}
	if oldStore.Key == newStore.Key {
		t.Fatalf("the fixture's key did not change: %s", oldStore.Key)
	}

	// The preview names every action with store-root-relative paths, because
	// both ends are home-store project directories.
	before := snapshotTree(t, home)
	stdout, stderr, code := runCLI(t, "--root", root, "--dry-run", "store", "adopt", "--from", oldStore.Key)
	if code != 0 {
		t.Fatalf("dry run: stdout=%q stderr=%q", stdout, stderr)
	}
	assertContainsAll(t, stdout,
		"would adopt 1 record(s) from "+oldStore.Key+" to "+newStore.Key,
		oldStore.displayPath(sourceRecord)+" -> "+newStore.displayPath(filepath.Join(newStore.recordsDir(), "active", "001.md")),
		"would write "+newStore.displayPath(filepath.Join(newStore.ProjectDir, gitignoreFileName)),
		"would write "+newStore.displayPath(filepath.Join(newStore.recordsDir(), "index.md")),
		"would remove "+oldStore.displayPath(sourceIndex),
		"would unregister "+oldStore.Key,
	)
	assertNotContains(t, stdout, oldStore.ProjectDir, newStore.ProjectDir)
	assertTreeUnchanged(t, home, before)
	assertFileContainsAll(t, sourceRecord, "title: Stored task")
	if _, err := os.Stat(newStore.ProjectDir); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the dry run created the destination directory: %v", err)
	}
	reg, err := loadRegistry(home)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := reg.Projects[newStore.Key]; ok {
		t.Errorf("the dry run registered the destination key")
	}

	// The structured preview carries the same actions.
	stdout, stderr, code = runCLI(t, "--root", root, "--json", "--dry-run", "store", "adopt", "--from", oldStore.Key)
	if code != 0 {
		t.Fatalf("json dry run: stdout=%q stderr=%q", stdout, stderr)
	}
	assertContainsAll(t, stdout,
		`"from": "`+oldStore.Key+`"`,
		`"to": "`+newStore.Key+`"`,
		`"dry_run": true`,
		`"moved": [`,
		`"written": [`,
		`"removed": [`,
		`"unregistered": "`+oldStore.Key+`"`,
	)
	assertTreeUnchanged(t, home, before)

	// The real run moves the record, regenerates the destination task indexes,
	// writes the store's managed .gitignore, removes the source indexes, and
	// unregisters the source only after the records are gone.
	stdout, stderr, code = runCLI(t, "--root", root, "store", "adopt", "--from", oldStore.Key)
	if code != 0 {
		t.Fatalf("adopt: stdout=%q stderr=%q", stdout, stderr)
	}
	assertContainsAll(t, stdout,
		"adopt 1 record(s) from "+oldStore.Key+" to "+newStore.Key,
		"unregister "+oldStore.Key,
	)
	destinationRecord := filepath.Join(newStore.recordsDir(), "active", "001.md")
	assertFileContainsAll(t, destinationRecord, "title: Stored task")
	if _, err := os.Stat(sourceRecord); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the source record remains after adoption: %v", err)
	}
	if _, err := os.Stat(sourceIndex); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the source index remains after adoption: %v", err)
	}
	if _, err := os.Stat(oldStore.statePath()); err != nil {
		t.Errorf("adoption removed the source project.json: %v", err)
	}
	assertFileContainsAll(t, filepath.Join(newStore.ProjectDir, gitignoreFileName),
		storeStateFileName, "tasks/index.md", ".lock/", "*.tmp")
	assertFileContainsAll(t, filepath.Join(newStore.recordsDir(), "index.md"), "Stored task")

	reg, err = loadRegistry(home)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := reg.Projects[oldStore.Key]; ok {
		t.Errorf("the source entry remains in the registry:\n%s", mustRead(t, filepath.Join(home, storeRegistryFileName)))
	}
	entry, ok := reg.Projects[newStore.Key]
	if !ok {
		t.Fatalf("the destination entry is missing from the registry")
	}
	if entry.MigratedFrom != oldStore.Key {
		t.Errorf("migrated_from = %q, want %q", entry.MigratedFrom, oldStore.Key)
	}
	if len(entry.Remotes) == 0 || !strings.Contains(strings.Join(entry.Remotes, " "), "adopted-project") {
		t.Errorf("the destination entry did not record the current remote: %v", entry.Remotes)
	}
	if !projectEntryClaimsPath(entry, newStore.resolvedPath) {
		t.Errorf("the destination entry did not record the current path %q: %v", newStore.resolvedPath, entry.Paths)
	}

	// The finding clears, the store commands agree, and a second run is a no-op.
	stdout, stderr, code = runCLI(t, "--root", root, "--json", "doctor")
	if code != 0 {
		t.Fatalf("doctor after adoption: stdout=%q stderr=%q", stdout, stderr)
	}
	assertNotContains(t, stdout, "store_key_changed", "store_dir_unreadable")
	stdout, stderr, code = runCLI(t, "--root", root, "store", "path")
	if code != 0 {
		t.Fatalf("store path after adoption: stdout=%q stderr=%q", stdout, stderr)
	}
	assertContainsAll(t, stdout, "key:     "+newStore.Key, "records: "+newStore.recordsDir())
	stdout, stderr, code = runCLI(t, "--root", root, "store", "adopt", "--from", oldStore.Key)
	if code != 0 {
		t.Fatalf("repeated adopt: stdout=%q stderr=%q", stdout, stderr)
	}
	assertContainsAll(t, stdout, "no work: no records remain under "+oldStore.Key)
}

// TestStoreAdoptMovesARePointedRemoteKey covers a remote-keyed project whose
// origin URL changes to a new key.
func TestStoreAdoptMovesARePointedRemoteKey(t *testing.T) {
	setStoreHome(t)
	root := newGitRepo(t)
	addOrigin(t, root, "git@github.com:travisennis/first-key.git")
	initHomeProject(t, root)
	oldStore, err := resolveStore(root)
	if err != nil {
		t.Fatal(err)
	}

	git(t, root, "remote", "set-url", "origin", "git@github.com:travisennis/second-key.git")
	newStore, err := resolveStore(root)
	if err != nil {
		t.Fatal(err)
	}
	stdout, stderr, code := runCLI(t, "--root", root, "store", "adopt", "--from", oldStore.Key)
	if code != 0 {
		t.Fatalf("adopt: stdout=%q stderr=%q", stdout, stderr)
	}
	assertContainsAll(t, stdout, "adopt 1 record(s) from "+oldStore.Key+" to "+newStore.Key)
	assertFileContainsAll(t, filepath.Join(newStore.recordsDir(), "active", "001.md"), "title: Stored task")
	if _, err := os.Stat(filepath.Join(oldStore.recordsDir(), "active", "001.md")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the old remote key still holds the record: %v", err)
	}
	var entry projectEntry
	reg, err := loadRegistry(storePathsOf(t, root).Root)
	if err != nil {
		t.Fatal(err)
	}
	entry = reg.Projects[newStore.Key]
	if entry.MigratedFrom != oldStore.Key {
		t.Errorf("migrated_from = %q, want %q", entry.MigratedFrom, oldStore.Key)
	}
	assertContainsAll(t, strings.Join(entry.Remotes, " "), "first-key", "second-key")
}

// TestStoreAdoptMovesBackToThePathKeyAfterRemoteRemoval covers the reverse
// transition: removing the origin moves the derived key back to the path key.
func TestStoreAdoptMovesBackToThePathKeyAfterRemoteRemoval(t *testing.T) {
	setStoreHome(t)
	root := newGitRepo(t)
	addOrigin(t, root, "git@github.com:travisennis/removed-key.git")
	initHomeProject(t, root)
	oldStore, err := resolveStore(root)
	if err != nil {
		t.Fatal(err)
	}
	git(t, root, "remote", "remove", "origin")
	newStore, err := resolveStore(root)
	if err != nil {
		t.Fatal(err)
	}
	if newStore.Kind != storeKindPath {
		t.Fatalf("the destination kind = %q, want %q", newStore.Kind, storeKindPath)
	}
	stdout, stderr, code := runCLI(t, "--root", root, "store", "adopt", "--from", oldStore.Key)
	if code != 0 {
		t.Fatalf("adopt: stdout=%q stderr=%q", stdout, stderr)
	}
	assertContainsAll(t, stdout, "adopt 1 record(s) from "+oldStore.Key+" to "+newStore.Key)
	assertFileContainsAll(t, filepath.Join(newStore.recordsDir(), "active", "001.md"), "title: Stored task")
}

// TestStoreAdoptMergesAnExistingDestination covers the merge: the current key's
// entry and records survive, the source observations are folded in, and the ID
// marks are merged by maximum.
func TestStoreAdoptMergesAnExistingDestination(t *testing.T) {
	home := setStoreHome(t)
	root := newGitRepo(t)
	initHomeProject(t, root)
	if got := createTask(t, root, "Source child", "--parent", "001"); got != "001a" {
		t.Fatalf("source child = %q, want 001a", got)
	}
	oldStore, err := resolveStore(root)
	if err != nil {
		t.Fatal(err)
	}
	if state, err := readProjectState(oldStore); err != nil || state.NextID != 2 || state.ChildSuffixMarks["001"] != "a" {
		t.Fatalf("source state = %+v (err %v), want next_id 2 and child mark a", state, err)
	}

	addOrigin(t, root, "git@github.com:travisennis/merge-key.git")
	newStore, err := resolveStore(root)
	if err != nil {
		t.Fatal(err)
	}
	// Seed the destination so its next allocation is 002, register it, and
	// create a record there. Its observations and creation time must survive.
	writeFile(t, newStore.statePath(), `{"version": 1, "next_id": 2}`)
	if _, stderr, code := runCLI(t, "--root", root, "store", "path"); code != 0 {
		t.Fatalf("store path: %s", stderr)
	}
	reg, err := loadRegistry(home)
	if err != nil {
		t.Fatal(err)
	}
	destinationEntry := reg.Projects[newStore.Key]
	if destinationEntry.Created == "" {
		t.Fatal("the fixture did not record the destination creation time")
	}
	if got := createTask(t, root, "Destination task"); got != "002" {
		t.Fatalf("destination task = %q, want 002", got)
	}

	stdout, stderr, code := runCLI(t, "--root", root, "store", "adopt", "--from", oldStore.Key)
	if code != 0 {
		t.Fatalf("adopt: stdout=%q stderr=%q", stdout, stderr)
	}
	assertContainsAll(t, stdout, "adopt 2 record(s) from "+oldStore.Key+" to "+newStore.Key)
	for _, id := range []string{"001", "001a", "002"} {
		assertFileContainsAll(t, filepath.Join(newStore.recordsDir(), "active", id+".md"), "id: "+id)
	}
	if _, err := os.Stat(filepath.Join(oldStore.recordsDir(), "active", "001.md")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the source record remains after the merge: %v", err)
	}
	if state, err := readProjectState(newStore); err != nil || state.NextID != 3 || state.ChildSuffixMarks["001"] != "a" {
		t.Errorf("merged state = %+v (err %v), want next_id 3 and child mark a", state, err)
	}
	reg, err = loadRegistry(home)
	if err != nil {
		t.Fatal(err)
	}
	merged := reg.Projects[newStore.Key]
	if merged.Created != destinationEntry.Created {
		t.Errorf("the destination creation time changed: got %q, want %q", merged.Created, destinationEntry.Created)
	}
	if merged.MigratedFrom != oldStore.Key {
		t.Errorf("migrated_from = %q, want %q", merged.MigratedFrom, oldStore.Key)
	}
	if !projectEntryClaimsPath(merged, newStore.resolvedPath) {
		t.Errorf("the destination entry did not keep the current path: %v", merged.Paths)
	}
}

// TestStoreAdoptRefusesConflictsWithoutForce covers the two destination states
// that are not a resume: the same relative path with different bytes, and the
// same ID in another bucket.
func TestStoreAdoptRefusesConflictsWithoutForce(t *testing.T) {
	t.Run("same path different bytes", func(t *testing.T) {
		setStoreHome(t)
		root := newGitRepo(t)
		initHomeProject(t, root)
		oldStore, err := resolveStore(root)
		if err != nil {
			t.Fatal(err)
		}
		addOrigin(t, root, "git@github.com:travisennis/conflict-key.git")
		newStore, err := resolveStore(root)
		if err != nil {
			t.Fatal(err)
		}
		destinationRecord := filepath.Join(newStore.recordsDir(), "active", "001.md")
		writeTaskFile(t, destinationRecord, "001", "Destination Version", "Pending", "")

		stdout, stderr, code := runCLI(t, "--root", root, "store", "adopt", "--from", oldStore.Key)
		if code != 1 {
			t.Fatalf("conflicting adopt: code = %d, want 1 (stdout=%q stderr=%q)", code, stdout, stderr)
		}
		assertContainsAll(t, stderr,
			"refusing to move",
			oldStore.displayPath(filepath.Join(oldStore.recordsDir(), "active", "001.md")),
			newStore.displayPath(destinationRecord),
			"different record",
			"--force",
		)
		assertFileContainsAll(t, filepath.Join(oldStore.recordsDir(), "active", "001.md"), "title: Stored task")
		assertFileContainsAll(t, destinationRecord, "title: Destination Version")

		// The preview fails the same conflict the real run would hit.
		stdout, stderr, code = runCLI(t, "--root", root, "--dry-run", "store", "adopt", "--from", oldStore.Key)
		if code != 1 {
			t.Fatalf("conflicting dry run: code = %d, want 1 (stdout=%q stderr=%q)", code, stdout, stderr)
		}
		assertContainsAll(t, stderr, "refusing to move", "different record", "--force")

		stdout, stderr, code = runCLI(t, "--root", root, "store", "adopt", "--from", oldStore.Key, "--force")
		if code != 0 {
			t.Fatalf("forced adopt: stdout=%q stderr=%q", stdout, stderr)
		}
		assertFileContainsAll(t, destinationRecord, "title: Stored task")
		if _, err := os.Stat(filepath.Join(oldStore.recordsDir(), "active", "001.md")); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("the forced move left the source record behind: %v", err)
		}
	})

	t.Run("same ID in another bucket", func(t *testing.T) {
		setStoreHome(t)
		root := newGitRepo(t)
		initHomeProject(t, root)
		oldStore, err := resolveStore(root)
		if err != nil {
			t.Fatal(err)
		}
		addOrigin(t, root, "git@github.com:travisennis/duplicate-id-key.git")
		newStore, err := resolveStore(root)
		if err != nil {
			t.Fatal(err)
		}
		otherBucket := filepath.Join(newStore.recordsDir(), "completed", "001.md")
		writeTaskFile(t, otherBucket, "001", "Completed Version", "Completed", "")

		stdout, stderr, code := runCLI(t, "--root", root, "store", "adopt", "--from", oldStore.Key)
		if code != 1 {
			t.Fatalf("duplicate-ID adopt: code = %d, want 1 (stdout=%q stderr=%q)", code, stdout, stderr)
		}
		assertContainsAll(t, stderr,
			"already holds a record with ID 001",
			oldStore.displayPath(filepath.Join(oldStore.recordsDir(), "active", "001.md")),
			newStore.displayPath(otherBucket),
			"--force",
		)

		stdout, stderr, code = runCLI(t, "--root", root, "store", "adopt", "--from", oldStore.Key, "--force")
		if code != 0 {
			t.Fatalf("forced duplicate-ID adopt: stdout=%q stderr=%q", stdout, stderr)
		}
		assertFileContainsAll(t, filepath.Join(newStore.recordsDir(), "active", "001.md"), "title: Stored task")
		assertFileContainsAll(t, otherBucket, "title: Completed Version")
	})
}

// TestStoreAdoptLeavesProjectFilesAlone pins the store-only boundary: adoption
// may write the destination store directory and the registry, but it must not
// rewrite the committed .ahm/.gitignore or docs/adr/index.md.
func TestStoreAdoptLeavesProjectFilesAlone(t *testing.T) {
	setStoreHome(t)
	root := newGitRepo(t)
	initHomeProject(t, root)
	oldStore, err := resolveStore(root)
	if err != nil {
		t.Fatal(err)
	}
	writeADRFile(t, root, "001-project-decision.md", "---\nstatus: accepted\ndate: 2026-09-01\n---\n# Project Decision\n\nBody.\n")
	writeFile(t, filepath.Join(root, "docs", "adr", "index.md"), "# stale project index\n")
	writeFile(t, filepath.Join(root, ".ahm", ".gitignore"), "# project-owned drift\n")
	beforeAhm := snapshotTree(t, filepath.Join(root, ".ahm"))
	beforeDocs := snapshotTree(t, filepath.Join(root, "docs"))

	addOrigin(t, root, "git@github.com:travisennis/store-only-key.git")
	newStore, err := resolveStore(root)
	if err != nil {
		t.Fatal(err)
	}
	stdout, stderr, code := runCLI(t, "--root", root, "store", "adopt", "--from", oldStore.Key)
	if code != 0 {
		t.Fatalf("adopt: stdout=%q stderr=%q", stdout, stderr)
	}
	assertTreeUnchanged(t, filepath.Join(root, ".ahm"), beforeAhm)
	assertTreeUnchanged(t, filepath.Join(root, "docs"), beforeDocs)
	assertFileContainsAll(t, filepath.Join(root, "docs", "adr", "index.md"), "stale project index")
	assertFileContainsAll(t, filepath.Join(root, ".ahm", ".gitignore"), "project-owned drift")
	assertFileContainsAll(t, filepath.Join(newStore.ProjectDir, gitignoreFileName), storeStateFileName, "tasks/index.md")
}

// TestStoreAdoptResumesAfterAnInterruptedMove covers the move's copy-before-
// remove recovery point.
func TestStoreAdoptResumesAfterAnInterruptedMove(t *testing.T) {
	setStoreHome(t)
	root := newGitRepo(t)
	initHomeProject(t, root)
	if got := createTask(t, root, "Second"); got != "002" {
		t.Fatalf("second task = %q, want 002", got)
	}
	oldStore, err := resolveStore(root)
	if err != nil {
		t.Fatal(err)
	}
	addOrigin(t, root, "git@github.com:travisennis/resume-key.git")
	newStore, err := resolveStore(root)
	if err != nil {
		t.Fatal(err)
	}

	interrupted := errors.New("interrupted")
	storeMigrateRecordHook = func(moved int) error {
		if moved == 1 {
			return interrupted
		}
		return nil
	}
	t.Cleanup(func() { storeMigrateRecordHook = nil })

	_, stderr, code := runCLI(t, "--root", root, "store", "adopt", "--from", oldStore.Key)
	if code != 1 {
		t.Fatalf("interrupted adopt: code = %d, want 1 (stderr=%q)", code, stderr)
	}
	assertContainsAll(t, stderr, "interrupted")
	if _, err := os.Stat(filepath.Join(newStore.recordsDir(), "active", "001.md")); err != nil {
		t.Errorf("the first record did not arrive: %v", err)
	}
	if _, err := os.Stat(filepath.Join(oldStore.recordsDir(), "active", "002.md")); err != nil {
		t.Errorf("the second record left the source before it was copied: %v", err)
	}

	storeMigrateRecordHook = nil
	stdout, stderr, code := runCLI(t, "--root", root, "store", "adopt", "--from", oldStore.Key)
	if code != 0 {
		t.Fatalf("resumed adopt: stdout=%q stderr=%q", stdout, stderr)
	}
	assertContainsAll(t, stdout, "adopt 1 record(s) from "+oldStore.Key+" to "+newStore.Key)
	for _, id := range []string{"001", "002"} {
		assertFileContainsAll(t, filepath.Join(newStore.recordsDir(), "active", id+".md"), "id: "+id)
	}
	if _, err := os.Stat(oldStore.recordsDir()); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the resumed adoption left the source records tree behind: %v", err)
	}
}

// TestStoreAdoptResumesAfterTheDestinationEntryWrite covers the interruption
// window after the destination registry entry is written but before the source
// is unregistered.
func TestStoreAdoptResumesAfterTheDestinationEntryWrite(t *testing.T) {
	home := setStoreHome(t)
	root := newGitRepo(t)
	initHomeProject(t, root)
	oldStore, err := resolveStore(root)
	if err != nil {
		t.Fatal(err)
	}
	addOrigin(t, root, "git@github.com:travisennis/boundary-key.git")
	newStore, err := resolveStore(root)
	if err != nil {
		t.Fatal(err)
	}

	interrupted := errors.New("interrupted after merge")
	storeAdoptBoundaryHook = func(stage string) error {
		if stage == "after-merge" {
			return interrupted
		}
		return nil
	}
	t.Cleanup(func() { storeAdoptBoundaryHook = nil })

	_, stderr, code := runCLI(t, "--root", root, "store", "adopt", "--from", oldStore.Key)
	if code != 1 {
		t.Fatalf("interrupted adopt: code = %d, want 1 (stderr=%q)", code, stderr)
	}
	assertContainsAll(t, stderr, "interrupted after merge")
	if _, err := os.Stat(filepath.Join(newStore.recordsDir(), "active", "001.md")); err != nil {
		t.Errorf("the record did not arrive before the boundary: %v", err)
	}
	reg, err := loadRegistry(home)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := reg.Projects[oldStore.Key]; !ok {
		t.Errorf("the source entry disappeared before the boundary")
	}
	if entry := reg.Projects[newStore.Key]; entry.MigratedFrom != oldStore.Key {
		t.Errorf("the destination entry = %+v, want migrated_from %q", entry, oldStore.Key)
	}

	storeAdoptBoundaryHook = nil
	stdout, stderr, code := runCLI(t, "--root", root, "store", "adopt", "--from", oldStore.Key)
	if code != 0 {
		t.Fatalf("resumed adopt: stdout=%q stderr=%q", stdout, stderr)
	}
	assertContainsAll(t, stdout, "unregister "+oldStore.Key)
	reg, err = loadRegistry(home)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := reg.Projects[oldStore.Key]; ok {
		t.Errorf("the source entry remains after the resumed adoption")
	}
	assertFileContainsAll(t, filepath.Join(newStore.recordsDir(), "index.md"), "Stored task")
}

// TestStoreAdoptWritesTheDestinationEntryBeforeDeletingTheSource uses the
// store-state write hook to inspect the registry immediately before the
// deletion write, when both entries must be present.
func TestStoreAdoptWritesTheDestinationEntryBeforeDeletingTheSource(t *testing.T) {
	home := setStoreHome(t)
	root := newGitRepo(t)
	initHomeProject(t, root)
	oldStore, err := resolveStore(root)
	if err != nil {
		t.Fatal(err)
	}
	addOrigin(t, root, "git@github.com:travisennis/order-key.git")
	newStore, err := resolveStore(root)
	if err != nil {
		t.Fatal(err)
	}

	registryPath := filepath.Join(home, storeRegistryFileName)
	writes := 0
	storeStateWriteHook = func(path string) {
		if path != registryPath {
			return
		}
		writes++
		if writes != 2 {
			return
		}
		reg, err := loadRegistry(home)
		if err != nil {
			t.Errorf("reading the registry before the deletion write: %v", err)
			return
		}
		if _, ok := reg.Projects[oldStore.Key]; !ok {
			t.Errorf("the source entry was gone before the deletion write")
		}
		if entry := reg.Projects[newStore.Key]; entry.MigratedFrom != oldStore.Key {
			t.Errorf("the destination entry before the deletion write = %+v, want migrated_from %q", entry, oldStore.Key)
		}
	}
	t.Cleanup(func() { storeStateWriteHook = func(string) {} })

	if _, stderr, code := runCLI(t, "--root", root, "store", "adopt", "--from", oldStore.Key); code != 0 {
		t.Fatalf("adopt: %s", stderr)
	}
	if writes < 2 {
		t.Errorf("registry writes = %d, want at least 2", writes)
	}
}

// TestStoreAdoptReportsNoWorkForAnEmptySourceWithoutEvidence covers the guard
// that keeps a mistyped registered key from being silently deleted.
func TestStoreAdoptReportsNoWorkForAnEmptySourceWithoutEvidence(t *testing.T) {
	home := setStoreHome(t)
	root := newGitRepo(t)
	initHomeProject(t, root)
	oldStore, err := resolveStore(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(oldStore.recordsDir(), "active", "001.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(oldStore.statePath()); err != nil {
		t.Fatal(err)
	}
	addOrigin(t, root, "git@github.com:travisennis/no-evidence-key.git")
	newStore, err := resolveStore(root)
	if err != nil {
		t.Fatal(err)
	}

	before := snapshotTree(t, home)
	stdout, stderr, code := runCLI(t, "--root", root, "store", "adopt", "--from", oldStore.Key)
	if code != 0 {
		t.Fatalf("adopt: stdout=%q stderr=%q", stdout, stderr)
	}
	assertContainsAll(t, stdout, "no work: no records remain under "+oldStore.Key)
	assertTreeUnchanged(t, home, before)
	reg, err := loadRegistry(home)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := reg.Projects[oldStore.Key]; !ok {
		t.Errorf("the no-work run deleted the source entry")
	}
	if _, ok := reg.Projects[newStore.Key]; ok {
		t.Errorf("the no-work run created the destination entry")
	}
	if _, err := os.Stat(newStore.ProjectDir); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the no-work run created the destination directory: %v", err)
	}
}

// TestStoreAdoptFinishesAnEmptySourceWithMoveEvidence covers the other half:
// a source whose records are already gone but whose state proves a move began
// is cleaned up and unregistered.
func TestStoreAdoptFinishesAnEmptySourceWithMoveEvidence(t *testing.T) {
	home := setStoreHome(t)
	root := newGitRepo(t)
	initHomeProject(t, root)
	oldStore, err := resolveStore(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(oldStore.recordsDir(), "active", "001.md")); err != nil {
		t.Fatal(err)
	}
	addOrigin(t, root, "git@github.com:travisennis/evidence-key.git")
	newStore, err := resolveStore(root)
	if err != nil {
		t.Fatal(err)
	}

	stdout, stderr, code := runCLI(t, "--root", root, "store", "adopt", "--from", oldStore.Key)
	if code != 0 {
		t.Fatalf("adopt: stdout=%q stderr=%q", stdout, stderr)
	}
	assertContainsAll(t, stdout, "adopt no records from "+oldStore.Key+" to "+newStore.Key, "unregister "+oldStore.Key)
	reg, err := loadRegistry(home)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := reg.Projects[oldStore.Key]; ok {
		t.Errorf("the source entry remains after the evidence-based cleanup")
	}
	if entry := reg.Projects[newStore.Key]; entry.MigratedFrom != oldStore.Key {
		t.Errorf("the destination entry = %+v, want migrated_from %q", entry, oldStore.Key)
	}
}

// TestStoreAdoptRefusesUnmanagedAndProjectModeRoots covers the command's
// project-scope guards.
func TestStoreAdoptRefusesUnmanagedAndProjectModeRoots(t *testing.T) {
	t.Run("project mode", func(t *testing.T) {
		setStoreHome(t)
		root := projectRoot(t)
		_, stderr, code := runCLI(t, "--root", root, "store", "adopt", "--from", "some-key")
		if code != 1 {
			t.Fatalf("project-mode adopt: code = %d, want 1 (stderr=%q)", code, stderr)
		}
		assertContainsAll(t, stderr, "store migrate --to home")
	})

	t.Run("unmanaged root", func(t *testing.T) {
		home := setStoreHome(t)
		root := t.TempDir()
		_, stderr, code := runCLI(t, "--root", root, "store", "adopt", "--from", "some-key")
		if code != 1 {
			t.Fatalf("unmanaged adopt: code = %d, want 1 (stderr=%q)", code, stderr)
		}
		assertContainsAll(t, stderr, "not a managed project")
		if _, err := os.Stat(filepath.Join(home, storeRegistryFileName)); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("the refused command created the registry: %v", err)
		}
	})

	t.Run("empty source key", func(t *testing.T) {
		setStoreHome(t)
		root := newGitRepo(t)
		initHomeProject(t, root)
		_, stderr, code := runCLI(t, "--root", root, "store", "adopt")
		if code != 2 {
			t.Fatalf("empty --from: code = %d, want 2 (stderr=%q)", code, stderr)
		}
		assertContainsAll(t, stderr, "store adopt requires --from")
	})
}

// TestStoreAdoptRejectsUnknownAndCurrentSourceKeys covers the explicit source
// requirement: no guessing, and no adoption from the key already in use.
func TestStoreAdoptRejectsUnknownAndCurrentSourceKeys(t *testing.T) {
	setStoreHome(t)
	root := newGitRepo(t)
	initHomeProject(t, root)
	store := storePathsOf(t, root)

	_, stderr, code := runCLI(t, "--root", root, "store", "adopt", "--from", "example.com/not-registered")
	if code != 1 {
		t.Fatalf("unknown source: code = %d, want 1 (stderr=%q)", code, stderr)
	}
	assertContainsAll(t, stderr, "is not registered in the store", "ahm store list")

	_, stderr, code = runCLI(t, "--root", root, "store", "adopt", "--from", store.Key)
	if code != 2 {
		t.Fatalf("current source: code = %d, want 2 (stderr=%q)", code, stderr)
	}
	assertContainsAll(t, stderr, "is the current project key")
}

// TestStoreAdoptRefusesTheProjectSelector keeps the command checkout-scoped:
// --project selects records without a checkout, which adoption cannot use.
func TestStoreAdoptRefusesTheProjectSelector(t *testing.T) {
	setStoreHome(t)
	root := newGitRepo(t)
	initHomeProject(t, root)
	_, stderr, code := runCLI(t, "--project", "anything", "store", "adopt", "--from", "some-key")
	if code != 2 {
		t.Fatalf("--project adopt: code = %d, want 2 (stderr=%q)", code, stderr)
	}
	assertContainsAll(t, stderr, "needs a checkout")
}

// TestStoreAdoptRefusesADestinationClaimedByAnotherKey covers the registry
// collision that no force flag may override.
func TestStoreAdoptRefusesADestinationClaimedByAnotherKey(t *testing.T) {
	home := setStoreHome(t)
	root := newGitRepo(t)
	addOrigin(t, root, "git@github.com:travisennis/collision-key.git")
	initHomeProject(t, root)
	store := storePathsOf(t, root)

	reg, err := loadRegistry(home)
	if err != nil {
		t.Fatal(err)
	}
	reg.Projects["github.com/travisennis/collision-owner"] = projectEntry{
		Key:     "github.com/travisennis/collision-owner",
		Kind:    storeKindRemote,
		Dir:     store.dirName(),
		Created: "2026-01-01T00:00:00Z",
	}
	writeRegistryFile(t, home, reg)

	_, stderr, code := runCLI(t, "--root", root, "store", "adopt", "--from", "github.com/travisennis/old-key")
	if code != 1 {
		t.Fatalf("collision adopt: code = %d, want 1 (stderr=%q)", code, stderr)
	}
	assertContainsAll(t, stderr, "refusing to adopt into", "collision-owner")
}

// TestStoreAdoptRefusesASourceThatDoesNotClaimTheCheckout covers the path claim
// that keeps adoption from pulling an unrelated backlog into this key.
func TestStoreAdoptRefusesASourceThatDoesNotClaimTheCheckout(t *testing.T) {
	home := setStoreHome(t)
	root := newGitRepo(t)
	initHomeProject(t, root)

	foreignKey := "github.com/travisennis/foreign"
	foreignDir := storeDirName(foreignKey)
	writeTaskFile(t,
		filepath.Join(home, storeProjectsDirName, foreignDir, storeRecordsDirName, "active", "001.md"),
		"001", "Foreign task", "Pending", "")
	reg, err := loadRegistry(home)
	if err != nil {
		t.Fatal(err)
	}
	reg.Projects[foreignKey] = projectEntry{
		Key:   foreignKey,
		Kind:  storeKindRemote,
		Dir:   foreignDir,
		Paths: []string{filepath.Join(t.TempDir(), "another-checkout")},
	}
	writeRegistryFile(t, home, reg)

	_, stderr, code := runCLI(t, "--root", root, "store", "adopt", "--from", foreignKey)
	if code != 1 {
		t.Fatalf("foreign-source adopt: code = %d, want 1 (stderr=%q)", code, stderr)
	}
	assertContainsAll(t, stderr, "does not claim", "ahm store list")
}

// TestStoreAdoptWarnsAboutRemainingStaleEntries covers a second stranded
// backlog that task 301a's trigger cannot report once the current key has
// records.
func TestStoreAdoptWarnsAboutRemainingStaleEntries(t *testing.T) {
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
	intermediateKey, _, _, err := projectKeyFor(root)
	if err != nil {
		t.Fatal(err)
	}
	if got := createTask(t, root, "Intermediate one"); got != "001" {
		t.Fatalf("intermediate task = %q, want 001", got)
	}
	git(t, root, "remote", "set-url", "origin", "git@github.com:travisennis/final-key.git")

	stdout, stderr, code := runCLI(t, "--root", root, "store", "adopt", "--from", pathKey)
	if code != 0 {
		t.Fatalf("adopt: stdout=%q stderr=%q", stdout, stderr)
	}
	assertContainsAll(t, stderr,
		"other stale store entries",
		intermediateKey,
		"ahm store list",
		"ahm store adopt --from",
	)
	assertNotContains(t, stdout, intermediateKey)
}

// TestStoreAdoptPlainReportsTheSameFields keeps the compact output in step with
// the structured report.
func TestStoreAdoptPlainReportsTheSameFields(t *testing.T) {
	setStoreHome(t)
	root := newGitRepo(t)
	initHomeProject(t, root)
	oldStore, err := resolveStore(root)
	if err != nil {
		t.Fatal(err)
	}
	addOrigin(t, root, "git@github.com:travisennis/plain-key.git")
	newStore, err := resolveStore(root)
	if err != nil {
		t.Fatal(err)
	}
	stdout, stderr, code := runCLI(t, "--root", root, "--plain", "--dry-run", "store", "adopt", "--from", oldStore.Key)
	if code != 0 {
		t.Fatalf("plain dry run: stdout=%q stderr=%q", stdout, stderr)
	}
	var report storeAdoptReport
	if err := json.Unmarshal([]byte(stdout), &report); err != nil {
		t.Fatalf("unmarshal %q: %v", stdout, err)
	}
	if report.From != oldStore.Key || report.To != newStore.Key || !report.DryRun {
		t.Errorf("report = %+v, want from %q to %q with dry_run", report, oldStore.Key, newStore.Key)
	}
	if len(report.Moved) != 1 || len(report.Written) == 0 || len(report.Unregistered) == 0 {
		t.Errorf("report = %+v, want one moved record, writes, and an unregister target", report)
	}
}
