package ahm

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
)

// labelCatalogRelPath is the project-owned label catalog. It stays in the
// checkout in both record layouts: the catalog describes the project's
// vocabulary, while task records may live in the user-level store.
const labelCatalogRelPath = ".ahm/labels.json"

// defaultTaskLabels are the labels a new task carries when task create does not
// receive --labels. They are part of the catalog every bootstrap seeds so a
// fresh catalog covers the labels task create writes by default.
var defaultTaskLabels = []string{"type:task", "area:unknown"}

// labelDefinition is one authored label. The description is optional so
// `label init` can seed names without inventing prose.
type labelDefinition struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// labelCatalog is the versioned project-owned label vocabulary.
type labelCatalog struct {
	Version int               `json:"version"`
	Labels  []labelDefinition `json:"labels"`
}

// readLabelCatalog reads and validates the project's label catalog. A catalog
// is project-owned, so a records-only --project selection has none and reports
// it absent without reading the project directory.
func readLabelCatalog(paths workflowPaths) (labelCatalog, bool, error) {
	if paths.isRecordsOnly() {
		return labelCatalog{}, false, nil
	}
	path := paths.labelCatalogPath()
	data, err := os.ReadFile(path) // #nosec G304 // path is built from the labelCatalogPath accessor, not user input
	if err != nil {
		if os.IsNotExist(err) {
			return labelCatalog{}, false, nil
		}
		return labelCatalog{}, false, fmt.Errorf("read label catalog %s: %w", paths.displayPath(path), err)
	}
	cat, err := decodeLabelCatalog(data)
	if err != nil {
		return labelCatalog{}, false, fmt.Errorf("read label catalog %s: %w", paths.displayPath(path), err)
	}
	return cat, true, nil
}

// decodeLabelCatalog strictly decodes one catalog document. The schema has a
// version and a labels array; unknown fields, unsupported versions, duplicate
// names, and invalid definitions are errors rather than silently ignored.
func decodeLabelCatalog(data []byte) (labelCatalog, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return labelCatalog{}, fmt.Errorf("decode label catalog: empty document")
	}
	if trimmed[0] != '{' {
		return labelCatalog{}, fmt.Errorf("decode label catalog: document must be a JSON object")
	}
	var cat labelCatalog
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&cat); err != nil {
		return labelCatalog{}, fmt.Errorf("decode label catalog: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		if err == nil {
			return labelCatalog{}, fmt.Errorf("decode label catalog: unexpected trailing JSON value")
		}
		return labelCatalog{}, fmt.Errorf("decode label catalog: %w", err)
	}
	if err := validateLabelCatalog(cat); err != nil {
		return labelCatalog{}, err
	}
	return cat, nil
}

// validateLabelCatalog applies the catalog schema to an in-memory value. It is
// shared by decoding, merging, and writing so every path enforces the same
// rules.
func validateLabelCatalog(cat labelCatalog) error {
	if cat.Version != 1 {
		return fmt.Errorf("label catalog version %d is not supported (want 1)", cat.Version)
	}
	if cat.Labels == nil {
		return fmt.Errorf("label catalog labels must be an array")
	}
	seen := make(map[string]struct{}, len(cat.Labels))
	for i, definition := range cat.Labels {
		if err := validateLabelCatalogName(definition.Name); err != nil {
			return fmt.Errorf("label %d: %w", i+1, err)
		}
		if _, ok := seen[definition.Name]; ok {
			return fmt.Errorf("label %q is defined more than once", definition.Name)
		}
		seen[definition.Name] = struct{}{}
		if strings.ContainsAny(definition.Description, "\r\n") {
			return fmt.Errorf("label %q: description must be a single line", definition.Name)
		}
	}
	return nil
}

func validateLabelCatalogName(name string) error {
	switch {
	case name == "":
		return fmt.Errorf("name must not be empty")
	case strings.ContainsAny(name, "\r\n"):
		return fmt.Errorf("name %q must not contain CR or LF", name)
	case strings.TrimSpace(name) != name:
		return fmt.Errorf("name %q must not have leading or trailing whitespace", name)
	case strings.Contains(name, ","):
		return fmt.Errorf("name %q must not contain a comma", name)
	case name == "-" || name == "[]":
		return fmt.Errorf("name %q is reserved", name)
	}
	parsed := parseList(name)
	if len(parsed) != 1 || parsed[0] != name {
		return fmt.Errorf("name %q must round-trip through the task labels field", name)
	}
	return nil
}

// writeLabelCatalog atomically writes the catalog through the owned-path
// boundary. Project catalogs are unavailable to a records-only layout.
func writeLabelCatalog(paths workflowPaths, cat labelCatalog) error {
	if paths.isRecordsOnly() {
		return fmt.Errorf("label catalog is unavailable without a project checkout")
	}
	if err := validateLabelCatalog(cat); err != nil {
		return fmt.Errorf("invalid label catalog: %w", err)
	}
	data, err := json.MarshalIndent(cat, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal label catalog: %w", err)
	}
	data = append(data, '\n')
	return writeOwned(paths, paths.labelCatalogPath(), data)
}

// renameLabelDefinition retires old in favor of new. When new is not defined,
// the old definition keeps its position and description under the new name.
// When new is already defined, its definition and position win and the old
// entry is removed. It reports false when old is absent, which is the state a
// completed rename leaves behind.
func renameLabelDefinition(cat labelCatalog, old string, new string) (labelCatalog, bool) {
	oldIndex, newIndex := -1, -1
	for i, definition := range cat.Labels {
		switch definition.Name {
		case old:
			oldIndex = i
		case new:
			newIndex = i
		}
	}
	if oldIndex < 0 {
		return cat, false
	}

	labels := make([]labelDefinition, 0, len(cat.Labels))
	for i, definition := range cat.Labels {
		if i == oldIndex {
			if newIndex >= 0 {
				continue
			}
			definition.Name = new
		}
		labels = append(labels, definition)
	}
	return labelCatalog{Version: cat.Version, Labels: labels}, true
}

// renameTaskLabelValues maps old to new in one parsed labels list. The first
// resulting new keeps its position, later copies of new collapse, and every
// other label keeps its original order, including unrelated duplicates.
func renameTaskLabelValues(labels []string, old string, new string) []string {
	result := make([]string, 0, len(labels))
	newSeen := false
	for _, label := range labels {
		if label == old {
			label = new
		}
		if label == new {
			if newSeen {
				continue
			}
			newSeen = true
		}
		result = append(result, label)
	}
	return result
}

// mergeLabelCatalog adds required names to an existing catalog without
// removing, reordering, or re-describing any existing definition. Missing names
// are appended in sorted order and returned as added. The zero catalog is a new
// catalog; every other value must already be valid.
func mergeLabelCatalog(existing labelCatalog, required []string) (labelCatalog, []string, error) {
	if existing.Version == 0 && existing.Labels == nil {
		existing = labelCatalog{Version: 1, Labels: []labelDefinition{}}
	}
	if err := validateLabelCatalog(existing); err != nil {
		return labelCatalog{}, nil, fmt.Errorf("existing label catalog: %w", err)
	}

	requiredNames := make(map[string]struct{}, len(required))
	for _, name := range required {
		if err := validateLabelCatalogName(name); err != nil {
			return labelCatalog{}, nil, fmt.Errorf("required label: %w", err)
		}
		requiredNames[name] = struct{}{}
	}

	existingNames := make(map[string]struct{}, len(existing.Labels))
	for _, definition := range existing.Labels {
		existingNames[definition.Name] = struct{}{}
	}
	var added []string
	for name := range requiredNames {
		if _, ok := existingNames[name]; !ok {
			added = append(added, name)
		}
	}
	sort.Strings(added)

	merged := existing
	merged.Labels = make([]labelDefinition, len(existing.Labels))
	copy(merged.Labels, existing.Labels)
	for _, name := range added {
		merged.Labels = append(merged.Labels, labelDefinition{Name: name})
	}
	if err := validateLabelCatalog(merged); err != nil {
		return labelCatalog{}, nil, err
	}
	return merged, added, nil
}
