package localfile

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// inDir runs the test with a fresh working directory and returns it.
func inDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	return real
}

var formExts = []string{".xml", ".xdp"}

func TestCreateWritesANewFileInTheWorkingDirectory(t *testing.T) {
	dir := inDir(t)
	if err := os.Mkdir("forms", 0o755); err != nil {
		t.Fatal(err)
	}
	path, err := Create("forms/zdemo.xml", []byte("<x/>"), formExts)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if want := filepath.Join(dir, "forms", "zdemo.xml"); path != want {
		t.Errorf("path = %q, want %q", path, want)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "<x/>" {
		t.Fatalf("content = %q, %v", data, err)
	}
	if runtime.GOOS != "windows" {
		st, _ := os.Stat(path)
		if st.Mode().Perm() != 0o600 {
			t.Errorf("mode = %v, want 0600", st.Mode().Perm())
		}
	}
}

func TestCreateRefuses(t *testing.T) {
	dir := inDir(t)
	outside := t.TempDir()
	if err := os.WriteFile("existing.xml", []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, "out"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "target.xml"), "dangling.xml"); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{
		"",
		"payload.sh",                      // extension not allowed
		".env",                            // configuration file
		".vsp.json",                       // configuration file
		".vscode/mcp.xml",                 // hidden directory
		".git/hooks/post-checkout",        // hidden directory, no extension
		"../escape.xml",                   // parent segment
		"a/../../escape.xml",              // parent segment inside
		filepath.Join(outside, "abs.xml"), // absolute
		"out/through-link.xml",            // symlinked directory leaves the base
		"dangling.xml",                    // symlink at the target name
		"existing.xml",                    // no overwrite
		"missing-dir/zdemo.xml",           // no directories created
		`..\escape.xml`,                   // Windows separator
		"zdemo.xml\x00.sh",                // NUL
	} {
		if _, err := Create(p, []byte("x"), formExts); err == nil {
			t.Errorf("Create(%q) succeeded, want refusal", p)
		}
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "existing.xml")); string(data) != "keep" {
		t.Errorf("existing file changed: %q", data)
	}
	if _, err := os.Stat(filepath.Join(outside, "target.xml")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("symlink target was created: %v", err)
	}
	if _, err := os.Stat(filepath.Join(outside, "through-link.xml")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("file created through the symlinked directory: %v", err)
	}
}

func TestReadReadsAFileInTheWorkingDirectory(t *testing.T) {
	inDir(t)
	if err := os.WriteFile("zdemo.xdp", []byte("<xdp/>"), 0o644); err != nil {
		t.Fatal(err)
	}
	data, err := Read("zdemo.xdp", formExts, 1<<20)
	if err != nil || string(data) != "<xdp/>" {
		t.Fatalf("Read = %q, %v", data, err)
	}
}

func TestReadRefuses(t *testing.T) {
	inDir(t)
	outside := t.TempDir()
	secret := filepath.Join(outside, "id_rsa.xml")
	if err := os.WriteFile(secret, []byte("PRIVATE"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, "link.xml"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("big.xml", make([]byte, 2048), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("notes.txt", []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir("dir.xml", 0o755); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{
		"",
		secret, // absolute
		"../" + filepath.Base(outside) + "/id_rsa.xml",
		"link.xml",           // symlink leaving the base
		"notes.txt",          // extension not allowed
		"/proc/self/environ", // absolute, process file system
		"big.xml",            // over the size limit
		"dir.xml",            // not a regular file
		"missing.xml",
	} {
		data, err := Read(p, formExts, 1024)
		if err == nil {
			t.Errorf("Read(%q) = %q, want refusal", p, data)
		}
		if strings.Contains(string(data), "PRIVATE") {
			t.Errorf("Read(%q) returned the secret", p)
		}
	}
}
