// Package localfile confines the local files an MCP caller may name to the
// working directory the server runs in.
//
// A path in a tool call comes from the model, and through it from whatever
// the model read: a repository file, a field in the SAP system. It is
// therefore treated as untrusted. A path is accepted only when it is
// relative, has no parent segment and no hidden component, ends in one of
// the extensions the feature needs, and stays inside the working directory
// after symbolic links are resolved (os.Root enforces the last part at open
// time). New files are created exclusively, never overwriting an existing
// file or following a symbolic link at the target name, and no directories
// are created on the caller's behalf.
package localfile

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Check validates p lexically and returns it in slash-free, cleaned form,
// relative to the working directory. It touches no file.
func Check(p string, exts []string) (string, error) {
	if p == "" {
		return "", errors.New("empty file path")
	}
	if strings.ContainsRune(p, 0) {
		return "", fmt.Errorf("file path %q contains a NUL byte", p)
	}
	if filepath.IsAbs(p) || filepath.VolumeName(p) != "" || strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\`) {
		return "", fmt.Errorf("file path %q is absolute; give a path relative to the working directory", p)
	}
	// Split on both separators, so a backslash cannot smuggle a parent
	// segment past a check made on Unix.
	parts := strings.FieldsFunc(p, func(r rune) bool { return r == '/' || r == '\\' })
	for _, part := range parts {
		if part == ".." {
			return "", fmt.Errorf("file path %q leaves the working directory", p)
		}
		if strings.HasPrefix(part, ".") && part != "." {
			return "", fmt.Errorf("file path %q names a hidden file or directory", p)
		}
	}
	if len(parts) == 0 {
		return "", fmt.Errorf("file path %q names no file", p)
	}
	ext := strings.ToLower(filepath.Ext(parts[len(parts)-1]))
	if !slices.Contains(exts, ext) {
		return "", fmt.Errorf("file path %q: only %s files are allowed", p, strings.Join(exts, ", "))
	}
	return filepath.Join(parts...), nil
}

func openRoot() (*os.Root, string, error) {
	wd, err := os.Getwd()
	if err != nil {
		return nil, "", fmt.Errorf("working directory: %w", err)
	}
	if real, err := filepath.EvalSymlinks(wd); err == nil {
		wd = real
	}
	root, err := os.OpenRoot(wd)
	if err != nil {
		return nil, "", fmt.Errorf("working directory: %w", err)
	}
	return root, wd, nil
}

// Create writes data to a new file at p, inside the working directory, with
// owner-only permissions. It refuses an existing file. It returns the
// absolute path written.
func Create(p string, data []byte, exts []string) (string, error) {
	rel, err := Check(p, exts)
	if err != nil {
		return "", err
	}
	root, wd, err := openRoot()
	if err != nil {
		return "", err
	}
	defer func() { _ = root.Close() }()
	f, err := root.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return "", fmt.Errorf("%s already exists; choose a new file name", p)
		}
		return "", fmt.Errorf("creating %s: %w", p, err)
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = root.Remove(rel)
		return "", fmt.Errorf("writing %s: %w", p, err)
	}
	if err := f.Close(); err != nil {
		return "", fmt.Errorf("writing %s: %w", p, err)
	}
	return filepath.Join(wd, rel), nil
}

// Read returns the content of the regular file p inside the working
// directory, refusing one larger than limit bytes.
func Read(p string, exts []string, limit int64) ([]byte, error) {
	rel, err := Check(p, exts)
	if err != nil {
		return nil, err
	}
	root, _, err := openRoot()
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	f, err := root.Open(rel)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", p, err)
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", p, err)
	}
	if !st.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", p)
	}
	if st.Size() > limit {
		return nil, fmt.Errorf("%s is %d bytes, more than the %d allowed", p, st.Size(), limit)
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", p, err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s is more than the %d bytes allowed", p, limit)
	}
	return data, nil
}
