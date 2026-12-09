package tempreport

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	openrfc "github.com/oisee/open-rfc-go/rfc"

	"github.com/oisee/vibing-steampunk/pkg/adt"
	"github.com/oisee/vibing-steampunk/pkg/mcpext"
)

func TestLauncherSource(t *testing.T) {
	src := launcherSource("ZTEMP_JOBR_1", "ZTEMP_SXCI_1", "VSP_ZTEMP_SXCI_1", "", 40)
	for _, want := range []string{
		"CLASS ztemp_jobr_1 DEFINITION", "INTERFACES if_oo_adt_classrun",
		"lv_prog = 'ZTEMP_SXCI_1'.", "lv_jobname = 'VSP_ZTEMP_SXCI_1'.", "lv_jobcount = ''.",
		"SUBMIT (lv_prog) VIA JOB lv_jobname NUMBER lv_jobcount AND RETURN.", "strtimmed = abap_true",
		"DO 40 TIMES.", "'BP_JOBLOG_READ'",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("launcher lacks %q", want)
		}
	}
	// A quote in a value cannot leave its literal.
	if src := launcherSource("ZTEMP_JOBR_1", "X'Y", "J", "", 1); !strings.Contains(src, "lv_prog = 'X''Y'.") {
		t.Errorf("program literal not escaped:\n%s", src)
	}
}

func TestParseLauncher(t *testing.T) {
	o, err := parseLauncher("VSPJOB:COUNT=14433500\r\nVSPJOB:STATUS=F\nVSPJOB:LOG=Job started\nVSPJOB:LOG=VSP-SXCI:OK=ZIMPL\n")
	if err != nil {
		t.Fatal(err)
	}
	if o.Count != "14433500" || !o.ended() || len(o.Log) != 2 || o.Log[1] != "VSP-SXCI:OK=ZIMPL" {
		t.Errorf("parsed %+v", o)
	}
	if _, err := parseLauncher("VSPJOB:ERROR=JOB_OPEN sy-subrc 1\n"); err == nil || !strings.Contains(err.Error(), "JOB_OPEN") {
		t.Errorf("error line: %v", err)
	}
	if _, err := parseLauncher("something else entirely"); err == nil {
		t.Error("output without a job accepted")
	}
}

// fakeJob plays the launcher and TBTCO for runJob.
type fakeJob struct {
	runs        []string // sources run
	launchOut   string
	logOut      string
	statusAfter int // TBTCO reads before the status turns F
	reads       int
}

func (f *fakeJob) run(_ context.Context, prefix string, source func(string) string) (string, error) {
	src := source(prefix + "0000000000001")
	f.runs = append(f.runs, src)
	if strings.Contains(src, "lv_jobcount = ''.") {
		return f.launchOut, nil
	}
	return f.logOut, nil
}

func (f *fakeJob) read(_ context.Context, table, where string, _ []string, _ int) ([]map[string]string, error) {
	f.reads++
	if table != "TBTCO" || !strings.Contains(where, "JOBCOUNT = '42'") {
		return nil, errors.New("unexpected read " + table + " " + where)
	}
	if f.reads > f.statusAfter {
		return []map[string]string{{"STATUS": "F"}}, nil
	}
	return []map[string]string{{"STATUS": "R"}}, nil
}

func TestRunJob(t *testing.T) {
	saved := pollEvery
	pollEvery = time.Millisecond
	t.Cleanup(func() { pollEvery = saved })
	ctx := context.Background()

	// The job ends while the launcher waits: one class run, no polling.
	f := &fakeJob{launchOut: "VSPJOB:COUNT=42\nVSPJOB:STATUS=F\nVSPJOB:LOG=done\n"}
	lines, err := runJob(ctx, "ZTEMP_SXCI_1", f.run, f.read, time.Now().Add(time.Minute))
	if err != nil || len(lines) != 1 || lines[0] != "done" || len(f.runs) != 1 || f.reads != 0 {
		t.Errorf("fast job: lines %v, err %v, runs %d, reads %d", lines, err, len(f.runs), f.reads)
	}

	// Still running: TBTCO is polled, then one more class run reads the log
	// of that job.
	f = &fakeJob{launchOut: "VSPJOB:COUNT=42\nVSPJOB:STATUS=R\n", logOut: "VSPJOB:COUNT=42\nVSPJOB:STATUS=F\nVSPJOB:LOG=late\n", statusAfter: 2}
	lines, err = runJob(ctx, "ZTEMP_SXCI_1", f.run, f.read, time.Now().Add(time.Minute))
	if err != nil || len(lines) != 1 || lines[0] != "late" || len(f.runs) != 2 || f.reads != 3 {
		t.Errorf("slow job: lines %v, err %v, runs %d, reads %d", lines, err, len(f.runs), f.reads)
	}
	if !strings.Contains(f.runs[1], "lv_jobcount = '42'.") {
		t.Error("the log run does not name the job")
	}

	// Past the deadline: ErrJobNotEnded, so the report is kept.
	f = &fakeJob{launchOut: "VSPJOB:COUNT=42\nVSPJOB:STATUS=Y\n", statusAfter: 1 << 30}
	if _, err := runJob(ctx, "ZTEMP_SXCI_1", f.run, f.read, time.Now().Add(5*time.Millisecond)); !errors.Is(err, ErrJobNotEnded) {
		t.Errorf("deadline: %v", err)
	}
}

func TestReadTableThroughDataPreview(t *testing.T) {
	var gotStmt string
	var gotMax int
	get := func(_ context.Context, table string, max int, stmt string) (*adt.TableContentsResult, error) {
		gotStmt, gotMax = stmt, max
		return &adt.TableContentsResult{Rows: []map[string]interface{}{{"devclass": " $TMP ", "author": nil}}}, nil
	}
	rows, err := readTable(context.Background(), get, "TADIR", "OBJ_NAME = 'X'", []string{"DEVCLASS", "AUTHOR"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if gotStmt != "SELECT DEVCLASS, AUTHOR FROM TADIR WHERE OBJ_NAME = 'X'" || gotMax <= 0 {
		t.Errorf("statement %q, max %d", gotStmt, gotMax)
	}
	if len(rows) != 1 || rows[0]["DEVCLASS"] != "$TMP" || rows[0]["AUTHOR"] != "" {
		t.Errorf("rows %v", rows)
	}
}

// adtFake answers the ADT calls of RunClass and records them.
type adtFake struct {
	mu       sync.Mutex
	calls    []string
	runFails bool
}

func (f *adtFake) handler(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.calls = append(f.calls, r.Method+" "+r.URL.Path+"?"+r.URL.Query().Get("_action"))
	f.mu.Unlock()
	_, _ = io.Copy(io.Discard, r.Body)
	w.Header().Set("X-CSRF-Token", "TOKEN")
	switch {
	case r.Method == http.MethodPost && r.URL.Query().Get("_action") == "LOCK":
		w.Header().Set("Content-Type", "application/vnd.sap.as+xml")
		_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?><asx:abap xmlns:asx="http://www.sap.com/abapxml" version="1.0"><asx:values><DATA><LOCK_HANDLE>H1</LOCK_HANDLE></DATA></asx:values></asx:abap>`))
	case strings.HasPrefix(r.URL.Path, "/sap/bc/adt/activation"):
		w.Header().Set("Content-Type", "application/xml")
		_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?><chkl:messages xmlns:chkl="http://www.sap.com/abapxml/checklist"/>`))
	case strings.HasPrefix(r.URL.Path, "/sap/bc/adt/oo/classrun/"):
		if f.runFails {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("VSPJOB:COUNT=42\n"))
	}
}

func (f *adtFake) saw(prefix string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		if strings.HasPrefix(c, prefix) {
			return true
		}
	}
	return false
}

// RunClass creates the class in $TMP, writes and activates it, runs it and
// deletes it -- also when the run fails.
func TestRunClassLifecycle(t *testing.T) {
	for _, fails := range []bool{false, true} {
		f := &adtFake{runFails: fails}
		srv := httptest.NewServer(http.HandlerFunc(f.handler))
		c := adt.NewClient(srv.URL, "DEVELOPER", "secret")
		var named string
		out, err := RunClass(context.Background(), c, launcherPrefix, func(class string) string { named = class; return "CLASS x." })
		srv.Close()
		if !strings.HasPrefix(named, launcherPrefix) {
			t.Errorf("class named %q", named)
		}
		if fails != (err != nil) {
			t.Errorf("fails=%v: err %v", fails, err)
		}
		if !fails && out != "VSPJOB:COUNT=42\n" {
			t.Errorf("output %q", out)
		}
		classURL := adt.GetObjectURL(adt.ObjectTypeClass, named, "")
		for _, want := range []string{"POST /sap/bc/adt/oo/classes?", "PUT " + classURL + "/source/main?", "POST /sap/bc/adt/activation", "POST /sap/bc/adt/oo/classrun/" + named, "DELETE " + classURL} {
			if !f.saw(want) {
				t.Errorf("fails=%v: no %q among %v", fails, want, f.calls)
			}
		}
	}
}

// pickEnv is an Env for pickRunner: an RFC connection that is or is not
// there, and the extension's runner setting.
type pickEnv struct {
	mcpext.Env
	rfcErr  error
	setting any
	hasSet  bool
}

func (e pickEnv) ADT() *adt.Client { return adt.NewClient("https://sap.example.com", "u", "p") }
func (e pickEnv) RFC(context.Context) (*openrfc.Client, func(), error) {
	if e.rfcErr != nil {
		return nil, nil, e.rfcErr
	}
	return &openrfc.Client{}, func() {}, nil
}
func (e pickEnv) Setting(string) (any, bool) { return e.setting, e.hasSet }

func TestPickRunner(t *testing.T) {
	noRFC := errors.New("classic RFC is unencrypted and this system does not allow it")
	for name, tc := range map[string]struct {
		env     pickEnv
		want    string
		wantErr bool
	}{
		"auto, RFC usable":   {pickEnv{}, "auto", false},
		"auto, no RFC":       {pickEnv{rfcErr: noRFC}, "auto", false},
		"https although RFC": {pickEnv{setting: "https", hasSet: true}, "https", false},
		"rfc":                {pickEnv{setting: "rfc", hasSet: true}, "rfc", false},
		"rfc, no RFC":        {pickEnv{rfcErr: noRFC, setting: "rfc", hasSet: true}, "", true},
		"unknown value":      {pickEnv{setting: "soap", hasSet: true}, "", true},
		"not a string":       {pickEnv{setting: true, hasSet: true}, "", true},
	} {
		run, release, err := pickRunner(context.Background(), tc.env)
		if tc.wantErr {
			if err == nil {
				t.Errorf("%s: accepted", name)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		release()
		got := ""
		switch run.(type) {
		case RFCRunner:
			got = "rfc"
		case HTTPSRunner:
			got = "https"
		case *autoRunner:
			got = "auto"
		}
		if got != tc.want {
			t.Errorf("%s: picked %s, want %s", name, got, tc.want)
		}
	}
}

// countingEnv counts RFC logons.
type countingEnv struct {
	pickEnv
	logons *int
}

func (e countingEnv) RFC(ctx context.Context) (*openrfc.Client, func(), error) {
	*e.logons++
	return e.pickEnv.RFC(ctx)
}

// auto opens no RFC connection while HTTPS does the work, and falls back to
// it only where HTTPS cannot: table reads under --block-free-sql. Without RFC
// the error says why HTTPS could not and why RFC cannot.
func TestAutoRunnerOpensRFCOnlyAsAFallback(t *testing.T) {
	logons := 0
	env := countingEnv{pickEnv: pickEnv{rfcErr: errors.New("plaintext not allowed")}, logons: &logons}
	run, release, err := pickRunner(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if logons != 0 {
		t.Fatalf("picking the runner logged on over RFC %d time(s)", logons)
	}
	a, ok := run.(*autoRunner)
	if !ok {
		t.Fatalf("picked %T", run)
	}
	a.https.C.Safety().BlockFreeSQL = true
	_, err = a.ReadTable(context.Background(), "TADIR", "", nil, 1)
	if logons != 1 {
		t.Errorf("free SQL blocked: %d RFC logon attempt(s), want 1", logons)
	}
	if err == nil || !strings.Contains(err.Error(), "plaintext not allowed") || !strings.Contains(err.Error(), "blocked") {
		t.Errorf("fallback error: %v", err)
	}
}
