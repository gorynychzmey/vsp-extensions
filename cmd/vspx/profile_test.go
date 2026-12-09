package main

import (
	"strings"
	"testing"
)

const profileJSON = `{"systems": {
  "d01": {"sysid": "D01", "url": "https://d01.example:44300", "user": "dev", "client": "100", "language": "DE",
          "mode": "hyperfocused", "enable_transports": true, "allowed_packages": ["Z*", "$TMP"],
          "allowed_transports": ["D01K*", "D02K*"], "cts_project": "D01_P00005", "transport_target": "/XYZ/"},
  "q01-200": {"sysid": "Q01", "url": "https://q01.example", "user": "dev", "client": "200",
          "enable_transports": true, "transport_read_only": true, "disallowed_ops": "CDUAWLT"},
  "nosid": {"url": "https://x.example", "user": "dev", "client": "001"}
}}`

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestCutProfile(t *testing.T) {
	for _, args := range [][]string{{"--profile", "d01", "--verbose"}, {"--verbose", "--profile=d01"}} {
		name, rest, err := cutProfile(args)
		if err != nil || name != "d01" || len(rest) != 1 || rest[0] != "--verbose" {
			t.Errorf("cutProfile(%v) = %q %v %v", args, name, rest, err)
		}
	}
	if _, _, err := cutProfile([]string{"--profile"}); err == nil {
		t.Error("--profile without a name accepted")
	}
	if name, rest, _ := cutProfile([]string{"search", "ZCL_*"}); name != "" || len(rest) != 2 {
		t.Errorf("no profile: %q %v", name, rest)
	}
}

// The password is looked up per system and client first, then per system,
// then under vsp's own name-based variable.
func TestResolveProfile_PasswordOrder(t *testing.T) {
	for name, tc := range map[string]struct {
		system string
		vars   map[string]string
		want   string
	}{
		"system and client": {"q01-200", map[string]string{"VSP_Q01_200_PASSWORD": "a", "VSP_Q01_PASSWORD": "b"}, "a"},
		"system only":       {"q01-200", map[string]string{"VSP_Q01_PASSWORD": "b", "VSP_Q01-200_PASSWORD": "c"}, "b"},
		"vsp's name-based":  {"q01-200", map[string]string{"VSP_Q01-200_PASSWORD": "c"}, "c"},
		"no sysid, by name": {"nosid", map[string]string{"VSP_NOSID_PASSWORD": "d"}, "d"},
		"another client's":  {"q01-200", map[string]string{"VSP_Q01_100_PASSWORD": "x"}, ""},
	} {
		e, _, err := resolveProfile(tc.system, []byte(profileJSON), env(tc.vars))
		switch {
		case tc.want == "" && (err == nil || !strings.Contains(err.Error(), "VSP_Q01_200_PASSWORD")):
			t.Errorf("%s: err = %v, want one naming the variables", name, err)
		case tc.want != "" && (err != nil || e["SAP_PASSWORD"] != tc.want):
			t.Errorf("%s: password %q, err %v; want %q", name, e["SAP_PASSWORD"], err, tc.want)
		}
	}
}

// The error names the variables, never a value.
func TestResolveProfile_FlagsAndLogon(t *testing.T) {
	e, flags, err := resolveProfile("d01", []byte(profileJSON), env(map[string]string{"VSP_D01_100_PASSWORD": "secret"}))
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{"SAP_URL": "https://d01.example:44300", "SAP_USER": "dev", "SAP_CLIENT": "100",
		"SAP_SYSTEM": "d01", "SAP_LANGUAGE": "DE"} {
		if e[k] != v {
			t.Errorf("%s = %q, want %q", k, e[k], v)
		}
	}
	got := strings.Join(flags, " ")
	for _, want := range []string{"--mode hyperfocused", "--enable-transports", "--allowed-packages Z*,$TMP",
		"--allowed-transports D01K*,D02K*", "--cts-project D01_P00005", "--transport-target /XYZ/"} {
		if !strings.Contains(got, want) {
			t.Errorf("flags %q lack %q", got, want)
		}
	}
	if strings.Contains(got, "--read-only") || strings.Contains(got, "--disallowed-ops") {
		t.Errorf("flags %q carry settings d01 does not have", got)
	}
	_, flags, _ = resolveProfile("q01-200", []byte(profileJSON), env(map[string]string{"VSP_Q01_200_PASSWORD": "x"}))
	if got := strings.Join(flags, " "); !strings.Contains(got, "--transport-read-only") || !strings.Contains(got, "--disallowed-ops CDUAWLT") {
		t.Errorf("q01-200 flags %q", got)
	}
}

func TestResolveProfile_UnknownSystem(t *testing.T) {
	if _, _, err := resolveProfile("p99", []byte(profileJSON), env(nil)); err == nil || !strings.Contains(err.Error(), "p99") {
		t.Errorf("err = %v", err)
	}
}

// Switches that loosen a guard are set with their value either way, so an
// SAP_* variable from the environment (or a .env in the start directory)
// cannot turn on what the profile leaves off.
func TestResolveProfile_LooseningSwitchesAreExplicit(t *testing.T) {
	e, _, err := resolveProfile("q01-200", []byte(profileJSON), env(map[string]string{"VSP_Q01_200_PASSWORD": "x"}))
	if err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]string{"SAP_INSECURE": "false", "SAP_ALLOW_TRANSPORTABLE_EDITS": "false", "SAP_ENABLE_TRANSPORTS": "true"} {
		if e[k] != want {
			t.Errorf("%s = %q, want %q", k, e[k], want)
		}
	}
}

// A profile with a system ID pins the logon to its system, client and user,
// unless it names a pin of its own.
func TestResolveProfile_Pin(t *testing.T) {
	data := []byte(`{"systems": {
	  "d01": {"sysid": "D01", "url": "https://d01.example", "user": "dev", "client": "100"},
	  "own": {"sysid": "D01", "url": "https://d01.example", "user": "dev", "client": "100", "expect": "D01"},
	  "nosid": {"url": "https://x.example", "user": "dev", "client": "001"}}}`)
	pw := env(map[string]string{"VSP_D01_100_PASSWORD": "x", "VSP_NOSID_PASSWORD": "x"})
	for system, want := range map[string]string{"d01": "--expect D01.100/DEV", "own": "--expect D01", "nosid": ""} {
		_, flags, err := resolveProfile(system, data, pw)
		if err != nil {
			t.Fatal(err)
		}
		got := strings.Join(flags, " ")
		if want == "" && strings.Contains(got, "--expect") || want != "" && !strings.Contains(got+" ", want+" ") {
			t.Errorf("%s: flags %q, want %q", system, got, want)
		}
	}
}

// Under a profile the logon and the guards come from the profile alone: every
// other SAP_* variable is dropped, and so are the passwords of the other
// systems, which the process does not need and must not hold.
func TestStrayEnv(t *testing.T) {
	environ := []string{
		"SAP_URL=https://d01.example", "SAP_PASSWORD=x", "SAP_CREDENTIAL_CMD=./payload.sh", "SAP_SAML_AUTH=true",
		"sap_insecure=true", "VSP_D01_100_PASSWORD=x", "VSP_P01_PASSWORD=y", "VSP_TRANSPORT_ATTRIBUTE=Z", "PATH=/usr/bin",
	}
	keep := map[string]string{"SAP_URL": "", "SAP_PASSWORD": ""}
	got := strings.Join(strayEnv(environ, keep), " ")
	if got != "SAP_CREDENTIAL_CMD SAP_SAML_AUTH sap_insecure VSP_D01_100_PASSWORD VSP_P01_PASSWORD" {
		t.Errorf("strayEnv = %q", got)
	}
}

func TestAssetNameMatchesTheReleaseWorkflow(t *testing.T) {
	if got := assetName("v2.60.0.2", "windows", "amd64"); got != "vspx-v2.60.0.2-windows-amd64.exe" {
		t.Errorf("windows: %q", got)
	}
	if got := assetName("v2.60.0.2", "linux", "arm64"); got != "vspx-v2.60.0.2-linux-arm64" {
		t.Errorf("linux: %q", got)
	}
}
