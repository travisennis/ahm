package ahm

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestLabelCatalogPathStaysInProject(t *testing.T) {
	root := t.TempDir()
	want := filepath.Join(root, ".ahm", "labels.json")

	for name, paths := range map[string]workflowPaths{
		"project": workflowPathsFor(root),
		"home":    workflowPathsForStore(root, testStorePaths(t)),
	} {
		if got := paths.labelCatalogPath(); got != want {
			t.Errorf("%s labelCatalogPath() = %q, want %q", name, got, want)
		}
	}
}

func TestLabelCatalogDecode(t *testing.T) {
	t.Run("definitions and optional descriptions", func(t *testing.T) {
		data := []byte(`{
			"version": 1,
			"labels": [
				{"name": "area:cli", "description": "Command-line interface."},
				{"name": "needs review"},
				{"name": "a[]b"},
				{"name": "type:task", "description": ""}
			]
		}`)
		got, err := decodeLabelCatalog(data)
		if err != nil {
			t.Fatalf("decodeLabelCatalog: %v", err)
		}
		want := []labelDefinition{
			{Name: "area:cli", Description: "Command-line interface."},
			{Name: "needs review"},
			{Name: "a[]b"},
			{Name: "type:task"},
		}
		if got.Version != 1 {
			t.Errorf("version = %d, want 1", got.Version)
		}
		if !slices.Equal(got.Labels, want) {
			t.Errorf("labels = %#v, want %#v", got.Labels, want)
		}
	})

	t.Run("empty labels array", func(t *testing.T) {
		got, err := decodeLabelCatalog([]byte(`{"version":1,"labels":[]}`))
		if err != nil {
			t.Fatalf("decodeLabelCatalog: %v", err)
		}
		if got.Labels == nil {
			t.Fatal("labels = nil, want an empty array")
		}
		if len(got.Labels) != 0 {
			t.Errorf("labels = %#v, want empty", got.Labels)
		}
	})
}

func TestLabelCatalogDecodeRejectsInvalid(t *testing.T) {
	tests := []struct {
		name string
		data string
		want string
	}{
		{name: "empty document", data: "", want: "empty document"},
		{name: "null document", data: `null`, want: "must be a JSON object"},
		{name: "array document", data: `[]`, want: "must be a JSON object"},
		{name: "string document", data: `"catalog"`, want: "must be a JSON object"},
		{name: "number document", data: `1`, want: "must be a JSON object"},
		{name: "malformed JSON", data: `{"version":`, want: "unexpected EOF"},
		{name: "unknown top-level field", data: `{"version":1,"labels":[],"extra":true}`, want: "unknown field"},
		{name: "unknown definition field", data: `{"version":1,"labels":[{"name":"type:task","color":"red"}]}`, want: "unknown field"},
		{name: "missing version", data: `{"labels":[]}`, want: "version 0"},
		{name: "unsupported version", data: `{"version":2,"labels":[]}`, want: "version 2"},
		{name: "missing labels", data: `{"version":1}`, want: "must be an array"},
		{name: "null labels", data: `{"version":1,"labels":null}`, want: "must be an array"},
		{name: "labels object", data: `{"version":1,"labels":{}}`, want: "cannot unmarshal object"},
		{name: "name not a string", data: `{"version":1,"labels":[{"name":1}]}`, want: "cannot unmarshal number"},
		{name: "description not a string", data: `{"version":1,"labels":[{"name":"type:task","description":1}]}`, want: "cannot unmarshal number"},
		{name: "duplicate names", data: `{"version":1,"labels":[{"name":"type:task"},{"name":"type:task"}]}`, want: "defined more than once"},
		{name: "empty name", data: `{"version":1,"labels":[{"name":""}]}`, want: "name must not be empty"},
		{name: "leading space", data: `{"version":1,"labels":[{"name":" area:cli"}]}`, want: "leading or trailing whitespace"},
		{name: "trailing space", data: `{"version":1,"labels":[{"name":"area:cli "}]}`, want: "leading or trailing whitespace"},
		{name: "comma", data: `{"version":1,"labels":[{"name":"area:cli,type:task"}]}`, want: "comma"},
		{name: "newline", data: `{"version":1,"labels":[{"name":"area:\ncli"}]}`, want: "CR or LF"},
		{name: "carriage return", data: `{"version":1,"labels":[{"name":"area:\rcli"}]}`, want: "CR or LF"},
		{name: "dash sentinel", data: `{"version":1,"labels":[{"name":"-"}]}`, want: "reserved"},
		{name: "empty-list sentinel", data: `{"version":1,"labels":[{"name":"[]"}]}`, want: "reserved"},
		{name: "leading bracket", data: `{"version":1,"labels":[{"name":"[wip]"}]}`, want: "round-trip"},
		{name: "trailing bracket", data: `{"version":1,"labels":[{"name":"area:[cli]"}]}`, want: "round-trip"},
		{name: "multiline description", data: `{"version":1,"labels":[{"name":"type:task","description":"line one\nline two"}]}`, want: "single line"},
		{name: "trailing JSON value", data: `{"version":1,"labels":[]} {}`, want: "trailing JSON"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := decodeLabelCatalog([]byte(tt.data)); err == nil {
				t.Fatal("decodeLabelCatalog succeeded, want an error")
			} else if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %q, want it to contain %q", err, tt.want)
			}
		})
	}
}

func TestLabelCatalogRead(t *testing.T) {
	root := t.TempDir()
	paths := workflowPathsFor(root)

	cat, present, err := readLabelCatalog(paths)
	if err != nil {
		t.Fatalf("readLabelCatalog missing: %v", err)
	}
	if present {
		t.Fatal("missing catalog reported present")
	}
	if cat.Version != 0 || cat.Labels != nil {
		t.Errorf("missing catalog = %#v, want zero value", cat)
	}

	writeFile(t, paths.labelCatalogPath(), `{
		"version": 1,
		"labels": [{"name": "type:task"}]
	}`)
	cat, present, err = readLabelCatalog(paths)
	if err != nil {
		t.Fatalf("readLabelCatalog present: %v", err)
	}
	if !present {
		t.Fatal("present catalog reported missing")
	}
	if !slices.Equal(cat.Labels, []labelDefinition{{Name: "type:task"}}) {
		t.Errorf("labels = %#v, want type:task", cat.Labels)
	}

	writeFile(t, paths.labelCatalogPath(), `{"version":2,"labels":[]}`)
	if _, _, err := readLabelCatalog(paths); err == nil {
		t.Fatal("readLabelCatalog malformed succeeded, want an error")
	} else if !strings.Contains(err.Error(), ".ahm/labels.json") || !strings.Contains(err.Error(), "version 2") {
		t.Errorf("error = %q, want the catalog path and version error", err)
	}
}

func TestLabelCatalogReadIgnoresRecordsOnlyLayout(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, labelCatalogRelPath), `{"version":2,"labels":[]}`)
	paths := workflowPathsForSelection(root, testStorePaths(t))

	cat, present, err := readLabelCatalog(paths)
	if err != nil {
		t.Fatalf("readLabelCatalog records-only: %v", err)
	}
	if present {
		t.Fatal("records-only layout read a project catalog")
	}
	if cat.Version != 0 || cat.Labels != nil {
		t.Errorf("catalog = %#v, want zero value", cat)
	}
}

func TestLabelCatalogWriteRoundTrip(t *testing.T) {
	root := t.TempDir()
	paths := workflowPathsFor(root)
	cat := labelCatalog{
		Version: 1,
		Labels: []labelDefinition{
			{Name: "area:cli", Description: "Command-line interface."},
			{Name: "type:task"},
		},
	}
	if err := writeLabelCatalog(paths, cat); err != nil {
		t.Fatalf("writeLabelCatalog: %v", err)
	}

	want := `{
  "version": 1,
  "labels": [
    {
      "name": "area:cli",
      "description": "Command-line interface."
    },
    {
      "name": "type:task"
    }
  ]
}
`
	if got := mustRead(t, paths.labelCatalogPath()); got != want {
		t.Errorf("catalog bytes = %q, want %q", got, want)
	}

	got, present, err := readLabelCatalog(paths)
	if err != nil {
		t.Fatalf("readLabelCatalog: %v", err)
	}
	if !present {
		t.Fatal("written catalog reported missing")
	}
	if !slices.Equal(got.Labels, cat.Labels) {
		t.Errorf("labels = %#v, want %#v", got.Labels, cat.Labels)
	}
}

func TestLabelCatalogWriteStaysInProjectInHomeMode(t *testing.T) {
	root := t.TempDir()
	store := testStorePaths(t)
	paths := workflowPathsForStore(root, store)
	cat := labelCatalog{Version: 1, Labels: []labelDefinition{{Name: "type:task"}}}

	if err := writeLabelCatalog(paths, cat); err != nil {
		t.Fatalf("writeLabelCatalog home mode: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, labelCatalogRelPath)); err != nil {
		t.Errorf("project catalog missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(store.ProjectDir, "labels.json")); !os.IsNotExist(err) {
		t.Errorf("catalog appeared in the store, stat error = %v", err)
	}
}

func TestLabelCatalogWriteRejectsInvalidOrRecordsOnly(t *testing.T) {
	t.Run("invalid catalog", func(t *testing.T) {
		paths := workflowPathsFor(t.TempDir())
		err := writeLabelCatalog(paths, labelCatalog{Version: 1})
		if err == nil {
			t.Fatal("writeLabelCatalog invalid succeeded")
		}
		if _, statErr := os.Stat(paths.labelCatalogPath()); !os.IsNotExist(statErr) {
			t.Errorf("invalid catalog wrote a file, stat error = %v", statErr)
		}
	})

	t.Run("records-only layout", func(t *testing.T) {
		root := t.TempDir()
		paths := workflowPathsForSelection(root, testStorePaths(t))
		err := writeLabelCatalog(paths, labelCatalog{Version: 1, Labels: []labelDefinition{{Name: "type:task"}}})
		if err == nil {
			t.Fatal("writeLabelCatalog records-only succeeded")
		}
		if _, statErr := os.Stat(filepath.Join(root, labelCatalogRelPath)); !os.IsNotExist(statErr) {
			t.Errorf("records-only catalog wrote a file, stat error = %v", statErr)
		}
	})
}

func TestLabelCatalogMerge(t *testing.T) {
	t.Run("new catalog", func(t *testing.T) {
		merged, added, err := mergeLabelCatalog(labelCatalog{}, []string{"type:task", "area:cli", "type:task"})
		if err != nil {
			t.Fatalf("mergeLabelCatalog: %v", err)
		}
		wantLabels := []labelDefinition{{Name: "area:cli"}, {Name: "type:task"}}
		if !slices.Equal(merged.Labels, wantLabels) {
			t.Errorf("labels = %#v, want %#v", merged.Labels, wantLabels)
		}
		if !slices.Equal(added, []string{"area:cli", "type:task"}) {
			t.Errorf("added = %v, want [area:cli type:task]", added)
		}
		if merged.Version != 1 {
			t.Errorf("version = %d, want 1", merged.Version)
		}
	})

	t.Run("no required names keeps an empty array", func(t *testing.T) {
		merged, added, err := mergeLabelCatalog(labelCatalog{}, nil)
		if err != nil {
			t.Fatalf("mergeLabelCatalog: %v", err)
		}
		if merged.Labels == nil {
			t.Fatal("labels = nil, want an empty array")
		}
		if len(merged.Labels) != 0 || len(added) != 0 {
			t.Errorf("labels = %#v, added = %v, want both empty", merged.Labels, added)
		}
	})

	t.Run("preserves existing order and descriptions", func(t *testing.T) {
		labels := make([]labelDefinition, 3, 8)
		labels[0] = labelDefinition{Name: "zeta", Description: "keep zeta"}
		labels[1] = labelDefinition{Name: "alpha"}
		labels[2] = labelDefinition{Name: "middle", Description: "keep middle"}
		existing := labelCatalog{Version: 1, Labels: labels}
		before := slices.Clone(existing.Labels[:cap(existing.Labels)])
		merged, added, err := mergeLabelCatalog(existing, []string{"middle", "beta", "alpha", "gamma"})
		if err != nil {
			t.Fatalf("mergeLabelCatalog: %v", err)
		}
		wantLabels := []labelDefinition{
			{Name: "zeta", Description: "keep zeta"},
			{Name: "alpha"},
			{Name: "middle", Description: "keep middle"},
			{Name: "beta"},
			{Name: "gamma"},
		}
		if !slices.Equal(merged.Labels, wantLabels) {
			t.Errorf("labels = %#v, want %#v", merged.Labels, wantLabels)
		}
		if !slices.Equal(added, []string{"beta", "gamma"}) {
			t.Errorf("added = %v, want [beta gamma]", added)
		}
		if len(existing.Labels) != 3 {
			t.Errorf("merge mutated the existing catalog: %#v", existing.Labels)
		}
		if got := existing.Labels[:cap(existing.Labels)]; !slices.Equal(got, before) {
			t.Errorf("merge mutated the existing catalog backing array: %#v, want %#v", got, before)
		}

		again, addedAgain, err := mergeLabelCatalog(merged, []string{"middle", "beta", "alpha", "gamma"})
		if err != nil {
			t.Fatalf("mergeLabelCatalog again: %v", err)
		}
		if len(addedAgain) != 0 {
			t.Errorf("second merge added %v, want nothing", addedAgain)
		}
		if !slices.Equal(again.Labels, merged.Labels) {
			t.Errorf("second merge changed labels: %#v vs %#v", again.Labels, merged.Labels)
		}
	})

	t.Run("invalid required name", func(t *testing.T) {
		existing := labelCatalog{Version: 1, Labels: []labelDefinition{{Name: "alpha"}}}
		if _, _, err := mergeLabelCatalog(existing, []string{"beta", "bad,name"}); err == nil {
			t.Fatal("mergeLabelCatalog accepted an invalid required name")
		}
	})

	t.Run("invalid existing catalog", func(t *testing.T) {
		existing := labelCatalog{Version: 1, Labels: []labelDefinition{{Name: "dupe"}, {Name: "dupe"}}}
		if _, _, err := mergeLabelCatalog(existing, []string{"alpha"}); err == nil {
			t.Fatal("mergeLabelCatalog accepted an invalid existing catalog")
		}
	})
}

func TestRenameLabelDefinition(t *testing.T) {
	t.Run("moves the old definition and description in place", func(t *testing.T) {
		cat := labelCatalog{Version: 1, Labels: []labelDefinition{
			{Name: "zeta", Description: "keep zeta"},
			{Name: "area:cli", Description: "Command-line work."},
			{Name: "type:task"},
		}}
		got, changed := renameLabelDefinition(cat, "area:cli", "area:command-line")
		if !changed {
			t.Fatal("renameLabelDefinition reported no change")
		}
		want := []labelDefinition{
			{Name: "zeta", Description: "keep zeta"},
			{Name: "area:command-line", Description: "Command-line work."},
			{Name: "type:task"},
		}
		if !slices.Equal(got.Labels, want) {
			t.Errorf("labels = %#v, want %#v", got.Labels, want)
		}
	})

	t.Run("keeps an existing new definition and description", func(t *testing.T) {
		cat := labelCatalog{Version: 1, Labels: []labelDefinition{
			{Name: "old", Description: "old description"},
			{Name: "new", Description: "new description"},
		}}
		got, changed := renameLabelDefinition(cat, "old", "new")
		if !changed {
			t.Fatal("renameLabelDefinition reported no change")
		}
		want := []labelDefinition{{Name: "new", Description: "new description"}}
		if !slices.Equal(got.Labels, want) {
			t.Errorf("labels = %#v, want %#v", got.Labels, want)
		}
	})

	t.Run("missing old is unchanged", func(t *testing.T) {
		cat := labelCatalog{Version: 1, Labels: []labelDefinition{{Name: "new"}}}
		got, changed := renameLabelDefinition(cat, "old", "new")
		if changed {
			t.Fatal("renameLabelDefinition reported a change")
		}
		if !slices.Equal(got.Labels, cat.Labels) {
			t.Errorf("labels = %#v, want %#v", got.Labels, cat.Labels)
		}
	})
}

func TestRenameTaskLabelValues(t *testing.T) {
	tests := []struct {
		name   string
		labels []string
		old    string
		new    string
		want   []string
	}{
		{
			name:   "maps in place",
			labels: []string{"type:task", "area:cli", "area:docs"},
			old:    "area:cli",
			new:    "area:command-line",
			want:   []string{"type:task", "area:command-line", "area:docs"},
		},
		{
			name:   "old before existing new collapses later new",
			labels: []string{"area:cli", "type:task", "area:new"},
			old:    "area:cli",
			new:    "area:new",
			want:   []string{"area:new", "type:task"},
		},
		{
			name:   "existing new before old keeps the first position",
			labels: []string{"area:new", "type:task", "area:cli"},
			old:    "area:cli",
			new:    "area:new",
			want:   []string{"area:new", "type:task"},
		},
		{
			name:   "repeated old collapses",
			labels: []string{"area:cli", "type:task", "area:cli"},
			old:    "area:cli",
			new:    "area:command-line",
			want:   []string{"area:command-line", "type:task"},
		},
		{
			name:   "unrelated duplicates survive",
			labels: []string{"area:docs", "area:docs", "area:cli"},
			old:    "area:cli",
			new:    "area:command-line",
			want:   []string{"area:docs", "area:docs", "area:command-line"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := renameTaskLabelValues(tt.labels, tt.old, tt.new); !slices.Equal(got, tt.want) {
				t.Errorf("renameTaskLabelValues(%v) = %v, want %v", tt.labels, got, tt.want)
			}
		})
	}
}

func TestLabelCatalogDefaultTaskLabels(t *testing.T) {
	if got, want := strings.Join(defaultTaskLabels, ", "), "type:task, area:unknown"; got != want {
		t.Errorf("defaultTaskLabels = %q, want %q", got, want)
	}
}
