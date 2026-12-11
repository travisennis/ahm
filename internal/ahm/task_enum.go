package ahm

import (
	"fmt"
	"strings"
)

func validateTaskCreateEnums(parsed taskCreateArgs) error {
	if !validTaskStatus(parsed.status) {
		return usageError(enumError("status", parsed.status, statusOrder()))
	}
	if !validTaskPriority(parsed.priority) {
		return usageError(enumError("priority", parsed.priority, priorityOrder()))
	}
	if !validTaskEffort(parsed.effort) {
		return usageError(enumError("effort", parsed.effort, effortOrder()))
	}
	return nil
}

// validateTaskEnums reports an invalid enum without embedding a filesystem
// path. The caller that reads the record owns the path label, so a store record
// is rendered as store:<relative-path> exactly once instead of leaking its
// absolute machine path through the parse error.
func validateTaskEnums(task Task) error {
	if !validTaskStatus(task.Status) {
		return fmt.Errorf("%s", enumError("status", task.Status, statusOrder()))
	}
	if !validTaskPriority(task.Priority) {
		return fmt.Errorf("%s", enumError("priority", task.Priority, priorityOrder()))
	}
	if !validTaskEffort(task.Effort) {
		return fmt.Errorf("%s", enumError("effort", task.Effort, effortOrder()))
	}
	return nil
}

func enumError(field string, value string, allowed []string) string {
	return fmt.Sprintf("unsupported task %s %q (supported: %s)", field, value, strings.Join(allowed, ", "))
}

func normalizeTaskStatus(status string) (string, error) {
	key := enumKey(status)
	for _, item := range statusOrder() {
		if enumKey(item) == key {
			return item, nil
		}
	}
	return "", usageError(enumError("status", status, statusOrder()))
}

func enumKey(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	replacer := strings.NewReplacer(" ", "", "-", "", "_", "")
	return replacer.Replace(value)
}

func validTaskStatus(status string) bool {
	return containsString(statusOrder(), status)
}

// activeTaskStatuses returns the statuses whose records are still work in
// progress: the default scope of a task search that does not opt into terminal
// history with --all. It is statusOrder minus the terminal statuses, so a
// status added to statusOrder joins the search default instead of being
// silently dropped from it.
func activeTaskStatuses() []string {
	terminal := []string{"Completed", "Cancelled"}
	active := make([]string, 0, len(statusOrder()))
	for _, status := range statusOrder() {
		if !containsString(terminal, status) {
			active = append(active, status)
		}
	}
	return active
}

func normalizeTaskPriority(priority string) (string, error) {
	key := enumKey(priority)
	for _, item := range priorityOrder() {
		if enumKey(item) == key {
			return item, nil
		}
	}
	return "", usageError(enumError("priority", priority, priorityOrder()))
}

func normalizeTaskEffort(effort string) (string, error) {
	key := enumKey(effort)
	for _, item := range effortOrder() {
		if enumKey(item) == key {
			return item, nil
		}
	}
	return "", usageError(enumError("effort", effort, effortOrder()))
}

func validTaskPriority(priority string) bool {
	return containsString(priorityOrder(), priority)
}

func validTaskEffort(effort string) bool {
	return containsString(effortOrder(), effort)
}

func containsString(values []string, value string) bool {
	for _, item := range values {
		if item == value {
			return true
		}
	}
	return false
}
