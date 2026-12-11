package ahm

import (
	"fmt"
	"sort"
)

// validateLabelCatalogRecords compares the project's advisory label catalog
// with the labels carried by the parsed task set. A missing catalog adds no
// finding; a malformed one adds an error because commands that need the
// catalog fail closed, while post-mutation validation reports the same error
// without changing the mutation's result. Used-but-undefined labels are
// warnings, and defined labels without descriptions are one aggregate info
// finding.
func validateLabelCatalogRecords(paths workflowPaths, tasks []Task, report *validationReport) {
	if paths.isRecordsOnly() {
		return
	}
	catalog, present, err := readLabelCatalog(paths)
	catalogPath := paths.displayPath(paths.labelCatalogPath())
	if err != nil {
		report.addError("label_catalog_malformed", catalogPath, fmt.Sprintf("label catalog is malformed: %v", err))
		return
	}
	if !present {
		return
	}

	defined := make(map[string]string, len(catalog.Labels))
	for _, definition := range catalog.Labels {
		defined[definition.Name] = definition.Description
	}

	usage := make(map[string]int)
	for _, task := range tasks {
		for label := range taskLabelSet(task) {
			usage[label]++
		}
	}
	labels := make([]string, 0, len(usage))
	for label := range usage {
		labels = append(labels, label)
	}
	sort.Strings(labels)
	for _, label := range labels {
		if _, ok := defined[label]; ok {
			continue
		}
		recordWord := "task records"
		if usage[label] == 1 {
			recordWord = "task record"
		}
		report.addWarning("task_label_unknown", catalogPath, fmt.Sprintf(
			"label %q is used by %d %s but is not defined in %s; run 'ahm label init' or edit the catalog",
			label, usage[label], recordWord, catalogPath))
	}

	missingDescriptions := 0
	for _, definition := range catalog.Labels {
		if definition.Description == "" {
			missingDescriptions++
		}
	}
	if missingDescriptions > 0 {
		definitionWord := "label definitions"
		verb := "have"
		if missingDescriptions == 1 {
			definitionWord = "label definition"
			verb = "has"
		}
		report.addInfo("label_description_missing", catalogPath, fmt.Sprintf(
			"%d %s %s no description; add descriptions to %s",
			missingDescriptions, definitionWord, verb, catalogPath))
	}
}
