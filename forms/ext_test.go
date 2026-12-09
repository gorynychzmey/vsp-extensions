package forms

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	openrfc "github.com/oisee/open-rfc-go/rfc"

	"github.com/oisee/vibing-steampunk/pkg/adt"
	"github.com/oisee/vibing-steampunk/pkg/mcpext"
)

// noSystemEnv is an Env whose system cannot be reached: a handler that gets
// as far as the form service fails with errNoSystem, so a test can tell a
// refusal made beforehand from one made by the system.
type noSystemEnv struct {
	mcpext.Env
	adt  *adt.Client
	used *bool
}

var errNoSystem = errors.New("no system in this test")

func (e noSystemEnv) ADT() *adt.Client { return e.adt }
func (e noSystemEnv) ZADTVSP(context.Context) (*adt.DebugWebSocketClient, error) {
	*e.used = true
	return nil, errNoSystem
}
func (e noSystemEnv) RFC(context.Context) (*openrfc.Client, func(), error) {
	*e.used = true
	return nil, nil, errNoSystem
}
func (e noSystemEnv) RFCDedicated(context.Context, time.Duration) (*openrfc.Client, error) {
	*e.used = true
	return nil, errNoSystem
}

func testEnv(t *testing.T, safety func(*adt.SafetyConfig)) (noSystemEnv, *bool) {
	t.Helper()
	cfg := adt.NewConfig("https://sap.example.com", "developer", "secret")
	if safety != nil {
		safety(&cfg.Safety)
	}
	used := new(bool)
	return noSystemEnv{adt: adt.NewClientWithTransport(cfg, adt.NewTransportWithClient(cfg, &fakeADT{})), used: used}, used
}

func resultText(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}

// A read that would save the document refuses a path outside the working
// directory, or one the application reads as configuration, before it asks
// the system for anything.
func TestReadToFileRefusesUnsafePathsBeforeAskingTheSystem(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, p := range []string{"payload.sh", ".env", "../x.xml", "/tmp/x.xml", ".git/hooks/post-checkout", ".vscode/mcp.json"} {
		env, used := testEnv(t, nil)
		res, err := read(context.Background(), env, FormTypeSmartForm, "ZDEMO", map[string]any{"file_path": p})
		if err != nil {
			t.Fatal(err)
		}
		if !res.IsError || *used {
			t.Errorf("file_path %q: error=%v, system used=%v, text=%q", p, res.IsError, *used, resultText(t, res))
		}
	}
}

// Saving to a local file is a write: read-only mode and a list of disallowed
// operations refuse it, although reading the form is allowed.
func TestReadToFileIsAWrite(t *testing.T) {
	t.Chdir(t.TempDir())
	for name, safety := range map[string]func(*adt.SafetyConfig){
		"read-only":      func(s *adt.SafetyConfig) { s.ReadOnly = true },
		"disallowed ops": func(s *adt.SafetyConfig) { s.DisallowedOps = "CDUAWLT" },
	} {
		env, used := testEnv(t, safety)
		res, _ := read(context.Background(), env, FormTypeSmartForm, "ZDEMO", map[string]any{"file_path": "zdemo.xml"})
		if !res.IsError || *used {
			t.Errorf("%s: error=%v, system used=%v, text=%q", name, res.IsError, *used, resultText(t, res))
		}
		if _, err := os.Stat("zdemo.xml"); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: file written", name)
		}
		// Without file_path the read goes ahead (and reaches the system).
		env, used = testEnv(t, safety)
		_, _ = read(context.Background(), env, FormTypeSmartForm, "ZDEMO", nil)
		if !*used {
			t.Errorf("%s: a plain read was refused", name)
		}
	}
}

// A write taking its content from a file reads only form documents inside the
// working directory, and sends nothing when it refuses.
func TestWriteFromFileRefusesUnsafePaths(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	outside := t.TempDir()
	secret := filepath.Join(outside, "id_rsa")
	if err := os.WriteFile(secret, []byte("PRIVATE"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, "link.xml"); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{secret, "/proc/self/environ", "../" + filepath.Base(outside) + "/id_rsa", "link.xml", ".vsp.json"} {
		env, used := testEnv(t, nil)
		res, err := write(context.Background(), env, FormTypeSAPscript, "ZDEMO", map[string]any{"file_path": p, "package": "$TMP"})
		if err != nil {
			t.Fatal(err)
		}
		if !res.IsError || *used || strings.Contains(resultText(t, res), "PRIVATE") {
			t.Errorf("file_path %q: error=%v, system used=%v, text=%q", p, res.IsError, *used, resultText(t, res))
		}
	}
	// A form document in the working directory is read and goes on to the system.
	if err := os.WriteFile("zdemo.xml", []byte("<form/>"), 0o644); err != nil {
		t.Fatal(err)
	}
	env, used := testEnv(t, nil)
	_, _ = write(context.Background(), env, FormTypeSAPscript, "ZDEMO", map[string]any{"file_path": "zdemo.xml", "package": "$TMP"})
	if !*used {
		t.Error("a form document in the working directory was refused")
	}
}
