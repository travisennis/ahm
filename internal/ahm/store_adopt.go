package ahm

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

// `ahm store adopt --from <key>` moves a stale home-store project key's records
// into the current key's directory. A project's key is derived on every command,
// so adding, removing, or repointing a remote changes the directory the project
// reads while the old directory keeps the backlog. Detection reports that split;
// adoption is the repair.
//
// The command is project-scoped and home-mode only. It requires an exact source
// key, refuses a source entry that does not claim this checkout, and moves
// records with the same copy-before-remove protocol as `store migrate`. The
// destination entry is written before the destination indexes and source
// cleanup, and the source entry is deleted last, so every interruption is
// finished by repeating the same command.

// storeAdoptReport is the structured result of `ahm store adopt`.
type storeAdoptReport struct {
	From string `json:"from"`
	To   string `json:"to"`
	// DryRun is explicit on a preview, including a no-work preview, so the
	// payload cannot be mistaken for a real run.
	DryRun bool `json:"dry_run,omitempty"`

	// Moved is every record the run moved, with the source and destination
	// paths. Both are store-root-relative because both ends are store project
	// directories.
	Moved []storeMoveReport `json:"moved"`
	// Written and Removed are the non-record files the run changes.
	Written []string `json:"written"`
	Removed []string `json:"removed"`
	// Unregistered names the source key when this run deleted its registry
	// entry; a dry run sets it when the run would delete the entry. A resume
	// that finds the entry already gone leaves it empty.
	Unregistered string `json:"unregistered,omitempty"`
}

func (r *storeAdoptReport) addWritten(path string) { r.Written = append(r.Written, path) }
func (r *storeAdoptReport) addRemoved(path string) { r.Removed = append(r.Removed, path) }

func (r storeAdoptReport) empty() bool {
	return len(r.Moved) == 0 && len(r.Written) == 0 && len(r.Removed) == 0 && r.Unregistered == ""
}

// RenderText prints the actions the run took, or, in dry-run mode, the actions
// it would take.
func (r storeAdoptReport) RenderText(w io.Writer) error {
	write := func(format string, args ...any) error {
		_, err := fmt.Fprintf(w, format+"\n", args...)
		return err
	}
	if r.empty() {
		return write("no work: no records remain under %s", r.From)
	}
	prefix := ""
	if r.DryRun {
		prefix = "would "
	}
	if len(r.Moved) == 0 {
		if err := write("%sadopt no records from %s to %s", prefix, r.From, r.To); err != nil {
			return err
		}
	} else {
		if err := write("%sadopt %d record(s) from %s to %s", prefix, len(r.Moved), r.From, r.To); err != nil {
			return err
		}
	}
	for _, move := range r.Moved {
		if err := write("  %s -> %s", move.From, move.To); err != nil {
			return err
		}
	}
	for _, path := range r.Written {
		if err := write("%swrite %s", prefix, path); err != nil {
			return err
		}
	}
	for _, path := range r.Removed {
		if err := write("%sremove %s", prefix, path); err != nil {
			return err
		}
	}
	if r.Unregistered != "" {
		if err := write("%sunregister %s", prefix, r.Unregistered); err != nil {
			return err
		}
	}
	return nil
}

// storeAdoptCommand is the `store adopt` subcommand.
func (a *app) storeAdoptCommand() *cobra.Command {
	var from string
	cmd := &cobra.Command{
		Use:   "adopt --from <key>",
		Short: "Move a changed project's records into the current key",
		Long: `Move the task records of a named stale home-store project key into this
checkout's current key.

A project's store key is derived on every command. When adding, removing, or
repointing a remote changes the key, the old key's directory keeps the records
while the new key reads an empty directory. 'ahm store list' shows the keys;
'ahm doctor' and 'ahm status' report the split; this command repairs it.

--from requires the exact source key. The command never infers or auto-merges a
source: a renamed remote can mean a fork or a second project, and the source
entry must already claim this checkout's resolved path. Adoption is
project-scoped and requires tasks_location home; a project-mode repository must
run 'ahm store migrate --to home' first.

The move copies each record atomically into the current key's directory and
removes it from the source only after the copy. It merges the source entry's
remotes, paths, and task ID marks into the surviving current entry, records the
source key as migrated_from, regenerates the destination task indexes, writes
the destination store's .gitignore, and deletes the source registry entry only
after the records and source indexes are gone. The source directory and its
project.json remain. Repeating the command finishes an interrupted run.

A destination record with the same relative path and different bytes, or the
same ID in another bucket, is refused unless --force is given. A forced run
overwrites the first and moves the second beside its duplicate ID; ahm never
leaves one record in two places.

Paths in this command's text and refusals are relative to the store root
(store:projects/<dir>/...) because adoption spans two store project
directories. Other store commands keep project-directory-relative paths.

Supports --dry-run, --json, --plain, and --text output.

Examples:
  ahm store list
  ahm --dry-run store adopt --from <old-key>
  ahm store adopt --from <old-key>`,
		Args: noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.detectRootForCheckout(); err != nil {
				return err
			}
			if err := a.refuseUnmanagedStoreRoot(); err != nil {
				return err
			}
			if strings.TrimSpace(from) == "" {
				return usageError("store adopt requires --from <key>\n  ahm store adopt --from <key>")
			}
			return a.storeAdopt(from, a.opts.force)
		},
	}
	cmd.Flags().StringVar(&from, "from", "", "Store key to adopt records from")
	return cmd
}

// adoptionTargets is the resolved pair of store project directories and the
// registry entries that own them.
type adoptionTargets struct {
	From             string
	To               string
	Destination      storePaths
	SourcePaths      workflowPaths
	DestinationPaths workflowPaths
	SourceEntry      projectEntry
	NoWork           bool
	Force            bool
}

// adoptionPlan is the authoritative re-read taken under both record locks.
// A dry run takes the same plan without locks and without writes.
type adoptionPlan struct {
	Targets            adoptionTargets
	SourcePaths        workflowPaths
	DestinationPaths   workflowPaths
	SourceEntry        projectEntry
	SourceState        projectState
	DestinationRecords int
	NoWork             bool
}

// storeAdoptBoundaryHook is replaced by tests; it runs between the destination
// registry write and destination index regeneration, mirroring
// storeMigrateCommitHook.
var storeAdoptBoundaryHook func(stage string) error

// storeAdopt resolves the pair, plans under both record locks, and applies the
// move. A dry run takes no lock and writes nothing.
func (a *app) storeAdopt(fromKey string, force bool) error {
	defer a.emitWarnings()

	targets, err := a.resolveAdoptionTargets(fromKey)
	if err != nil {
		return err
	}
	targets.Force = force
	if targets.NoWork {
		return a.emit(storeAdoptReport{From: targets.From, To: targets.To, DryRun: a.opts.dryRun})
	}

	var plan adoptionPlan
	report := storeAdoptReport{From: targets.From, To: targets.To, DryRun: a.opts.dryRun}
	err = a.withAdoptionRecordLocks(targets.SourcePaths, targets.DestinationPaths, !a.opts.dryRun, func() error {
		planned, plannedReport, err := a.planStoreAdoption(targets)
		if err != nil {
			return err
		}
		plan, report = planned, plannedReport
		if plan.NoWork || a.opts.dryRun {
			return nil
		}
		return a.applyStoreAdoption(plan, &report)
	})
	if err != nil {
		return err
	}
	if !a.opts.dryRun && !plan.NoWork {
		a.warnRemainingStaleEntries(plan.DestinationPaths, plan.Targets.From)
	}
	return a.emit(report)
}

// resolveAdoptionTargets resolves the two store locations, validates the source
// entry, and handles the no-work cases that do not need a lock.
func (a *app) resolveAdoptionTargets(fromKey string) (adoptionTargets, error) {
	fromKey = strings.TrimSpace(fromKey)
	if fromKey == "" {
		return adoptionTargets{}, usageError("store adopt requires --from <key>\n  ahm store adopt --from <key>")
	}
	if !a.workflowPaths().inStore() {
		return adoptionTargets{}, fmt.Errorf("store adopt requires tasks_location home; run 'ahm store migrate --to home' first")
	}
	destination, err := a.storePathsFor()
	if err != nil {
		return adoptionTargets{}, err
	}
	if destination.Root == "" || destination.ProjectDir == "" {
		return adoptionTargets{}, fmt.Errorf("adopting a store project needs a resolved store location")
	}
	if fromKey == destination.Key {
		return adoptionTargets{}, usageError(fmt.Sprintf("--from %s is the current project key; there is nothing to adopt", fromKey))
	}

	destinationPaths := workflowPathsForStore(a.opts.root, destination)
	reg, err := loadRegistry(destination.Root)
	if err != nil {
		return adoptionTargets{}, err
	}

	// A second registry key claiming the destination directory would mix two
	// backlogs. The directory is the authority for the mapping, so no force
	// override can make this safe.
	var claimedBy []string
	for key, entry := range reg.Projects {
		if key == destination.Key {
			continue
		}
		dir := entry.Dir
		if dir == "" {
			dir = storeDirName(key)
		}
		if dir == destination.dirName() {
			claimedBy = append(claimedBy, key)
		}
	}
	if len(claimedBy) > 0 {
		sort.Strings(claimedBy)
		return adoptionTargets{}, fmt.Errorf(
			"refusing to adopt into %s: that store directory is registered to %s, not %s",
			destination.displayPath(destination.ProjectDir), strings.Join(claimedBy, ", "), destination.Key,
		)
	}

	sourceEntry, sourceExists := reg.Projects[fromKey]
	destinationEntry, destinationExists := reg.Projects[destination.Key]
	targets := adoptionTargets{
		From:             fromKey,
		To:               destination.Key,
		Destination:      destination,
		DestinationPaths: destinationPaths,
	}

	if !sourceExists {
		fallback := adoptionFallbackDir(destination.Root, fromKey)
		count, err := storeProjectRecordCount(fallback)
		if err != nil {
			return adoptionTargets{}, err
		}
		if count > 0 {
			return adoptionTargets{}, fmt.Errorf(
				"project key %s is not registered in the store, but its derived directory %s holds %d task record(s); run 'ahm store list' to find the registered source key",
				fromKey, destination.displayPath(fallback), count,
			)
		}
		if !destinationExists || destinationEntry.MigratedFrom != fromKey {
			return adoptionTargets{}, fmt.Errorf(
				"project key %s is not registered in the store; run 'ahm store list' to find the source key",
				fromKey,
			)
		}
		targets.NoWork = true
		return targets, nil
	}

	source, err := storePathsForProjectEntry(destination.Root, fromKey, sourceEntry)
	if err != nil {
		return adoptionTargets{}, err
	}
	sourcePaths := workflowPathsForStore(a.opts.root, source)
	targets.SourcePaths = sourcePaths
	targets.SourceEntry = sourceEntry

	if !projectEntryClaimsPath(sourceEntry, destination.resolvedPath) {
		return adoptionTargets{}, fmt.Errorf(
			"source key %s does not claim this checkout (%s); run 'ahm store list' to find the key that recorded this path",
			fromKey, destination.resolvedPath,
		)
	}

	sourceCount, err := storeProjectRecordCount(source.ProjectDir)
	if err != nil {
		return adoptionTargets{}, err
	}
	if sourceCount == 0 {
		_, stateErr := readProjectState(source)
		if stateErr != nil && !errors.Is(stateErr, fs.ErrNotExist) {
			return adoptionTargets{}, stateErr
		}
		destinationCount, err := storeProjectRecordCount(destination.ProjectDir)
		if err != nil {
			return adoptionTargets{}, err
		}
		evidence := destinationCount > 0 || stateErr == nil || (destinationExists && destinationEntry.MigratedFrom == fromKey)
		if !evidence {
			targets.NoWork = true
		}
	}
	return targets, nil
}

// adoptionFallbackDir is the directory the key derives when the registry no
// longer names it. A custom directory name cannot be recovered once the entry is
// gone, so the command refuses a non-empty fallback rather than guessing.
func adoptionFallbackDir(root string, key string) string {
	return filepath.Join(root, storeProjectsDirName, storeDirName(key))
}

// withAdoptionRecordLocks holds both store directories' record locks for a real
// adoption. A dry run takes no lock. The locks are acquired in sorted path
// order and released in reverse, so two concurrent adoptions cannot deadlock.
func (a *app) withAdoptionRecordLocks(from, to workflowPaths, mutating bool, f func() error) (resultErr error) {
	if !mutating {
		return f()
	}
	if from.lockDir() == to.lockDir() {
		return fmt.Errorf("refusing to adopt: both store directories use the same lock %s", from.displayPath(from.lockDir()))
	}
	paths := []workflowPaths{from, to}
	sort.Slice(paths, func(i, j int) bool {
		return paths[i].lockDir() < paths[j].lockDir()
	})
	var releases []func() error
	defer func() {
		for i := len(releases) - 1; i >= 0; i-- {
			resultErr = errors.Join(resultErr, releases[i]())
		}
	}()
	for _, p := range paths {
		release, err := acquireWorkflowRecordLock(p)
		if err != nil {
			return err
		}
		releases = append(releases, release)
	}
	return f()
}

// planStoreAdoption re-reads the registry, both state files, the destination
// record count, and the source records. A real run calls it with both record
// locks held, so no write can land between these reads and the first copy.
func (a *app) planStoreAdoption(targets adoptionTargets) (adoptionPlan, storeAdoptReport, error) {
	report := storeAdoptReport{From: targets.From, To: targets.To, DryRun: a.opts.dryRun}
	plan := adoptionPlan{
		Targets:          targets,
		SourcePaths:      targets.SourcePaths,
		DestinationPaths: targets.DestinationPaths,
	}
	reg, err := loadRegistry(targets.Destination.Root)
	if err != nil {
		return plan, report, err
	}
	destinationEntry, destinationExists := reg.Projects[targets.To]
	if destinationExists {
		dir := destinationEntry.Dir
		if dir == "" {
			dir = storeDirName(targets.To)
		}
		if dir != targets.Destination.dirName() {
			return plan, report, fmt.Errorf("the destination registry entry changed while adoption was starting; retry the command")
		}
	}
	plan.DestinationRecords, err = storeProjectRecordCount(targets.Destination.ProjectDir)
	if err != nil {
		return plan, report, err
	}
	if _, stateErr := readProjectState(targets.Destination); stateErr != nil && !errors.Is(stateErr, fs.ErrNotExist) {
		return plan, report, stateErr
	}

	sourceEntry, sourceExists := reg.Projects[targets.From]
	if !sourceExists {
		fallback := adoptionFallbackDir(targets.Destination.Root, targets.From)
		count, err := storeProjectRecordCount(fallback)
		if err != nil {
			return plan, report, err
		}
		if count > 0 {
			return plan, report, fmt.Errorf(
				"project key %s disappeared from the store while adoption was starting, but %s holds %d task record(s)",
				targets.From, targets.Destination.displayPath(fallback), count,
			)
		}
		if err := verifyAdoptionAlreadyGone(reg, targets.Destination, targets.From); err != nil {
			return plan, report, err
		}
		plan.NoWork = true
		return plan, report, nil
	}

	plan.SourceEntry = sourceEntry
	if sourceEntry.Dir != targets.SourceEntry.Dir {
		return plan, report, fmt.Errorf("the source registry entry changed while adoption was starting; retry the command")
	}
	if !projectEntryClaimsPath(sourceEntry, targets.Destination.resolvedPath) {
		return plan, report, fmt.Errorf(
			"source key %s no longer claims this checkout (%s); run 'ahm store list'",
			targets.From, targets.Destination.resolvedPath,
		)
	}
	source, err := storePathsForProjectEntry(targets.Destination.Root, targets.From, sourceEntry)
	if err != nil {
		return plan, report, err
	}
	sourcePaths := workflowPathsForStore(a.opts.root, source)
	plan.SourcePaths = sourcePaths
	files, err := taskFilePathsFor(sourcePaths)
	if err != nil {
		return plan, report, err
	}
	sourceState, stateErr := readProjectState(source)
	if stateErr != nil && !errors.Is(stateErr, fs.ErrNotExist) {
		return plan, report, stateErr
	}
	plan.SourceState = sourceState

	if len(files) == 0 {
		evidence := plan.DestinationRecords > 0 || stateErr == nil ||
			(destinationExists && destinationEntry.MigratedFrom == targets.From)
		if !evidence {
			plan.NoWork = true
			return plan, report, nil
		}
	}

	if !targets.Force {
		if err := refuseRecordConflicts(sourcePaths, targets.DestinationPaths, files, storeRootPathRenderer); err != nil {
			return plan, report, err
		}
	}

	for _, file := range files {
		dst, err := migratedRecordPath(sourcePaths, targets.DestinationPaths, file.Path)
		if err != nil {
			return plan, report, err
		}
		report.Moved = append(report.Moved, storeMoveReport{
			From: sourcePaths.store.displayPath(file.Path),
			To:   targets.DestinationPaths.store.displayPath(dst),
		})
	}

	if !a.opts.dryRun {
		return plan, report, nil
	}

	// The preview runs the same pipeline without locks or writes. It parses the
	// source records before switching layouts, then preloads the destination
	// task cache with exactly the records that would arrive, so the generated
	// destination index describes the result rather than the empty directory.
	if len(files) > 0 {
		tasks, taskErr := collectTasksForPaths(sourcePaths)
		if taskErr != nil {
			if tasks == nil {
				return plan, report, taskErr
			}
			a.addWarning("some task files could not be parsed and were skipped: %s", taskErr)
		}
		a.useWorkflowPaths(targets.DestinationPaths)
		a.tasksCache = tasks
	} else {
		a.useWorkflowPaths(targets.DestinationPaths)
		a.invalidateTasks()
	}
	if err := a.regenerateMigratedIndexes(targets.DestinationPaths, false, &report, storeRootPathRenderer); err != nil {
		return plan, report, err
	}
	if err := a.writeMigratedStoreGitignore(targets.DestinationPaths, &report, storeRootPathRenderer); err != nil {
		return plan, report, err
	}
	if err := a.removeSourceIndexes(sourcePaths, &report, storeRootPathRenderer); err != nil {
		return plan, report, err
	}
	report.Unregistered = targets.From
	return plan, report, nil
}

// applyStoreAdoption performs the real move after the authoritative plan. Every
// write after the first record copy is idempotent, and the source entry is
// deleted last.
func (a *app) applyStoreAdoption(plan adoptionPlan, report *storeAdoptReport) error {
	moved, err := moveTaskRecords(plan.SourcePaths, plan.DestinationPaths)
	if err != nil {
		return err
	}
	report.Moved = nil
	for _, src := range moved {
		dst, err := migratedRecordPath(plan.SourcePaths, plan.DestinationPaths, src)
		if err != nil {
			return err
		}
		report.Moved = append(report.Moved, storeMoveReport{
			From: plan.SourcePaths.store.displayPath(src),
			To:   plan.DestinationPaths.store.displayPath(dst),
		})
	}

	a.useWorkflowPaths(plan.DestinationPaths)
	a.invalidateTasks()
	if plan.DestinationRecords+len(moved) > 0 {
		if err := a.initializeTaskIDMarks(plan.DestinationPaths); err != nil {
			return err
		}
	}
	if err := mergeStoreAdoption(plan.DestinationPaths, plan.Targets.From, plan.SourceEntry, plan.SourceState); err != nil {
		return err
	}
	if storeAdoptBoundaryHook != nil {
		if err := storeAdoptBoundaryHook("after-merge"); err != nil {
			return err
		}
	}
	if err := a.regenerateMigratedIndexes(plan.DestinationPaths, false, report, storeRootPathRenderer); err != nil {
		return err
	}
	if err := a.writeMigratedStoreGitignore(plan.DestinationPaths, report, storeRootPathRenderer); err != nil {
		return err
	}
	if err := a.removeSourceIndexes(plan.SourcePaths, report, storeRootPathRenderer); err != nil {
		return err
	}
	pruneEmptyRecordsDirs(plan.SourcePaths)

	err = unregisterAdoptedSource(plan.DestinationPaths, plan.Targets.From, plan.SourceEntry)
	if errors.Is(err, errAdoptionSourceAlreadyUnregistered) {
		return nil
	}
	if err != nil {
		return err
	}
	report.Unregistered = plan.Targets.From
	return nil
}

// writeMigratedStoreGitignore writes only the managed .gitignore inside the
// destination store project directory. Adoption changes no project file, so the
// committed .ahm/.gitignore is deliberately left alone.
func (a *app) writeMigratedStoreGitignore(to workflowPaths, report migratedFileReport, render migratedPathRenderer) error {
	if !to.inStore() {
		return nil
	}
	for _, gitignore := range to.managedGitignores() {
		if !pathWithin(to.store.ProjectDir, gitignore.path) {
			continue
		}
		if err := a.writeMigratedFile(to, gitignore.path, gitignore.content, report, render); err != nil {
			return err
		}
	}
	return nil
}

// mergeStoreAdoption folds the source state marks into the destination state and
// writes the surviving destination registry entry. The source entry remains, so
// a crash before index regeneration or source cleanup is resumable.
func mergeStoreAdoption(destinationPaths workflowPaths, sourceKey string, sourceEntry projectEntry, sourceState projectState) error {
	if !destinationPaths.inStore() || destinationPaths.store.Root == "" {
		return fmt.Errorf("merging a store adoption needs a resolved destination store")
	}
	return withStoreStateLock(destinationPaths.store, func() error {
		reg, err := loadRegistry(destinationPaths.store.Root)
		if err != nil {
			return err
		}
		current, exists := reg.Projects[sourceKey]
		if !exists {
			return verifyAdoptionAlreadyGone(reg, destinationPaths.store, sourceKey)
		}
		if current.Dir != sourceEntry.Dir {
			return fmt.Errorf("the source registry entry changed during adoption; retry the command")
		}
		if !projectEntryClaimsPath(current, destinationPaths.store.resolvedPath) {
			return fmt.Errorf("source key %s no longer claims this checkout (%s)", sourceKey, destinationPaths.store.resolvedPath)
		}

		if sourceState.NextID > 0 || len(sourceState.ChildSuffixMarks) > 0 {
			if err := mutateProjectStateLocked(destinationPaths, func(state *projectState) {
				state.NextID = higherTaskIDCounter(sourceState.NextID, state.NextID)
				for parent, suffix := range sourceState.ChildSuffixMarks {
					raiseChildSuffixMark(state, parent, suffix)
				}
			}); err != nil {
				return err
			}
		}

		destinationEntry, destinationExists := reg.Projects[destinationPaths.store.Key]
		if !destinationExists {
			destinationEntry = projectEntry{
				Key:     destinationPaths.store.Key,
				Kind:    destinationPaths.store.Kind,
				Dir:     destinationPaths.store.dirName(),
				Created: current.Created,
			}
			if destinationEntry.Created == "" {
				destinationEntry.Created = time.Now().Format(time.RFC3339)
			}
		} else {
			if destinationEntry.Key == "" {
				destinationEntry.Key = destinationPaths.store.Key
			}
			if destinationEntry.Kind == "" {
				destinationEntry.Kind = destinationPaths.store.Kind
			}
			if destinationEntry.Dir == "" {
				destinationEntry.Dir = destinationPaths.store.dirName()
			}
		}
		for _, remote := range current.Remotes {
			destinationEntry.Remotes = appendUniqueString(destinationEntry.Remotes, remote)
		}
		for _, path := range current.Paths {
			destinationEntry.Paths = appendUniqueString(destinationEntry.Paths, path)
		}
		destinationEntry.Remotes = appendUniqueString(destinationEntry.Remotes, redactRemote(destinationPaths.store.rawRemote))
		destinationEntry.Paths = appendUniqueString(destinationEntry.Paths, destinationPaths.store.resolvedPath)
		destinationEntry.MigratedFrom = sourceKey
		reg.Projects[destinationPaths.store.Key] = destinationEntry

		// Deliberately keep the source entry: it is the registry's evidence that
		// this adoption still has indexes and cleanup to finish.
		return writeRegistry(destinationPaths.store.Root, reg)
	})
}

// errAdoptionSourceAlreadyUnregistered is returned by unregisterAdoptedSource
// when the source entry is already gone and the destination provenance proves
// the adoption completed. The command treats it as success.
var errAdoptionSourceAlreadyUnregistered = errors.New("adoption source already unregistered")

// verifyAdoptionAlreadyGone validates the state after the source entry is gone:
// the destination entry must name the source key as migrated_from, and the
// fallback source directory must hold no records.
func verifyAdoptionAlreadyGone(reg registry, destination storePaths, sourceKey string) error {
	destinationEntry, ok := reg.Projects[destination.Key]
	if !ok || destinationEntry.MigratedFrom != sourceKey {
		return fmt.Errorf(
			"source key %s is not registered, and the destination entry does not record it as migrated_from; run 'ahm store list'",
			sourceKey,
		)
	}
	fallback := adoptionFallbackDir(destination.Root, sourceKey)
	count, err := storeProjectRecordCount(fallback)
	if err != nil {
		return err
	}
	if count > 0 {
		return fmt.Errorf(
			"source key %s is not registered, but its derived directory %s still holds %d task record(s); refusing to guess",
			sourceKey, destination.displayPath(fallback), count,
		)
	}
	return nil
}

// unregisterAdoptedSource deletes the source registry entry as the last durable
// step. It verifies the entry still names the expected directory and claims this
// checkout, and that no record remains under it.
func unregisterAdoptedSource(destinationPaths workflowPaths, sourceKey string, sourceEntry projectEntry) error {
	if !destinationPaths.inStore() || destinationPaths.store.Root == "" {
		return fmt.Errorf("unregistering an adopted source needs a resolved destination store")
	}
	return withStoreStateLock(destinationPaths.store, func() error {
		reg, err := loadRegistry(destinationPaths.store.Root)
		if err != nil {
			return err
		}
		current, exists := reg.Projects[sourceKey]
		if !exists {
			if err := verifyAdoptionAlreadyGone(reg, destinationPaths.store, sourceKey); err != nil {
				return err
			}
			return errAdoptionSourceAlreadyUnregistered
		}
		if current.Dir != sourceEntry.Dir {
			return fmt.Errorf("source registry entry %s changed during adoption; refusing to unregister it", sourceKey)
		}
		if !projectEntryClaimsPath(current, destinationPaths.store.resolvedPath) {
			return fmt.Errorf("source key %s no longer claims this checkout (%s); refusing to unregister it", sourceKey, destinationPaths.store.resolvedPath)
		}
		source, err := storePathsForProjectEntry(destinationPaths.store.Root, sourceKey, current)
		if err != nil {
			return err
		}
		count, err := storeProjectRecordCount(source.ProjectDir)
		if err != nil {
			return err
		}
		if count != 0 {
			return fmt.Errorf("refusing to unregister %s: its store directory still holds %d task record(s)", sourceKey, count)
		}
		delete(reg.Projects, sourceKey)
		return writeRegistry(destinationPaths.store.Root, reg)
	})
}

// warnRemainingStaleEntries reports other registry entries that still claim
// this checkout and hold records. Detection only fires while the current key is
// empty, so after a successful adoption this warning is the only surface that
// keeps a second stranded backlog visible.
func (a *app) warnRemainingStaleEntries(destinationPaths workflowPaths, adoptedKey string) {
	if !destinationPaths.inStore() {
		return
	}
	reg, err := loadRegistry(destinationPaths.store.Root)
	if err != nil {
		a.addWarning("could not check for other stale store entries: %v", err)
		return
	}
	var keys []string
	for key, entry := range reg.Projects {
		if key == destinationPaths.store.Key || key == adoptedKey {
			continue
		}
		if !projectEntryClaimsPath(entry, destinationPaths.store.resolvedPath) {
			continue
		}
		if entry.Dir == "" || !validStoreDirName(entry.Dir) {
			continue
		}
		count, err := storeProjectRecordCount(filepath.Join(destinationPaths.store.Root, storeProjectsDirName, entry.Dir))
		if err != nil || count == 0 {
			continue
		}
		keys = append(keys, key)
	}
	if len(keys) == 0 {
		return
	}
	sort.Strings(keys)
	a.addWarning(
		"other stale store entries still claim this checkout and hold task records: %s; run 'ahm store list' and repeat 'ahm store adopt --from <key>' for each",
		strings.Join(keys, ", "),
	)
}
