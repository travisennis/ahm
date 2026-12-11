package ahm

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"text/tabwriter"
)

// crossStoreFieldOrder is the supported projection for --fields. project is
// listed first because a cross-store row without its project is ambiguous;
// parseCrossStoreFields enforces that even when the caller omits it.
var crossStoreFieldOrder = []string{
	"project",
	"id",
	"status",
	"priority",
	"effort",
	"title",
	"depends_on",
	"updated",
}

// storeProjectSelection is one registered project's store location, used by
// the read-only cross-store listing. Only the registry and the project's store
// directory are read; no checkout, Git command, or index is involved.
type storeProjectSelection struct {
	Key   string
	Store storePaths
}

// crossStoreTask carries a parsed task together with the project it came from.
// The project is part of the task's identity in cross-store output; the store
// location is retained so the JSON path field renders relative to that
// project's records root.
type crossStoreTask struct {
	Project string
	Store   storePaths
	Task    Task
}

// crossStoreTaskJSON is the full-task JSON shape: project first, then the
// existing task fields. Embedding Task keeps the task schema in one place and
// makes encoding/json promote its fields after Project.
type crossStoreTaskJSON struct {
	Project string `json:"project"`
	Task
}

// crossStoreField is one selected value with its text and JSON renderings.
// Text uses the human display form; JSON keeps the underlying value so an
// empty string or nil dependency list is not replaced by a dash.
type crossStoreField struct {
	name string
	text string
	json any
}

// crossStoreFieldSet is one row of a requested field projection. It carries
// its own ordered fields because encoding/json sorts map keys and the
// projection must preserve the caller's order.
type crossStoreFieldSet struct {
	fields []crossStoreField
}

// MarshalJSON renders the selected fields in their requested order.
func (s crossStoreFieldSet) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, field := range s.fields {
		if i > 0 {
			buf.WriteByte(',')
		}
		key, err := json.Marshal(field.name)
		if err != nil {
			return nil, err
		}
		value, err := json.Marshal(field.json)
		if err != nil {
			return nil, err
		}
		buf.Write(key)
		buf.WriteByte(':')
		buf.Write(value)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

// taskListAllProjects implements the read-only cross-store view for
// `task list --all-projects` and `task ready --all-projects`.
func (a *app) taskListAllProjects(mode string, statuses []string, labels []string, priorities []string, efforts []string, sortField string, reverse bool, fieldsRaw string, fieldsSet bool) error {
	defer a.emitWarnings()

	fieldNames, err := parseCrossStoreFields(fieldsRaw, fieldsSet)
	if err != nil {
		return err
	}
	sortField, err = normalizeTaskSortField(sortField)
	if err != nil {
		return err
	}
	statusSet, err := normalizeTaskEnumValues(statuses, normalizeTaskStatus)
	if err != nil {
		return err
	}
	prioritySet, err := normalizeTaskEnumValues(priorities, normalizeTaskPriority)
	if err != nil {
		return err
	}
	effortSet, err := normalizeTaskEnumValues(efforts, normalizeTaskEffort)
	if err != nil {
		return err
	}
	requiredLabels, err := normalizeTaskLabels(labels)
	if err != nil {
		return err
	}

	selections, registered, warnings, err := enumerateStoreProjectSelections()
	for _, warning := range warnings {
		a.addWarning("%s", warning)
	}
	if err != nil {
		return err
	}

	var tasks []crossStoreTask
	readable := 0
	for _, selection := range selections {
		paths := workflowPathsForSelection(selection.Store.resolvedPath, selection.Store)
		projectTasks, readErr, parseErr := collectTasksForPathsDetailed(paths)
		if readErr != nil {
			a.addWarning("project %s: %v", selection.Key, readErr)
			continue
		}
		readable++
		if parseErr != nil {
			a.addWarning("project %s: some task files could not be parsed and were skipped", selection.Key)
		}

		filtered := projectTasks
		// Readiness is store-local: completed dependencies and child tasks are
		// resolved before any label, priority, or effort filter, or filtering
		// could hide the records that prove a task is ready.
		if mode == "ready" {
			filtered = filterTasks(filtered, "ready")
		}
		if statusSet != nil {
			filtered = filterTasksByStatus(filtered, statusSet)
		}
		if requiredLabels != nil {
			filtered = filterTasksByLabels(filtered, requiredLabels)
		}
		if prioritySet != nil {
			filtered = filterTasksByPriority(filtered, prioritySet)
		}
		if effortSet != nil {
			filtered = filterTasksByEffort(filtered, effortSet)
		}
		for _, task := range filtered {
			tasks = append(tasks, crossStoreTask{
				Project: selection.Key,
				Store:   selection.Store,
				Task:    task,
			})
		}
	}

	if registered > 0 && readable == 0 {
		return fmt.Errorf("no registered project store could be read")
	}

	sortCrossStoreTasks(tasks, sortField, reverse)
	return a.renderCrossStoreTasks(mode, tasks, fieldNames)
}

// enumerateStoreProjectSelections reads the store registry and returns the
// registered projects whose store directories exist. Missing, unreadable, and
// non-directory paths become warnings rather than aborting the whole view. A
// directory under <store>/projects that no registry entry names also warns, so
// an orphaned store is visible instead of silently excluded.
func enumerateStoreProjectSelections() ([]storeProjectSelection, int, []string, error) {
	root, err := storeRoot()
	if err != nil {
		return nil, 0, nil, err
	}
	reg, err := loadRegistry(root)
	if err != nil {
		return nil, 0, nil, err
	}

	projectsDir := filepath.Join(root, storeProjectsDirName)
	var warnings []string
	dirEntries, err := os.ReadDir(projectsDir)
	if errors.Is(err, os.ErrNotExist) {
		// On Windows a regular file at projectsDir also reads as
		// os.ErrNotExist. Stat distinguishes a genuinely absent directory,
		// which is valid for a new store, from a path that is not a directory.
		if info, statErr := os.Stat(projectsDir); statErr == nil {
			if !info.IsDir() {
				warnings = append(warnings, fmt.Sprintf("cannot read store projects directory %s: not a directory", abbreviateHome(projectsDir)))
			}
		} else if !errors.Is(statErr, os.ErrNotExist) {
			warnings = append(warnings, fmt.Sprintf("cannot read store projects directory %s: %v", abbreviateHome(projectsDir), statErr))
		}
	} else if err != nil {
		// The directory scan only detects orphaned store directories. The
		// registry is the authority for the view, so an unreadable projects
		// directory is a warning, not a reason to hide every registered store.
		warnings = append(warnings, fmt.Sprintf("cannot read store projects directory %s: %v", abbreviateHome(projectsDir), err))
	}

	registeredDirs := make(map[string]bool, len(reg.Projects))
	var selections []storeProjectSelection
	for _, key := range registryKeys(reg) {
		entry := reg.Projects[key]
		dir := entry.Dir
		if dir == "" {
			dir = storeDirName(key)
			entry.Dir = dir
		}
		registeredDirs[dir] = true

		store, err := storePathsForProjectEntry(root, key, entry)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("project %s: %v", key, err))
			continue
		}
		info, err := os.Stat(store.ProjectDir)
		switch {
		case errors.Is(err, os.ErrNotExist):
			warnings = append(warnings, fmt.Sprintf("project %s: store directory %s is missing", key, abbreviateHome(store.ProjectDir)))
			continue
		case err != nil:
			warnings = append(warnings, fmt.Sprintf("project %s: cannot read store directory %s: %v", key, abbreviateHome(store.ProjectDir), err))
			continue
		case !info.IsDir():
			warnings = append(warnings, fmt.Sprintf("project %s: store path %s is not a directory", key, abbreviateHome(store.ProjectDir)))
			continue
		}
		selections = append(selections, storeProjectSelection{Key: key, Store: store})
	}

	for _, entry := range dirEntries {
		if !entry.IsDir() || registeredDirs[entry.Name()] {
			continue
		}
		warnings = append(warnings, fmt.Sprintf("store directory %s is not registered", abbreviateHome(filepath.Join(projectsDir, entry.Name()))))
	}

	// registryKeys returns keys sorted, so the selections are already in the
	// deterministic project-key order the view guarantees.
	return selections, len(reg.Projects), warnings, nil
}

// sortCrossStoreTasks orders the combined view. Without an explicit sort the
// project key groups the work, then priority and ID order it. An explicit sort
// replaces that grouping, while the project key remains the final tie-breaker
// because task IDs repeat across stores.
func sortCrossStoreTasks(tasks []crossStoreTask, field string, reverse bool) {
	sort.SliceStable(tasks, func(i, j int) bool {
		left, right := tasks[i], tasks[j]
		var comparison int
		if field == "" {
			comparison = strings.Compare(left.Project, right.Project)
			if comparison == 0 {
				comparison = compareInts(priorityRank(left.Task.Priority), priorityRank(right.Task.Priority))
			}
			if comparison == 0 {
				comparison = compareTaskIDs(left.Task.ID, right.Task.ID)
			}
		} else {
			comparison = compareTaskSortField(left.Task, right.Task, field)
			if comparison == 0 && field != "id" {
				comparison = compareTaskIDs(left.Task.ID, right.Task.ID)
			}
			if comparison == 0 {
				comparison = strings.Compare(left.Project, right.Project)
			}
		}
		if reverse {
			return comparison > 0
		}
		return comparison < 0
	})
}

// parseCrossStoreFields validates --fields and preserves the caller's order.
// project is always included first, even when omitted, because a cross-store
// row without its project is the ambiguity this view exists to remove.
func parseCrossStoreFields(raw string, set bool) ([]string, error) {
	if !set {
		return nil, nil
	}
	if strings.TrimSpace(raw) == "" {
		return nil, usageError("--fields requires at least one field")
	}
	seen := make(map[string]bool, len(crossStoreFieldOrder))
	var fields []string
	for _, part := range strings.Split(raw, ",") {
		name := strings.ToLower(strings.TrimSpace(part))
		if name == "" {
			return nil, usageError("task --fields cannot contain an empty field")
		}
		if !containsString(crossStoreFieldOrder, name) {
			return nil, usageError(fmt.Sprintf("unsupported task field %q (supported: %s)", name, strings.Join(crossStoreFieldOrder, ", ")))
		}
		if seen[name] {
			continue
		}
		seen[name] = true
		// project is an identity column, not a position the caller can move.
		// Prepending it keeps every row unambiguous even when the caller omits
		// it or names it later in the list.
		if name == "project" {
			continue
		}
		fields = append(fields, name)
	}
	return append([]string{"project"}, fields...), nil
}

// crossStoreTaskFields renders one task through the selected projection.
func crossStoreTaskFields(task crossStoreTask, names []string) []crossStoreField {
	fields := make([]crossStoreField, 0, len(names))
	for _, name := range names {
		switch name {
		case "project":
			fields = append(fields, crossStoreField{name: name, text: task.Project, json: task.Project})
		case "id":
			fields = append(fields, crossStoreField{name: name, text: task.Task.ID, json: task.Task.ID})
		case "status":
			fields = append(fields, crossStoreField{name: name, text: task.Task.Status, json: task.Task.Status})
		case "priority":
			fields = append(fields, crossStoreField{name: name, text: task.Task.Priority, json: task.Task.Priority})
		case "effort":
			fields = append(fields, crossStoreField{name: name, text: task.Task.Effort, json: task.Task.Effort})
		case "title":
			fields = append(fields, crossStoreField{name: name, text: task.Task.Title, json: task.Task.Title})
		case "depends_on":
			dependencies := task.Task.DependsOn
			if dependencies == nil {
				dependencies = []string{}
			}
			fields = append(fields, crossStoreField{
				name: name,
				text: defaultDash(formatList(dependencies)),
				json: dependencies,
			})
		case "updated":
			fields = append(fields, crossStoreField{name: name, text: defaultDash(task.Task.Updated), json: task.Task.Updated})
		}
	}
	return fields
}

// renderCrossStoreTasks emits the selected view. JSON is checked first because
// the global contract gives it precedence over plain output.
func (a *app) renderCrossStoreTasks(mode string, tasks []crossStoreTask, fields []string) error {
	if len(tasks) == 0 {
		if a.opts.json {
			if len(fields) > 0 {
				return a.emitJSON([]crossStoreFieldSet{})
			}
			return a.emitJSON([]crossStoreTaskJSON{})
		}
		switch mode {
		case "ready":
			fmt.Fprintln(a.out, "No ready tasks.")
		default:
			fmt.Fprintln(a.out, "No tasks found.")
		}
		return nil
	}

	if len(fields) > 0 {
		rows := make([]crossStoreFieldSet, 0, len(tasks))
		for _, task := range tasks {
			rows = append(rows, crossStoreFieldSet{fields: crossStoreTaskFields(task, fields)})
		}
		if a.opts.json {
			return a.emitJSON(rows)
		}
		if a.opts.plain {
			return writeCrossStorePlain(a.out, rows)
		}
		return writeCrossStoreTable(a.out, fields, rows)
	}

	if a.opts.json {
		rendered := make([]crossStoreTaskJSON, 0, len(tasks))
		for _, task := range tasks {
			item := task.Task
			item.Path = workflowPathsForSelection(task.Store.resolvedPath, task.Store).recordPath(item.Path)
			rendered = append(rendered, crossStoreTaskJSON{Project: task.Project, Task: item})
		}
		return a.emitJSON(rendered)
	}

	for _, task := range tasks {
		fmt.Fprintln(a.out, task.Project+"/"+taskLine(task.Task))
	}
	return nil
}

// writeCrossStorePlain writes one tab-separated row per task with no header,
// which keeps --plain line-oriented for scripts.
func writeCrossStorePlain(w io.Writer, rows []crossStoreFieldSet) error {
	for _, row := range rows {
		values := make([]string, 0, len(row.fields))
		for _, field := range row.fields {
			values = append(values, field.text)
		}
		if _, err := fmt.Fprintln(w, strings.Join(values, "\t")); err != nil {
			return err
		}
	}
	return nil
}

// writeCrossStoreTable writes the human-readable aligned-column form of the
// selected projection.
func writeCrossStoreTable(w io.Writer, names []string, rows []crossStoreFieldSet) error {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	headers := make([]string, 0, len(names))
	for _, name := range names {
		headers = append(headers, strings.ToUpper(name))
	}
	if _, err := fmt.Fprintln(tw, strings.Join(headers, "\t")); err != nil {
		return err
	}
	for _, row := range rows {
		values := make([]string, 0, len(row.fields))
		for _, field := range row.fields {
			values = append(values, field.text)
		}
		if _, err := fmt.Fprintln(tw, strings.Join(values, "\t")); err != nil {
			return err
		}
	}
	return tw.Flush()
}
