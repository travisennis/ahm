package ahm

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

func validateMetadata(root string, report *validationReport) error {
	_, metaErr := report.readMetadata(root)
	if metaErr != nil {
		if errors.Is(metaErr, os.ErrNotExist) {
			report.addError("metadata_missing", configMetadataRelPath, "workflow metadata is missing")
		} else {
			report.addError("metadata_corrupt", configMetadataRelPath, fmt.Sprintf("workflow metadata is corrupt: %v", metaErr))
		}
	}
	return metaErr
}

func validateManagedFiles(root string, paths workflowPaths, report *validationReport) []Task {
	// A records-only layout has no checkout to read metadata or records-in-project
	// drift from, so it checks only the store directory that holds the records.
	if paths.isRecordsOnly() {
		validateStoreReadable(paths, report, false)
	} else {
		metaErr := validateMetadata(root, report)
		validateRecordLocation(paths, metaErr, report)
	}
	tasks := validateTaskFiles(paths, report)
	validateTaskRecordsOutsideBuckets(paths, report)
	validateTaskDuplicateIDs(paths, tasks, report)
	validateTaskDuplicateTitles(paths, tasks, report)
	return tasks
}

// pathIdentity is one known path in the filesystem. Identity, not only
// spelling, matters: on a case-insensitive filesystem tasks/Active is the same
// directory as tasks/active, and the task scan reads it through the lowercase
// path.
type pathIdentity struct {
	path string
	info os.FileInfo
}

func pathIdentityFor(path string) pathIdentity {
	path = filepath.Clean(path)
	// Lstat keeps a symlinked state path from being followed: the walk itself
	// does not follow symbolic links, so the identity it compares must not
	// either.
	info, err := os.Lstat(path)
	if err != nil {
		info = nil
	}
	return pathIdentity{path: path, info: info}
}

func bucketIdentities(paths workflowPaths) []pathIdentity {
	identities := make([]pathIdentity, 0, len(taskBuckets))
	for _, bucket := range taskBuckets {
		identities = append(identities, pathIdentityFor(paths.tasksBucketDir(bucket)))
	}
	return identities
}

func matchesPathIdentity(path string, identities []pathIdentity) bool {
	clean := filepath.Clean(path)
	var info os.FileInfo
	for _, identity := range identities {
		if clean == identity.path {
			return true
		}
	}
	for _, identity := range identities {
		if identity.info == nil {
			continue
		}
		if info == nil {
			var err error
			info, err = os.Lstat(path)
			if err != nil {
				return false
			}
		}
		if os.SameFile(identity.info, info) {
			return true
		}
	}
	return false
}

func sameFileAs(info os.FileInfo, path string) bool {
	if info == nil {
		return false
	}
	other, err := os.Lstat(path)
	return err == nil && os.SameFile(info, other)
}

// validateTaskRecordsOutsideBuckets reports task records that sit inside the
// ahm-owned state directory that contains the records root but outside the
// active, completed, and cancelled buckets. No command reads a record there, so
// the backlog silently loses it. The walk is scoped to .ahm in project mode and
// the store's project directory in home mode. It descends through tasks/ and
// the buckets themselves so a record in a subdirectory, including the nested
// tasks/tasks/<bucket>/ shape, is found. A file directly inside a bucket is
// skipped because the task scan reads it. Generated indexes, the lock
// directory, retired state trees, and non-Markdown state files are skipped. A
// file is a record only when it parses as a task and its front-matter id
// matches its filename stem, mirroring adr_id_mismatch; a Markdown note without
// that front matter is not a stranded record and is ignored.
//
// A directory the walk cannot read produces one finding and is skipped, so one
// unreadable subdirectory cannot hide a record elsewhere in the owned root.
func validateTaskRecordsOutsideBuckets(paths workflowPaths, report *validationReport) {
	ownedRoot := filepath.Dir(paths.recordsRoot)
	recordsRoot := filepath.Clean(paths.recordsRoot)
	recordsRootInfo, _ := os.Lstat(recordsRoot)
	lockDir := filepath.Clean(paths.lockDir())
	lockDirs := []pathIdentity{pathIdentityFor(lockDir)}
	buckets := bucketIdentities(paths)
	// bucketDirNames records the spelling of each bucket directory the walk
	// actually visits, so a direct child file is skipped even when the bucket
	// was renamed only by case on a case-insensitive filesystem.
	bucketDirNames := make(map[string]bool, len(buckets))
	for _, bucket := range buckets {
		bucketDirNames[bucket.path] = true
	}
	// The retired research and ExecPlan trees, and the retired task scaffold
	// README, are project-owned now: ahm never inspects or reports them. They
	// exist only under the project's .ahm, never in a store project directory.
	// Keep these in step with the .ahm/ entries in retiredManagedFiles.
	var retiredDirs []pathIdentity
	var retiredFiles []pathIdentity
	if !paths.inStore() {
		for _, rel := range []string{"research", "exec-plans", ".research"} {
			retiredDirs = append(retiredDirs, pathIdentityFor(filepath.Join(ownedRoot, rel)))
		}
		retiredFiles = append(retiredFiles, pathIdentityFor(filepath.Join(ownedRoot, "tasks", "README.md")))
	}
	// The callback never returns an error; SkipDir prunes a subtree and every
	// other case continues the walk. WalkDir does not follow symbolic links,
	// which keeps the walk inside the owned root; a symlinked state directory
	// is therefore not scanned.
	_ = filepath.WalkDir(ownedRoot, func(path string, entry fs.DirEntry, walkErr error) error {
		clean := filepath.Clean(path)
		if walkErr != nil {
			// A directory removed while the walk ran is the same race a record
			// read already tolerates: the next command sees the new state.
			if errors.Is(walkErr, os.ErrNotExist) {
				return nil
			}
			// The owned root, the records root, and a bucket already have their
			// own findings: metadata_missing or store_dir_unreadable describes a
			// missing root, and task_dir_unreadable describes an unreadable
			// records root or bucket. Do not report the same failure twice.
			if clean == ownedRoot || clean == recordsRoot || sameFileAs(recordsRootInfo, path) || bucketDirNames[clean] || matchesPathIdentity(path, buckets) {
				return nil
			}
			if entry == nil || !entry.IsDir() {
				return nil
			}
			display := paths.displayPath(path)
			report.addError("task_dir_unreadable", display, fmt.Sprintf("could not read %s while checking for task records outside the buckets: %v", display, walkErr))
			return fs.SkipDir
		}
		if entry.IsDir() {
			if matchesPathIdentity(path, lockDirs) || matchesPathIdentity(path, retiredDirs) {
				return fs.SkipDir
			}
			// Buckets are descended, not skipped: their direct child records
			// are handled below, while a record in a bucket subdirectory is
			// invisible to the task scan and must be found here.
			if matchesPathIdentity(path, buckets) {
				bucketDirNames[clean] = true
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			// A symlink, device, or other non-regular entry is not a record this
			// validation reads; following a file symlink could leave the root.
			return nil
		}
		if bucketDirNames[filepath.Dir(clean)] {
			return nil
		}
		name := entry.Name()
		if matchesPathIdentity(path, retiredFiles) || !strings.HasSuffix(name, ".md") || name == "index.md" {
			return nil
		}
		data, err := report.cache.readFile(path)
		if err != nil {
			return nil
		}
		task, err := parseTaskFromData(data, path, "")
		if err != nil || task.meta["id"] == "" || task.ID != strings.TrimSuffix(name, ".md") {
			return nil
		}
		destination := paths.taskFile(bucketForStatus(task.Status), task.ID)
		display := paths.displayPath(path)
		report.addError("task_record_outside_bucket", display, fmt.Sprintf("a task record is outside the active, completed, and cancelled buckets, so no command reads it; move it to %s and run 'ahm index'", paths.displayPath(destination)))
		return nil
	})
}

// validateRecordLocation reports drift between the configured storage location
// and where the records actually are. It only reads: it never moves a record.
func validateRecordLocation(paths workflowPaths, metaErr error, report *validationReport) {
	if !paths.inStore() {
		return
	}
	// Records left in the project are drift whether or not the configuration is
	// present: the resolved mode is home, so no command reads them there.
	validateRecordsNotInProject(paths, report)
	// The store's directories appear with the first command that writes into
	// them, so a repository whose configuration is missing has not been installed
	// yet and cannot be missing them; `metadata_missing` already describes it.
	if !errors.Is(metaErr, os.ErrNotExist) {
		explainedByKeyChange := validateStoreKeyChanged(paths, report)
		validateStoreReadable(paths, report, explainedByKeyChange)
	}
}

// validateRecordsNotInProject reports task records that are still in the
// project while the mode is home. No command reads them there, so the mode and
// the records disagree and the finding is an error rather than a warning. The
// generated task indexes inside the project are ignored: they are derived,
// ignored by Git, and regenerated in the store.
func validateRecordsNotInProject(paths workflowPaths, report *validationReport) {
	project := workflowPathsFor(paths.projectRoot)
	records := 0
	for _, bucket := range []string{"active", "completed", "cancelled"} {
		dir := project.tasksBucketDir(bucket)
		// Stat before the read so a bucket path that exists but is not a
		// directory is reported the same way on every platform. os.ReadDir
		// cannot carry that distinction on Windows: syscall.ENOTDIR is
		// ERROR_PATH_NOT_FOUND there, and Errno.Is accepts it as
		// os.ErrNotExist, so a regular file at the bucket's path would read as
		// absent and be skipped. adrFilePaths carries the same exact-path guard
		// for the same reason.
		info, err := os.Stat(dir)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			report.addError("task_records_in_project", project.displayPath(dir), fmt.Sprintf("could not read %s while tasks_location is home: %v", project.displayPath(dir), err))
			continue
		}
		if !info.IsDir() {
			report.addError("task_records_in_project", project.displayPath(dir), fmt.Sprintf("%s is not a directory while tasks_location is home", project.displayPath(dir)))
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			report.addError("task_records_in_project", project.displayPath(dir), fmt.Sprintf("could not read %s while tasks_location is home: %v", project.displayPath(dir), err))
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir() && entry.Name() != "index.md" && strings.HasSuffix(entry.Name(), ".md") {
				records++
			}
		}
	}
	if records == 0 {
		return
	}
	message := fmt.Sprintf("%d task records remain in the project while tasks_location is home", records)
	if records == 1 {
		message = "a task record remains in the project while tasks_location is home"
	}
	report.addError("task_records_in_project", project.displayPath(project.tasksBucketDir("")), message)
}

// validateStoreKeyChanged reports a home-mode project whose derived store key
// moved away from the registry entry that still claims its resolved path. The
// key is derived per command, so adding, removing, or repointing a remote moves
// the project to a different store directory while the old one keeps the
// records; every read-only command then sees an empty backlog. The trigger is
// deliberately closed: the old entry still claims this checkout, holds at least
// one task record, and the current key holds none. A worktree or a second clone
// that shares one key records several paths on that one entry and never
// matches another key, so it is not reported.
//
// The finding is report-only. It names both keys and the record count, points
// at 'store adopt --from <old-key>' as the repair, and reports whether it
// explained an empty current records directory so that validateStoreReadable
// does not call that empty directory corruption. Every stale entry that claims
// the checkout and holds records is reported, so a second stranded backlog
// cannot hide behind the first.
func validateStoreKeyChanged(paths workflowPaths, report *validationReport) bool {
	if !paths.inStore() {
		return false
	}
	current, err := storeProjectRecordCount(paths.store.ProjectDir)
	if err != nil || current > 0 {
		return false
	}
	reg, err := loadRegistry(paths.store.Root)
	if err != nil {
		return false
	}
	reported := false
	for _, key := range registryKeys(reg) {
		if key == paths.store.Key {
			continue
		}
		entry := reg.Projects[key]
		if !projectEntryClaimsPath(entry, paths.store.resolvedPath) {
			continue
		}
		stale, err := storePathsForProjectEntry(paths.store.Root, key, entry)
		if err != nil {
			continue
		}
		staleRecords, err := storeProjectRecordCount(stale.ProjectDir)
		if err != nil || staleRecords == 0 {
			continue
		}
		records := fmt.Sprintf("%d task records", staleRecords)
		if staleRecords == 1 {
			records = "1 task record"
		}
		report.addError("store_key_changed", paths.displayPath(paths.recordsRoot), fmt.Sprintf(
			"the project key changed from %s to %s: the old key holds %s and the current key has no task records; run 'ahm store adopt --from %s'",
			key, paths.store.Key, records, key,
		))
		reported = true
	}
	return reported
}

// projectEntryClaimsPath reports whether a registry entry observed path as one
// of its project locations. Registry paths are symlink-resolved when ahm writes
// them, so an exact comparison matches the resolved path of the current
// checkout.
func projectEntryClaimsPath(entry projectEntry, path string) bool {
	for _, recorded := range entry.Paths {
		if recorded == path {
			return true
		}
	}
	return false
}

// validateStoreReadable reports a home-mode project whose store records
// directory is missing or unreadable. Every command then sees an empty
// backlog, so the finding is an error rather than a silently empty task list.
// A missing directory that store_key_changed explains is not reported again:
// the re-key finding already names the cause and the repair.
func validateStoreReadable(paths workflowPaths, report *validationReport, explainedByKeyChange bool) {
	blocked, err := firstNonDirectoryComponent(paths.recordsRoot)
	if err != nil {
		report.addError("store_dir_unreadable", paths.displayPath(paths.recordsRoot), fmt.Sprintf("the store's task records directory could not be read: %v", err))
		return
	}
	if blocked != "" {
		// Windows classifies a path below a regular file as os.ErrNotExist, so
		// ReadDir alone would call this missing. The path exists but is not a
		// directory, which is unreadable rather than absent.
		report.addError("store_dir_unreadable", paths.displayPath(paths.recordsRoot), fmt.Sprintf("the store's task records directory could not be read: %s is not a directory", paths.displayBlockedPath(blocked)))
		return
	}
	_, err = os.ReadDir(paths.recordsRoot)
	if err == nil {
		return
	}
	if explainedByKeyChange && errors.Is(err, os.ErrNotExist) {
		return
	}
	message := "the store's task records directory is missing"
	if !errors.Is(err, os.ErrNotExist) {
		message = fmt.Sprintf("the store's task records directory could not be read: %v", err)
	}
	report.addError("store_dir_unreadable", paths.displayPath(paths.recordsRoot), message)
}
