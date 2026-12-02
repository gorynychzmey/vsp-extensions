package trimport

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/oisee/open-rfc-go/rfc"

	"github.com/oisee/vibing-steampunk/pkg/saprfc"
)

// fakeExports stands in for rfc.Result.
type fakeExports struct {
	scalars map[string]any
	tables  map[string][]map[string]any
}

func (f fakeExports) Get(name string) any                { return f.scalars[name] }
func (f fakeExports) Table(name string) []map[string]any { return f.tables[name] }

// fakeSystem answers the function modules an import uses, with a TPALOG that
// gains rows when the import runs.
type fakeSystem struct {
	sid       string
	logBefore []string // TPALOG rows as "TRKORR|TRCLI|TRSTEP|RETCODE|TRTIME"
	logAfter  []string
	tpRC      string
	alertText string // an error alert of the import, if any
	calls     []string
	imported  bool
	importIn  map[string]rfc.Params // by request
}

func (s *fakeSystem) call(_ context.Context, fm string, in rfc.Params) (exports, error) {
	s.calls = append(s.calls, fm)
	switch fm {
	case "RFC_SYSTEM_INFO":
		return fakeExports{scalars: map[string]any{"RFCSI_EXPORT": map[string]any{"RFCSYSID": s.sid}}}, nil
	case "TMS_CFG_READ_CONFIGURATION":
		return fakeExports{scalars: map[string]any{"ES_SYS": map[string]any{"DOMNAM": "DOMAIN_TEST"}}}, nil
	case "TMS_MGR_FORWARD_TR_REQUEST":
		return fakeExports{}, nil
	case "TMS_MGR_IMPORT_TR_REQUEST":
		s.imported = true
		if s.importIn == nil {
			s.importIn = map[string]rfc.Params{}
		}
		s.importIn[fmt.Sprint(in["IV_REQUEST"])] = in
		rc := s.tpRC
		if rc == "" {
			rc = "0000"
		}
		out := fakeExports{scalars: map[string]any{"EV_TP_RET_CODE": rc}}
		if s.alertText != "" {
			out.scalars["ES_EXCEPTION"] = map[string]any{"SEVERITY": "E", "TEXT": s.alertText}
		}
		return out, nil
	}
	return nil, errors.New("unexpected " + fm)
}

func (s *fakeSystem) log(_ context.Context, reqs []string) (map[string][]saprfc.ImportStep, error) {
	s.calls = append(s.calls, "TPALOG")
	rows := s.logBefore
	if s.imported {
		rows = s.logAfter
	}
	out := map[string][]saprfc.ImportStep{}
	for _, r := range rows {
		f := strings.Split(r, "|")
		out[f[0]] = append(out[f[0]], saprfc.ImportStep{Client: f[1], Step: f[2], RetCode: f[3], Time: f[4]})
	}
	return out, nil
}

func TestImportRequests_ImportsIntoTheConnectedSystemAndReportsTheNewSteps(t *testing.T) {
	sys := &fakeSystem{
		sid: "QAS",
		// An earlier run of the same request must not be reported as this one.
		logBefore: []string{"TR-EXAMPLE|100|I|0000|20260101100000"},
		logAfter: []string{
			"TR-EXAMPLE|100|I|0000|20260101100000",
			"TR-EXAMPLE|ALL|L|0000|20260102100000",
			"TR-EXAMPLE|100|I|0004|20260102100005",
			"TR-EXAMPLE|ALL|G|0000|20260102100009",
		},
	}

	res, err := importRequests(context.Background(), sys.call, sys.log, []string{"tr-example"}, "100")
	if err != nil {
		t.Fatalf("importRequests: %v", err)
	}
	in := sys.importIn["TR-EXAMPLE"]
	if got := in["IV_SYSTEM"]; got != "QAS" {
		t.Errorf("IV_SYSTEM = %v, want the connected system QAS", got)
	}
	if got := in["IV_CLIENT"]; got != "100" {
		t.Errorf("IV_CLIENT = %v, want 100", got)
	}
	// Delivery is what puts the request into the import queue of the next system.
	if v, set := in["IV_NO_DELIVERY"]; set && v != "" {
		t.Errorf("IV_NO_DELIVERY = %v: the request would not be forwarded", v)
	}
	if !res.Imported || res.System != "QAS" || len(res.Requests) != 1 {
		t.Fatalf("result = %+v", res)
	}
	r := res.Requests[0]
	if r.Request != "TR-EXAMPLE" || r.RetCode != "000" {
		t.Errorf("request = %+v", r)
	}
	if len(r.Steps) != 3 {
		t.Fatalf("steps = %+v, want the three of this run only", r.Steps)
	}
	if r.MaxRC != "0004" {
		t.Errorf("maxRC = %q, want 0004", r.MaxRC)
	}
}

func TestImportRequests_AFailedImportIsAnErrorWithTheSystemsMessage(t *testing.T) {
	sys := &fakeSystem{sid: "QAS", tpRC: "0012", alertText: "tp could not import"}

	res, err := importRequests(context.Background(), sys.call, sys.log, []string{"TR-EXAMPLE", "TR-SECOND"}, "100")
	if err == nil {
		t.Fatal("a failed import was reported as success")
	}
	if !strings.Contains(err.Error(), "tp could not import") || !strings.Contains(err.Error(), "010") {
		t.Errorf("error lacks the system's code and message: %v", err)
	}
	if res == nil || res.Imported {
		t.Errorf("result = %+v, want Imported=false", res)
	}
	if _, second := sys.importIn["TR-SECOND"]; second {
		t.Error("imported the next request after one failed")
	}
}

func TestImportRequests_ReturnCodeEightIsAFailure(t *testing.T) {
	sys := &fakeSystem{sid: "QAS", tpRC: "0008"}
	res, err := importRequests(context.Background(), sys.call, sys.log, []string{"TR-EXAMPLE"}, "100")
	if err == nil || res.Imported || res.Requests[0].RetCode != "008" {
		t.Fatalf("err = %v, result = %+v", err, res)
	}
}

func TestImportRequests_RefusesBeforeCalling(t *testing.T) {
	for _, tc := range []struct {
		name     string
		requests []string
		client   string
	}{
		{"no request", nil, "100"},
		{"no client", []string{"TR-EXAMPLE"}, ""},
		{"not a request number", []string{"X' OR '1'='1"}, "100"},
		{"bad client", []string{"TR-EXAMPLE"}, "1O0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sys := &fakeSystem{sid: "QAS"}
			if _, err := importRequests(context.Background(), sys.call, sys.log, tc.requests, tc.client); err == nil {
				t.Fatal("accepted")
			}
			if len(sys.calls) != 0 {
				t.Errorf("called %v before refusing", sys.calls)
			}
		})
	}
}
