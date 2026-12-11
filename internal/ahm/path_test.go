package ahm

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFirstNonDirectoryComponent(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "state")
	if err := os.MkdirAll(filepath.Join(dir, "tasks", "active"), 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "not-a-directory")
	writeFile(t, file, "not a directory\n")

	tests := []struct {
		name string
		path string
		want string
	}{
		{name: "existing directory", path: filepath.Join(dir, "tasks"), want: ""},
		{name: "missing path below a directory", path: filepath.Join(dir, "tasks", "missing"), want: ""},
		{name: "path itself is a file", path: file, want: file},
		{name: "ancestor is a file", path: filepath.Join(file, "tasks", "active"), want: file},
		{name: "missing path below a missing directory", path: filepath.Join(dir, "missing", "tasks"), want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := firstNonDirectoryComponent(tt.path)
			if err != nil {
				t.Fatalf("firstNonDirectoryComponent(%q): %v", tt.path, err)
			}
			if got != tt.want {
				t.Errorf("firstNonDirectoryComponent(%q) = %q, want %q", tt.path, got, tt.want)
			}
		})
	}
}

func TestPathWithin(t *testing.T) {
	tests := []struct {
		name string
		root string
		path string
		want bool
	}{
		{name: "root itself", root: "/a/b", path: "/a/b", want: true},
		{name: "direct child", root: "/a/b", path: "/a/b/c.md", want: true},
		{name: "deep child", root: "/a/b", path: "/a/b/c/d/e.md", want: true},
		{name: "sibling sharing a name prefix", root: "/a/b", path: "/a/bc/d.md", want: false},
		{name: "parent", root: "/a/b", path: "/a", want: false},
		{name: "escape through parent traversal", root: "/a/b", path: "/a/b/../../etc/passwd", want: false},
		{name: "relative path under an absolute root", root: "/a/b", path: "a/b/c.md", want: false},
		{name: "empty root", root: "", path: "/a/b", want: false},
		{name: "empty path", root: "/a/b", path: "", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := pathWithin(tt.root, tt.path); got != tt.want {
				t.Errorf("pathWithin(%q, %q) = %v, want %v", tt.root, tt.path, got, tt.want)
			}
		})
	}
}
