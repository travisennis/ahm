package ahm

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

// storeHomeEnvVar overrides the user-level store root. It must name an
// absolute path so that every command resolves one store wherever it runs.
const storeHomeEnvVar = "AHM_HOME"

// storeFormatVersion is the store layout version ahm writes and the highest it
// reads. A store written by a newer ahm is refused rather than half-read.
const storeFormatVersion = 1

const (
	storeProjectsDirName  = "projects"
	storeRegistryFileName = "registry.json"
	storeStateFileName    = "project.json"
	// storeRecordsDirName mirrors the in-project tasks directory, so record
	// and generated-index paths keep their relative shape wherever the records
	// live.
	storeRecordsDirName = "tasks"
)

// storePaths is the resolved user-level store location of one project: the
// store root, the project's derived key and key kind, and the directory that
// holds the project's records.
type storePaths struct {
	Root       string
	Key        string
	Kind       string
	ProjectDir string

	// rawRemote is the remote the repository named even when it could not key
	// the project, and resolvedPath is the symlink-resolved project root.
	// resolveStore records both as observations; rawRemote is empty when no
	// remote applies.
	rawRemote    string
	resolvedPath string
}

func (s storePaths) statePath() string  { return filepath.Join(s.ProjectDir, storeStateFileName) }
func (s storePaths) recordsDir() string { return filepath.Join(s.ProjectDir, storeRecordsDirName) }
func (s storePaths) dirName() string    { return filepath.Base(s.ProjectDir) }

// lockDir is the directory that holds the store-state lock: the store root's
// .lock directory, beside the registry the lock protects. It sits at the store
// root rather than beside the records because the registry is machine-wide, so
// one lock serializes every project's observation of it.
func (s storePaths) lockDir() string { return filepath.Join(s.Root, lockDirName) }

// displayPath renders a store path for user-facing output: a path inside the
// store root is shown as store: followed by its store-relative path, and a path
// outside the store is returned unchanged. Store-state lock errors render
// through it, so a lock at the store root is never reported as a path relative
// to the project.
func (s storePaths) displayPath(path string) string {
	if s.Root == "" || !pathWithin(s.Root, path) {
		return path
	}
	rel, err := filepath.Rel(s.Root, path)
	if err != nil {
		return path
	}
	return "store:" + filepath.ToSlash(rel)
}

// storeRoot returns the user-level store root: the AHM_HOME value when it is
// set, and ~/.ahm otherwise. A relative AHM_HOME is a usage error, because the
// store must resolve the same way from every working directory, and a root that
// exists but is not a directory is refused instead of failing later on a
// confusing path.
func storeRoot() (string, error) {
	root := ""
	if home := strings.TrimSpace(os.Getenv(storeHomeEnvVar)); home != "" {
		if !filepath.IsAbs(home) {
			return "", usageError(fmt.Sprintf("%s must be an absolute path, got %q", storeHomeEnvVar, home))
		}
		root = filepath.Clean(home)
	} else {
		userHome, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("resolving the home store root: %w", err)
		}
		root = filepath.Join(userHome, toolRecordsDirName)
	}
	if stat, err := os.Stat(root); err == nil && !stat.IsDir() { // #nosec G703 // root is AHM_HOME (validated absolute) or the user's home, not user input
		return "", fmt.Errorf("store root %s is not a directory", root)
	}
	resolvedRootHook(root)
	return root, nil
}

// resolveStore derives the project's identity and resolves its store location.
// The registry wins over a recomputed directory name, so the mapping from a
// key to its directory survives a change to the naming rule.
//
// It reads Git through the isolated environment — at most two read-only
// calls — and writes nothing.
func resolveStore(projectRoot string) (storePaths, error) {
	root, err := storeRoot()
	if err != nil {
		return storePaths{}, err
	}
	key, kind, rawRemote, err := projectKeyFor(projectRoot)
	if err != nil {
		return storePaths{}, err
	}
	resolvedPath, err := resolveProjectPath(projectRoot)
	if err != nil {
		return storePaths{}, err
	}
	reg, err := loadRegistry(root)
	if err != nil {
		return storePaths{}, err
	}
	dir := storeDirName(key)
	if entry, ok := reg.Projects[key]; ok && entry.Dir != "" {
		if !validStoreDirName(entry.Dir) {
			return storePaths{}, fmt.Errorf("store registry entry for key %s names an unusable directory %q", key, entry.Dir)
		}
		dir = entry.Dir
	}
	return storePaths{
		Root:         root,
		Key:          key,
		Kind:         kind,
		ProjectDir:   filepath.Join(root, storeProjectsDirName, dir),
		rawRemote:    rawRemote,
		resolvedPath: resolvedPath,
	}, nil
}

// resolveProjectSelection resolves a --project selector to a store location
// using only the store registry: it reads no checkout and runs no Git. An exact
// match on the project key wins. Otherwise a unique case-insensitive substring
// of the key or of the registry directory name selects the project. An unknown
// or ambiguous selector is a usage error that lists the candidate keys.
//
// The returned storePaths carries the registry's key-to-directory mapping, so a
// change to the directory naming rule cannot hide a project, and it names the
// recorded project path when the registry holds one so a caller can display it.
func resolveProjectSelection(selector string) (storePaths, error) {
	root, err := storeRoot()
	if err != nil {
		return storePaths{}, err
	}
	reg, err := loadRegistry(root)
	if err != nil {
		return storePaths{}, err
	}
	if len(reg.Projects) == 0 {
		return storePaths{}, usageError(fmt.Sprintf("no project matches %q: the store has no registered projects", selector))
	}
	if entry, ok := reg.Projects[selector]; ok {
		return storePathsForProjectEntry(root, selector, entry)
	}
	needle := strings.ToLower(selector)
	matches := make([]string, 0, len(reg.Projects))
	for key, entry := range reg.Projects {
		if strings.Contains(strings.ToLower(key), needle) || strings.Contains(strings.ToLower(entry.Dir), needle) {
			matches = append(matches, key)
		}
	}
	sort.Strings(matches)
	switch len(matches) {
	case 0:
		return storePaths{}, usageError(fmt.Sprintf("no project matches %q; known projects: %s", selector, strings.Join(registryKeys(reg), ", ")))
	case 1:
		return storePathsForProjectEntry(root, matches[0], reg.Projects[matches[0]])
	default:
		return storePaths{}, usageError(fmt.Sprintf("project selector %q matches multiple projects: %s; use an exact key", selector, strings.Join(matches, ", ")))
	}
}

// storePathsForProjectEntry builds the resolved store location for one registry
// entry, honoring the registry's directory name and validating it so a
// hand-edited registry cannot point a project outside the store.
func storePathsForProjectEntry(root string, key string, entry projectEntry) (storePaths, error) {
	if !validStoreDirName(entry.Dir) {
		return storePaths{}, fmt.Errorf("store registry entry for key %s names an unusable directory %q", key, entry.Dir)
	}
	// Paths is observation-ordered oldest to newest, so the last entry is the
	// most recently seen project location for display.
	var recordedPath string
	if len(entry.Paths) > 0 {
		recordedPath = entry.Paths[len(entry.Paths)-1]
	}
	// resolvedPath carries the project's recorded path for display. A
	// records-only selection never reads it, so a stale or unreadable recorded
	// path is harmless.
	return storePaths{
		Root:         root,
		Key:          key,
		Kind:         entry.Kind,
		ProjectDir:   filepath.Join(root, storeProjectsDirName, entry.Dir),
		resolvedPath: recordedPath,
	}, nil
}

// registryKeys returns the registry's project keys, sorted, for an error that
// lists the projects a user could select.
func registryKeys(reg registry) []string {
	keys := make([]string, 0, len(reg.Projects))
	for key := range reg.Projects {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// validStoreDirName reports whether dir is a single path segment, so a
// hand-edited registry cannot point a project at a directory outside the
// store.
func validStoreDirName(dir string) bool {
	if dir == "" || dir == "." || dir == ".." {
		return false
	}
	if strings.ContainsAny(dir, `/\`) {
		return false
	}
	return filepath.Base(dir) == dir
}

// storePathsFor resolves the store location of the command's project root at
// most once per command. A repository that already resolved its records layout
// has the store in hand, so the store is read once per command even when the
// command reports both.
func (a *app) storePathsFor() (storePaths, error) {
	if a.store != nil {
		return *a.store, nil
	}
	if paths, err := a.resolveWorkflowPaths(); err == nil && paths.inStore() {
		a.store = &paths.store
		return paths.store, nil
	}
	paths, err := resolveStore(a.opts.root)
	if err != nil {
		return storePaths{}, err
	}
	a.store = &paths
	return paths, nil
}

// projectEntry is one project's registry record: its derived identity, the
// directory that holds it, and the observations that make a later adoption of
// a changed key or path possible at all.
type projectEntry struct {
	Key     string   `json:"key"`
	Kind    string   `json:"kind"`
	Dir     string   `json:"dir"`
	Remotes []string `json:"remotes,omitempty"`
	Paths   []string `json:"paths,omitempty"`
	Created string   `json:"created"`
	// MigratedFrom records the latest relocation provenance: the layout name
	// after `store migrate`, or the source key after `store adopt`.
	MigratedFrom string `json:"migrated_from,omitempty"`
}

// registry is <store>/registry.json: the authority for the mapping from a
// project key to its store directory. It is derived data, and it is never the
// authority for record contents.
type registry struct {
	Version  int                     `json:"version"`
	Projects map[string]projectEntry `json:"projects"`
}

// loadRegistry reads the store registry at root. A missing registry is an
// empty one, because the mapping can always be recomputed from the keys.
func loadRegistry(root string) (registry, error) {
	path := filepath.Join(root, storeRegistryFileName)
	data, err := os.ReadFile(path) // #nosec G304 // path is under the resolved store root
	if errors.Is(err, fs.ErrNotExist) {
		return registry{Version: storeFormatVersion, Projects: map[string]projectEntry{}}, nil
	}
	if err != nil {
		return registry{}, fmt.Errorf("reading store registry %s: %w", path, err)
	}
	var reg registry
	if err := json.Unmarshal(data, &reg); err != nil {
		return registry{}, fmt.Errorf("corrupt store registry %s: %w", path, err)
	}
	if err := checkStoreVersion(path, reg.Version); err != nil {
		return registry{}, err
	}
	if reg.Projects == nil {
		reg.Projects = map[string]projectEntry{}
	}
	return reg, nil
}

// projectState is one project's store state file, <ProjectDir>/project.json:
// the layout version ahm writes, and the persisted state that must survive
// record deletion.
type projectState struct {
	Version int `json:"version"`

	// NextID is the next top-level task ID this store will allocate, so that a
	// number whose record was deleted is never handed out again. Zero means no
	// counter has been recorded yet, which an existing store self-heals from the
	// records present. The value only ever increases.
	NextID int `json:"next_id,omitempty"`

	// ChildSuffixMarks maps a parent task's canonical ID to the highest child
	// letter allocated under it, so that a letter whose record was deleted is
	// never handed out again. A parent with no entry has had no child allocated
	// under it yet, which an existing store self-heals from the children
	// present. A value only ever increases.
	ChildSuffixMarks map[string]string `json:"child_suffix_marks,omitempty"`
}

// readProjectState reads a project's store state file. A missing file reports
// fs.ErrNotExist so the caller can tell "not created yet" from "unreadable".
func readProjectState(s storePaths) (projectState, error) {
	path := s.statePath()
	data, err := os.ReadFile(path) // #nosec G304 // path is under the resolved store root
	if err != nil {
		return projectState{}, err
	}
	var state projectState
	if err := json.Unmarshal(data, &state); err != nil {
		return projectState{}, fmt.Errorf("corrupt store state %s: %w", path, err)
	}
	if err := checkStoreVersion(path, state.Version); err != nil {
		return projectState{}, err
	}
	return state, nil
}

// checkStoreVersion refuses a store file written by a newer ahm instead of
// reading it with rules that may no longer hold.
func checkStoreVersion(path string, version int) error {
	if version > storeFormatVersion {
		return fmt.Errorf("%s is store format version %d and this ahm reads version %d", path, version, storeFormatVersion)
	}
	return nil
}

// recordStoreProject records the project in the store: its registry entry, the
// key kind, the directory, the redacted remote spellings, and the absolute
// paths seen, plus its state file. Credentials never reach the registry, and
// each file is written only when the bytes on disk change, so a repeated
// command leaves the store untouched.
func recordStoreProject(s storePaths) error {
	return updateStoreProject(s, func(*projectEntry) {})
}

// recordStoreMigration records that this project's task records were moved from
// another layout, so the registry says where the records a store holds came
// from. It writes the same entry and state file a project observation writes.
func recordStoreMigration(s storePaths, from taskLocation) error {
	return updateStoreProject(s, func(entry *projectEntry) {
		entry.MigratedFrom = string(from)
	})
}

// storeStateWriteHook runs inside the store-state critical section, with the
// path of the store file the writer is about to write: after the reads that
// write depends on and before the bytes reach disk. A writer that finds its
// bytes unchanged skips the write after the hook returns, so a test can hold a
// writer whose computed bytes are about to go stale. It is a no-op in
// production; tests replace it to hold one store-state writer open and
// interleave a second one deterministically, in the style of
// workflowLockClaimHook.
var storeStateWriteHook = func(string) {}

// updateStoreProject reads the project's state file and registry entry, applies
// mutate to the entry, and writes both back unless their bytes are unchanged.
// The whole read-modify-write holds the store-state lock, so two writers that
// record observations concurrently both keep theirs. An unresolved store
// location is refused rather than written: the registry lives at the store
// root, and a zero storePaths would name the process's working directory.
func updateStoreProject(s storePaths, mutate func(*projectEntry)) error {
	if s.Root == "" || s.ProjectDir == "" {
		return fmt.Errorf("recording a store project needs a resolved store location")
	}
	return withStoreStateLock(s, func() error {
		state, err := readProjectState(s)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		reg, err := loadRegistry(s.Root)
		if err != nil {
			return err
		}
		state.Version = storeFormatVersion
		entry := reg.Projects[s.Key]
		if entry.Key == "" {
			entry.Key = s.Key
			entry.Kind = s.Kind
			entry.Dir = s.dirName()
			entry.Created = time.Now().Format(time.RFC3339)
		}
		if entry.Kind == "" {
			entry.Kind = s.Kind
		}
		if entry.Dir == "" {
			entry.Dir = s.dirName()
		}
		entry.Remotes = appendUniqueString(entry.Remotes, redactRemote(s.rawRemote))
		entry.Paths = appendUniqueString(entry.Paths, s.resolvedPath)
		mutate(&entry)
		reg.Projects[s.Key] = entry

		if err := writeProjectState(s, state); err != nil {
			return err
		}
		return writeRegistry(s.Root, reg)
	})
}

// writeProjectState writes a project's state file unless it already holds
// those exact bytes. It never lowers the persisted task ID marks: the write
// keeps the higher of the counter and of each child suffix mark it carries and
// the values on disk. The store-state lock is what keeps a stale observation
// from reaching this write between cooperating writers; the merge stays as
// defense in depth for a writer that does not take the lock, such as a pre-lock
// ahm binary.
func writeProjectState(s storePaths, state projectState) error {
	if current, err := readProjectState(s); err == nil {
		state.NextID = higherTaskIDCounter(state.NextID, current.NextID)
		state.ChildSuffixMarks = higherChildSuffixMarks(state.ChildSuffixMarks, current.ChildSuffixMarks)
	}
	data, err := marshalStoreJSON(state)
	if err != nil {
		return err
	}
	storeStateWriteHook(s.statePath())
	return writeStoreFile(s.statePath(), data)
}

// writeRegistry writes the store registry unless it already holds those exact
// bytes.
func writeRegistry(root string, reg registry) error {
	reg.Version = storeFormatVersion
	data, err := marshalStoreJSON(reg)
	if err != nil {
		return err
	}
	path := filepath.Join(root, storeRegistryFileName)
	storeStateWriteHook(path)
	return writeStoreFile(path, data)
}

// marshalStoreJSON renders store state as the exact bytes ahm writes.
func marshalStoreJSON(value any) ([]byte, error) {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// writeStoreFile writes store state atomically unless the file already holds
// those exact bytes, so repeated commands write nothing.
func writeStoreFile(path string, data []byte) error {
	existing, err := os.ReadFile(path) // #nosec G304 // path is under the resolved store root
	switch {
	case err == nil && bytes.Equal(existing, data):
		return nil
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return err
	}
	return writeFileAtomic(path, data, 0o644)
}

// appendUniqueString appends value when it is non-empty and not present.
func appendUniqueString(values []string, value string) []string {
	if value == "" {
		return values
	}
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	return append(values, value)
}

// storePathReport is the structured output of `ahm store path`.
type storePathReport struct {
	Root    string `json:"root"`
	Key     string `json:"key"`
	Kind    string `json:"kind"`
	Records string `json:"records"`
}

// RenderText prints one aligned field per line. The paths are store locations,
// so a path under the user's home directory is abbreviated and text output
// does not embed the machine's absolute home path.
func (r storePathReport) RenderText(w io.Writer) error {
	rows := [][2]string{
		{"root:", abbreviateHome(r.Root)},
		{"key:", r.Key},
		{"records:", abbreviateHome(r.Records)},
	}
	width := 0
	for _, row := range rows {
		width = max(width, len(row[0]))
	}
	for _, row := range rows {
		if _, err := fmt.Fprintf(w, "%-*s %s\n", width, row[0], row[1]); err != nil {
			return err
		}
	}
	return nil
}

// abbreviateHome shortens a path under the user's home directory to a leading
// ~. Paths elsewhere are returned unchanged.
func abbreviateHome(path string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return path
	}
	if path == home {
		return "~"
	}
	prefix := home + string(filepath.Separator)
	if strings.HasPrefix(path, prefix) {
		return "~" + string(filepath.Separator) + path[len(prefix):]
	}
	return path
}

func (a *app) storeCommand() *cobra.Command {
	store := &cobra.Command{
		Use:   "store",
		Short: "Manage the home store's location, registry, and layout",
		Long: `Manage where this project's records live in the user-level store, its
registry mapping, and the records layout.

The store is ~/.ahm, or AHM_HOME when it names an absolute path. Records live
per project under a key derived from the project's identity. A repository
whose configuration predates the store keeps its records in the project until
it opts in with 'store migrate --to home', while a repository with no
configuration is a new project that 'ahm init' starts in the store.

This group manages the store's location, its registry mapping, and the records
layout. It does not manage record contents: no command here edits, exports,
imports, or snapshots record contents, and a relocation deletes only the
source side. Records move between the project and home layouts with 'store
migrate', and during adoption between two home-store project directories whose
derived key changed. Moving a backlog between machines, or taking a backup, is
a separate product question and is not part of this group.

Examples:
  ahm store list
  ahm store path
  ahm store unregister
  ahm store migrate --to home
  ahm store adopt --from <old-key>`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return usageError(fmt.Sprintf("unknown subcommand %q for %q", args[0], cmd.CommandPath()))
			}
			return usageError("store requires a subcommand\n  ahm store <subcommand>")
		},
	}
	store.AddCommand(a.storeListCommand())
	store.AddCommand(a.storeMigrateCommand())
	store.AddCommand(a.storeAdoptCommand())
	store.AddCommand(a.storeUnregisterCommand())
	store.AddCommand(&cobra.Command{
		Use:   "path",
		Short: "Print the store root, project key, and records directory",
		Long: `Print where this project's records live in the store: the store root, the
project key, and the records directory.

The key is derived per command. With a Git remote it is the canonical origin
URL — host/owner/repo, lowercased, without scheme, credentials, default port,
or .git. A repository whose only remote is not origin uses that remote; several
remotes without an origin fall back to the path rule rather than guessing. With
no remote, or a file:// or local-path remote, the key is the SHA-256 of the
symlink-resolved project root. A root that holds .git but that Git cannot read
fails instead of falling back, so identity never changes silently.

The command records the project in the store registry and its state file, and
writes nothing else. It observes a managed project, so a root that holds
neither .git nor .ahm/config.json is refused with the directory named and the
remediation ('ahm init'), instead of registering a phantom entry: run it inside
a project. A Git checkout not yet initialized by 'ahm init' still records.

Supports --json, --plain, and --text output.

Examples:
  ahm store path
  ahm --json store path`,
		Args: noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.detectRoot(); err != nil {
				return err
			}
			if err := a.refuseUnmanagedStoreRoot(); err != nil {
				return err
			}
			return a.storePath()
		},
	})
	return store
}

// refuseUnmanagedStoreRoot refuses a recording store command whose root is not
// a managed project. `--root` bypasses root detection, so without this guard
// `store path` would derive a path key for any directory and register a phantom
// entry and store directory that nothing clears. The test is root detection's
// own managed-root rule (a directory holding .git or .ahm/config.json), reused
// through isManagedRoot rather than a second notion of "project": a managed
// project, or a Git checkout not yet initialized by 'ahm init', records
// normally, and only a directory that is neither is refused.
//
// The guard belongs to the recording path alone, so the read-only store
// commands never call it. It also skips a --project selection, which resolves a
// registered project from the registry rather than observing a checkout, so the
// selected project's recorded path has no bearing on whether the command runs.
func (a *app) refuseUnmanagedStoreRoot() error {
	if a.opts.project != "" || isManagedRoot(a.opts.root) {
		return nil
	}
	return fmt.Errorf(
		"%s is not a managed project (no .git or %s); run this command inside a project, or run 'ahm init' to create one",
		a.opts.root, configMetadataRelPath,
	)
}

// storePath resolves and reports the project's store location. It records the
// observation in the store unless --dry-run is given, so a preview writes
// nothing.
func (a *app) storePath() error {
	paths, err := a.storePathsFor()
	if err != nil {
		return err
	}
	if !a.opts.dryRun {
		if err := recordStoreProject(paths); err != nil {
			return err
		}
	}
	return a.emit(storePathReport{
		Root:    paths.Root,
		Key:     paths.Key,
		Kind:    paths.Kind,
		Records: paths.recordsDir(),
	})
}
