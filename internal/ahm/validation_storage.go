package ahm

import (
	"errors"
	"fmt"
	"os"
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
	validateTaskDuplicateIDs(paths, tasks, report)
	validateTaskDuplicateTitles(paths, tasks, report)
	return tasks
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
		// absent and be skipped. adrFilePaths and taskFilePathsFor carry the
		// same guard for the same reason.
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
// The finding is report-only. It names both keys, the record count, and the
// manual repair, and reports whether it explained an empty current records
// directory so that validateStoreReadable does not call that empty directory
// corruption. Every stale entry that claims the checkout and holds records is
// reported, so a second stranded backlog cannot hide behind the first.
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
			"the project key changed from %s to %s: the old key holds %s and the current key has no task records; run 'ahm store list', move the records from %s to %s, run 'ahm index', then run 'ahm store unregister --project %s'",
			key, paths.store.Key, records,
			paths.store.displayPath(stale.recordsDir()),
			paths.store.displayPath(paths.store.recordsDir()),
			key,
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
	_, err := os.ReadDir(paths.recordsRoot)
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
