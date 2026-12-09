package tempreport

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/oisee/vibing-steampunk/pkg/adt"
)

// HTTPSRunner runs the generated reports without classic RFC: a temporary
// class run through ADT's class runner (IF_OO_ADT_CLASSRUN) schedules the
// report as a background job with JOB_OPEN / SUBMIT VIA JOB / JOB_CLOSE --
// local calls, no XBP and no XMI logon -- waits for it and returns its job
// log; tables are read through ADT's data preview. Everything goes over the
// ADT connection, so over TLS.
//
// The report itself still runs as a background job, as with RFCRunner: the
// steps it replays rely on sy-batch, and in a dialog-less HTTP session the
// same SAP code would try to open popups.
type HTTPSRunner struct {
	C *adt.Client
}

// ErrNoClassRun is wrapped when the launcher class does not compile: the
// system has no IF_OO_ADT_CLASSRUN (an older release), so the HTTPS path is
// not available there.
var ErrNoClassRun = errors.New("the system cannot run classes over ADT (IF_OO_ADT_CLASSRUN needs a newer release)")

// launcherPrefix names the temporary launcher classes; swept like the
// reports.
const launcherPrefix = "ZTEMP_JOBR_"

// launcherWait is how long one class run waits for the job, inside one HTTP
// request: well under the ICM's request timeout.
const launcherWait = 40

// pollEvery is how often the job's status is read between class runs.
var pollEvery = 2 * time.Second

// jobOutcome is what a launcher class reported.
type jobOutcome struct {
	Count  string
	Status string
	Log    []string
}

// ended says whether the job has finished (F) or was cancelled (A).
func (o jobOutcome) ended() bool { return o.Status == "F" || o.Status == "A" }

// launcherSource is the class that schedules program as job jobName and
// waits up to wait seconds for it, or, with jobCount set, only waits for that
// job. It writes VSPJOB:COUNT=, VSPJOB:STATUS=, and once the job has ended
// one VSPJOB:LOG= line per job log entry; a failed step writes VSPJOB:ERROR=.
func launcherSource(class, program, jobName, jobCount string, wait int) string {
	return fmt.Sprintf(`CLASS %[1]s DEFINITION PUBLIC FINAL CREATE PUBLIC.
  PUBLIC SECTION.
    INTERFACES if_oo_adt_classrun.
ENDCLASS.

CLASS %[1]s IMPLEMENTATION.
  METHOD if_oo_adt_classrun~main.
    DATA: lv_prog     TYPE syrepid,
          lv_jobname  TYPE tbtcjob-jobname,
          lv_jobcount TYPE tbtcjob-jobcount,
          lv_status   TYPE tbtco-status,
          lt_log      TYPE STANDARD TABLE OF tbtc5,
          ls_log      TYPE tbtc5.
    lv_prog = %[2]s.
    lv_jobname = %[3]s.
    lv_jobcount = %[4]s.
    IF lv_jobcount IS INITIAL.
      CALL FUNCTION 'JOB_OPEN'
        EXPORTING  jobname  = lv_jobname
        IMPORTING  jobcount = lv_jobcount
        EXCEPTIONS OTHERS   = 1.
      IF sy-subrc <> 0.
        out->write( |VSPJOB:ERROR=JOB_OPEN sy-subrc { sy-subrc }| ).
        RETURN.
      ENDIF.
      SUBMIT (lv_prog) VIA JOB lv_jobname NUMBER lv_jobcount AND RETURN.
      IF sy-subrc <> 0.
        out->write( |VSPJOB:ERROR=SUBMIT sy-subrc { sy-subrc }| ).
        RETURN.
      ENDIF.
      CALL FUNCTION 'JOB_CLOSE'
        EXPORTING  jobcount  = lv_jobcount
                   jobname   = lv_jobname
                   strtimmed = abap_true
        EXCEPTIONS OTHERS    = 1.
      IF sy-subrc <> 0.
        out->write( |VSPJOB:ERROR=JOB_CLOSE sy-subrc { sy-subrc }| ).
        RETURN.
      ENDIF.
    ENDIF.
    out->write( |VSPJOB:COUNT={ lv_jobcount }| ).
    DO %[5]d TIMES.
      SELECT SINGLE status FROM tbtco INTO lv_status
        WHERE jobname = lv_jobname AND jobcount = lv_jobcount.
      IF lv_status = 'F' OR lv_status = 'A'.
        EXIT.
      ENDIF.
      WAIT UP TO 1 SECONDS.
    ENDDO.
    out->write( |VSPJOB:STATUS={ lv_status }| ).
    IF lv_status <> 'F' AND lv_status <> 'A'.
      RETURN.
    ENDIF.
    CALL FUNCTION 'BP_JOBLOG_READ'
      EXPORTING  jobcount  = lv_jobcount
                 jobname   = lv_jobname
      TABLES     joblogtbl = lt_log
      EXCEPTIONS OTHERS    = 1.
    IF sy-subrc <> 0.
      out->write( |VSPJOB:ERROR=BP_JOBLOG_READ sy-subrc { sy-subrc }| ).
      RETURN.
    ENDIF.
    LOOP AT lt_log INTO ls_log.
      out->write( |VSPJOB:LOG={ ls_log-text }| ).
    ENDLOOP.
  ENDMETHOD.
ENDCLASS.
`, strings.ToLower(class), Literal(program), Literal(jobName), Literal(jobCount), wait)
}

// parseLauncher reads a launcher class's output.
func parseLauncher(out string) (jobOutcome, error) {
	var o jobOutcome
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch key {
		case "VSPJOB:ERROR":
			return o, fmt.Errorf("scheduling the background job failed at %s", value)
		case "VSPJOB:COUNT":
			o.Count = strings.TrimSpace(value)
		case "VSPJOB:STATUS":
			o.Status = strings.TrimSpace(value)
		case "VSPJOB:LOG":
			o.Log = append(o.Log, value)
		}
	}
	if o.Count == "" {
		return o, fmt.Errorf("the job launcher returned no job: %q", clip(out, 300))
	}
	return o, nil
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// classRunner runs one temporary class and returns its output; tableReader
// reads a table. HTTPSRunner's own implementations go to the system; tests
// replace them.
type classRunner func(ctx context.Context, prefix string, source func(class string) string) (string, error)

func (r HTTPSRunner) RunReport(ctx context.Context, program string) ([]string, error) {
	return runJob(ctx, program, r.runClass, r.ReadTable, time.Now().Add(jobWait))
}

func (r HTTPSRunner) runClass(ctx context.Context, prefix string, source func(string) string) (string, error) {
	return RunClass(ctx, r.C, prefix, source)
}

// runJob schedules program and waits for its job until deadline: the first
// class run schedules and waits launcherWait seconds; after that the status
// is polled through the table reader, and one more class run reads the log.
func runJob(ctx context.Context, program string, run classRunner, read func(context.Context, string, string, []string, int) ([]map[string]string, error), deadline time.Time) ([]string, error) {
	jobName := "VSP_" + program
	out, err := run(ctx, launcherPrefix, func(class string) string {
		return launcherSource(class, program, jobName, "", launcherWait)
	})
	if err != nil {
		return nil, fmt.Errorf("scheduling %s as a background job: %w", program, err)
	}
	o, err := parseLauncher(out)
	if err != nil {
		return nil, err
	}
	for !o.ended() {
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("job %s / %s has not ended after %s (status %s), so check SM37 before retrying: %w",
				jobName, o.Count, jobWait, o.Status, ErrJobNotEnded)
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("job %s / %s started, but its end is unknown (%v): %w", jobName, o.Count, ctx.Err(), ErrJobNotEnded)
		case <-time.After(pollEvery):
		}
		rows, err := read(ctx, "TBTCO", fmt.Sprintf("JOBNAME = '%s' AND JOBCOUNT = '%s'", jobName, o.Count), []string{"STATUS"}, 1)
		if err != nil {
			return nil, fmt.Errorf("job %s / %s started, but its end is unknown (%v): %w", jobName, o.Count, err, ErrJobNotEnded)
		}
		if len(rows) == 0 {
			continue
		}
		if status := strings.TrimSpace(rows[0]["STATUS"]); status != "F" && status != "A" {
			continue
		}
		// Ended: one more class run reads the log.
		count := o.Count
		out, err := run(ctx, launcherPrefix, func(class string) string {
			return launcherSource(class, program, jobName, count, 1)
		})
		if err != nil {
			return nil, fmt.Errorf("job %s / %s ended, but its log could not be read: %w", jobName, count, err)
		}
		if o, err = parseLauncher(out); err != nil {
			return nil, err
		}
	}
	return o.Log, nil
}

// ReadTable reads a table through ADT's data preview: a SELECT of fields
// (all for none) with the condition where, at most max rows (0: no limit).
// The statement is freestyle SQL as far as vsp's safety goes, so a system
// with --block-free-sql refuses it.
func (r HTTPSRunner) ReadTable(ctx context.Context, table, where string, fields []string, max int) ([]map[string]string, error) {
	return readTable(ctx, r.C.GetTableContents, table, where, fields, max)
}

func readTable(ctx context.Context, get func(context.Context, string, int, string) (*adt.TableContentsResult, error), table, where string, fields []string, max int) ([]map[string]string, error) {
	cols := "*"
	if len(fields) > 0 {
		cols = strings.Join(fields, ", ")
	}
	stmt := "SELECT " + cols + " FROM " + table
	if where != "" {
		stmt += " WHERE " + where
	}
	if max <= 0 {
		max = 100000
	}
	res, err := get(ctx, table, max, stmt)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", table, err)
	}
	rows := make([]map[string]string, 0, len(res.Rows))
	for _, r := range res.Rows {
		row := make(map[string]string, len(r))
		for k, v := range r {
			if v == nil {
				row[strings.ToUpper(k)] = ""
				continue
			}
			row[strings.ToUpper(k)] = strings.TrimSpace(fmt.Sprint(v))
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// RunClass creates a temporary class in $TMP with the source source returns
// for its name, activates it, runs it through the class runner and deletes
// it, returning what it wrote. The class is named prefix plus the creation
// time, so a later run's sweep removes one an interrupted run left behind.
func RunClass(ctx context.Context, c *adt.Client, prefix string, source func(class string) string) (out string, err error) {
	class := reportName(prefix, time.Now())
	objectURL := adt.GetObjectURL(adt.ObjectTypeClass, class, "")
	if err := c.CreateObject(ctx, adt.CreateObjectOptions{
		ObjectType: adt.ObjectTypeClass, Name: class,
		Description: "vsp temporary class", PackageName: "$TMP",
	}); err != nil {
		return "", fmt.Errorf("creating the temporary class %s: %w", class, err)
	}
	defer func() {
		if derr := deleteTemp(ctx, c, objectURL, "DeleteTemporaryClass"); derr != nil {
			err = errors.Join(err, fmt.Errorf("the temporary class %s could not be deleted (%v); a later run deletes it", class, derr))
		}
	}()
	mctx, err := c.PrepareMutation(ctx, adt.MutationContext{
		Op: adt.OpUpdate, OpName: "WriteTemporaryClass", ObjectURL: objectURL, Package: "$TMP",
	})
	if err != nil {
		return "", err
	}
	lock, err := c.LockObject(mctx, objectURL, "MODIFY")
	if err != nil {
		return "", fmt.Errorf("locking the temporary class %s: %w", class, err)
	}
	if err := c.UpdateSource(mctx, objectURL+"/source/main", source(class), lock.LockHandle, ""); err != nil {
		if uerr := releaseLock(mctx, c, objectURL, lock.LockHandle); uerr != nil {
			err = errors.Join(err, errors.New(StrandedLockAdvice(objectURL, uerr)))
		}
		return "", fmt.Errorf("writing the temporary class %s: %w", class, err)
	}
	if err := c.UnlockObject(mctx, objectURL, lock.LockHandle); err != nil {
		return "", fmt.Errorf("unlocking the temporary class %s: %w", class, err)
	}
	activation, err := c.Activate(mctx, objectURL, class)
	if err != nil {
		return "", fmt.Errorf("activating the temporary class %s: %w", class, err)
	}
	if reason := compileFailure(activation); reason != "" {
		return "", fmt.Errorf("the temporary class %s does not compile on this system: %s: %w", class, reason, ErrNoClassRun)
	}
	out, err = c.RunClass(ctx, class)
	if err != nil {
		return "", err
	}
	return out, nil
}
