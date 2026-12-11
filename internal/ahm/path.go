package ahm

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// relPath converts an absolute path to a slash-separated relative path
// from root. If root is empty or path is not absolute, it returns the
// path as-is with slashes.
func relPath(root string, path string) string {
	if root == "" || !filepath.IsAbs(path) {
		return filepath.ToSlash(path)
	}
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return filepath.ToSlash(path)
	}
	return filepath.ToSlash(rel)
}

// firstNonDirectoryComponent returns the first component of path, walking from
// the filesystem root down, that exists but is not a directory. It returns an
// empty string when every existing component is a directory, including when
// path itself does not exist. A component that exists but cannot be inspected
// is returned as an error.
//
// The walk is required because os.Stat reports a path below a regular file
// differently on each platform: Unix returns ENOTDIR, while Windows reports
// ERROR_PATH_NOT_FOUND, which errors.Is(err, os.ErrNotExist) accepts. Checking
// each prefix in order recognizes a non-directory ancestor on both platforms.
func firstNonDirectoryComponent(path string) (string, error) {
	clean := filepath.Clean(path)
	prefixes := []string{clean}
	for current := clean; ; {
		parent := filepath.Dir(current)
		if parent == current {
			break
		}
		prefixes = append(prefixes, parent)
		current = parent
	}
	for i := len(prefixes) - 1; i >= 0; i-- {
		info, err := os.Stat(prefixes[i])
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		if err != nil {
			return "", err
		}
		if !info.IsDir() {
			return prefixes[i], nil
		}
	}
	return "", nil
}

// pathWithin reports whether path is root itself or lies below it. Both are
// cleaned first, and the comparison is made on the relative path so that a
// sibling whose name merely shares a prefix (root "a/b" and path "a/bc") is
// not mistaken for a child. A relative path is never within an absolute root.
func pathWithin(root string, path string) bool {
	if root == "" || path == "" {
		return false
	}
	cleanRoot := filepath.Clean(root)
	cleanPath := filepath.Clean(path)
	if cleanPath == cleanRoot {
		return true
	}
	if filepath.IsAbs(cleanRoot) != filepath.IsAbs(cleanPath) {
		return false
	}
	rel, err := filepath.Rel(cleanRoot, cleanPath)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
