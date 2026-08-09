package reporter

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/kevhq/ldlint/internal/validate"
)

// four scanned files: one with an error, one with a warning, two clean.
func sample() []validate.Result {
	return []validate.Result{
		{File: "a.html", Schemas: []validate.SchemaResult{{Types: []string{"Person"}, Properties: 1}}},
		{File: "b.html", Schemas: []validate.SchemaResult{{Types: []string{"Person"}, Issues: []validate.Issue{{
			Kind: validate.KindProperty, Severity: validate.SeverityError, Message: "bad",
		}}}}},
		{File: "c.html", Schemas: []validate.SchemaResult{{Types: []string{"Organization"}, Issues: []validate.Issue{{
			Kind: validate.KindSuperseded, Severity: validate.SeverityWarning, Message: "old",
		}}}}},
		{File: "d.html", Schemas: []validate.SchemaResult{{Types: []string{"WebSite"}, Properties: 2}}},
	}
}

func TestQuietDoesNotChangeTotals(t *testing.T) {
	// Regression: quiet mode used to filter results before counting, so the
	// summary reported only the files it printed.
	for _, quiet := range []bool{false, true} {
		var buf bytes.Buffer
		errs := Report(&buf, sample(), Options{Format: FormatText, Quiet: quiet, Elapsed: time.Second})
		out := buf.String()
		if errs != 1 {
			t.Errorf("quiet=%v: Report returned %d errors, want 1", quiet, errs)
		}
		if !strings.Contains(out, "4 files, 4 schemas, 1 error, 1 warning") {
			t.Errorf("quiet=%v: summary does not report all four scanned files:\n%s", quiet, out)
		}
	}
}

func TestQuietSuppressesCleanSchemas(t *testing.T) {
	var buf bytes.Buffer
	Report(&buf, sample(), Options{Format: FormatText, Quiet: true, Elapsed: time.Second})
	out := buf.String()

	if strings.Contains(out, "a.html") || strings.Contains(out, "d.html") {
		t.Errorf("quiet mode printed a clean file:\n%s", out)
	}
	for _, want := range []string{"b.html", "c.html"} {
		if !strings.Contains(out, want) {
			t.Errorf("quiet mode dropped %s, which has an issue:\n%s", want, out)
		}
	}
}

func TestJSONTotalsIgnoreQuiet(t *testing.T) {
	var buf bytes.Buffer
	Report(&buf, sample(), Options{Format: FormatJSON, Quiet: true, Elapsed: time.Second})

	var got struct {
		Results       []validate.Result `json:"results"`
		TotalFiles    int               `json:"totalFiles"`
		TotalSchemas  int               `json:"totalSchemas"`
		TotalErrors   int               `json:"totalErrors"`
		TotalWarnings int               `json:"totalWarnings"`
	}
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.TotalFiles != 4 || got.TotalSchemas != 4 {
		t.Errorf("totals = %d files/%d schemas, want 4/4", got.TotalFiles, got.TotalSchemas)
	}
	if got.TotalErrors != 1 || got.TotalWarnings != 1 {
		t.Errorf("got %d errors/%d warnings, want 1/1", got.TotalErrors, got.TotalWarnings)
	}
	if len(got.Results) != 2 {
		t.Errorf("quiet JSON emitted %d results, want only the 2 with issues", len(got.Results))
	}
}

func TestWarningOnlyRunIsGreenAndNotAnError(t *testing.T) {
	warnOnly := []validate.Result{sample()[2]}
	var buf bytes.Buffer
	if errs := Report(&buf, warnOnly, Options{Format: FormatText, Elapsed: time.Second}); errs != 0 {
		t.Errorf("Report returned %d errors for a warning-only run, want 0", errs)
	}
	if !strings.Contains(buf.String(), "0 errors, 1 warning") {
		t.Errorf("unexpected summary:\n%s", buf.String())
	}
}
