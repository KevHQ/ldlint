// Package reporter formats validation results for terminal or JSON output.
package reporter

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/kevhq/ldlint/internal/validate"
)

// ANSI color codes
const (
	reset  = "\033[0m"
	red    = "\033[31m"
	green  = "\033[32m"
	yellow = "\033[33m"
	cyan   = "\033[36m"
	bold   = "\033[1m"
	dim    = "\033[2m"
)

// Format is the output format type.
type Format string

const (
	FormatText Format = "text"
	FormatJSON Format = "json"
)

// Options controls how results are rendered.
type Options struct {
	Format  Format
	Color   bool
	Verbose bool
	// Quiet suppresses schemas with no issues. It never changes the totals:
	// they are always counted over everything that was scanned.
	Quiet   bool
	Elapsed time.Duration
}

// totals are counted before anything is suppressed, so the summary reports what
// was scanned rather than what happened to be printed.
type totals struct {
	files, schemas, errors, warnings, info int
}

func tally(results []validate.Result) totals {
	t := totals{files: len(results)}
	for _, r := range results {
		t.schemas += len(r.Schemas)
		t.errors += r.TotalErrors()
		t.warnings += r.TotalWarnings()
		t.info += r.TotalInfo()
	}
	return t
}

// Report writes validation results to the writer and returns the error count.
func Report(w io.Writer, results []validate.Result, opts Options) int {
	t := tally(results)
	if opts.Format == FormatJSON {
		return reportJSON(w, results, t, opts)
	}
	return reportText(w, results, t, opts)
}

func reportJSON(w io.Writer, results []validate.Result, t totals, opts Options) int {
	if opts.Quiet {
		results = withIssuesOnly(results)
	}

	output := struct {
		Results       []validate.Result `json:"results"`
		TotalFiles    int               `json:"totalFiles"`
		TotalSchemas  int               `json:"totalSchemas"`
		TotalErrors   int               `json:"totalErrors"`
		TotalWarnings int               `json:"totalWarnings"`
		TotalInfo     int               `json:"totalInfo"`
		Elapsed       string            `json:"elapsed"`
	}{
		Results:       results,
		TotalFiles:    t.files,
		TotalSchemas:  t.schemas,
		TotalErrors:   t.errors,
		TotalWarnings: t.warnings,
		TotalInfo:     t.info,
		Elapsed:       fmt.Sprintf("%.2fs", opts.Elapsed.Seconds()),
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(output)

	return t.errors
}

// withIssuesOnly keeps just the results and schemas that have something to say.
func withIssuesOnly(results []validate.Result) []validate.Result {
	filtered := make([]validate.Result, 0, len(results))
	for _, r := range results {
		if r.TotalIssues() == 0 {
			continue
		}
		kept := validate.Result{File: r.File, ExtractError: r.ExtractError, Schemas: []validate.SchemaResult{}}
		for _, s := range r.Schemas {
			if len(s.Issues) > 0 {
				kept.Schemas = append(kept.Schemas, s)
			}
		}
		filtered = append(filtered, kept)
	}
	return filtered
}

func reportText(w io.Writer, results []validate.Result, t totals, opts Options) int {
	color, verbose := opts.Color, opts.Verbose
	if opts.Quiet {
		results = withIssuesOnly(results)
	}

	for _, r := range results {
		if r.ExtractError != "" {
			fmt.Fprintf(w, "%s\n", filePath(r.File, color))
			fmt.Fprintf(w, "  %s %s\n", issueTag(validate.SeverityError, "EXTRACT", color), r.ExtractError)
			continue
		}

		if len(r.Schemas) == 0 {
			continue
		}

		fmt.Fprintf(w, "%s\n", filePath(r.File, color))

		for _, s := range r.Schemas {
			typeName := strings.Join(s.Types, ", ")
			if typeName == "" {
				// Without this an unparsed block reads as an issue on the one above.
				typeName = "(no @type)"
				if hasParseIssue(s) {
					typeName = "(unparsed)"
				}
			}

			if len(s.Issues) == 0 {
				fmt.Fprintf(w, "  %-20s %s\n", typeName, okMsg(s.Properties, color))
				if verbose && len(s.PropertyNames) > 0 {
					for _, p := range s.PropertyNames {
						fmt.Fprintf(w, "    %s\n", dimText(p, color))
					}
				}
				continue
			}

			fmt.Fprintf(w, "  %s\n", typeName)
			for _, issue := range s.Issues {
				tag := issueTag(issue.Severity, string(issue.Kind), color)
				fmt.Fprintf(w, "    %s  %s\n", tag, issue.Message)

				if issue.Path != "" && issue.Path != issue.Property {
					fmt.Fprintf(w, "    %s  path: %s\n",
						padding(string(issue.Kind)),
						dimText(issue.Path, color))
				}
				if len(issue.Ancestors) > 0 {
					fmt.Fprintf(w, "    %s  ancestors: %s\n",
						padding(string(issue.Kind)),
						dimText(strings.Join(issue.Ancestors, " > "), color))
				}
				if len(issue.ValidOn) > 0 {
					fmt.Fprintf(w, "    %s  valid on: %s\n",
						padding(string(issue.Kind)),
						dimText(strings.Join(issue.ValidOn, ", "), color))
				}
			}
		}
		fmt.Fprintln(w)
	}

	// Summary
	summary := fmt.Sprintf("%d %s, %d %s, %d %s",
		t.files, plural(t.files, "file", "files"),
		t.schemas, plural(t.schemas, "schema", "schemas"),
		t.errors, plural(t.errors, "error", "errors"))
	if t.warnings > 0 {
		summary += fmt.Sprintf(", %d %s", t.warnings, plural(t.warnings, "warning", "warnings"))
	}
	if t.info > 0 {
		summary += fmt.Sprintf(", %d %s", t.info, plural(t.info, "note", "notes"))
	}
	summary += fmt.Sprintf(" (%.2fs)", opts.Elapsed.Seconds())
	if t.errors == 0 {
		fmt.Fprintf(w, "%s\n", greenText(summary, color))
	} else {
		fmt.Fprintf(w, "%s\n", redText(summary, color))
	}

	return t.errors
}

func hasParseIssue(s validate.SchemaResult) bool {
	for _, issue := range s.Issues {
		if issue.Kind == validate.KindParse {
			return true
		}
	}
	return false
}

func filePath(path string, color bool) string {
	if color {
		return bold + path + reset
	}
	return path
}

func issueTag(severity validate.Severity, kind string, color bool) string {
	label, c := "ERROR", red
	switch severity {
	case validate.SeverityWarning:
		label, c = "WARN", yellow
	case validate.SeverityInfo:
		label, c = "INFO", cyan
	}
	tag := fmt.Sprintf("%-5s  %s", label, kind)
	if color {
		return c + tag + reset
	}
	return tag
}

func okMsg(props int, color bool) string {
	word := "properties"
	if props == 1 {
		word = "property"
	}
	msg := fmt.Sprintf("OK (%d %s)", props, word)
	if color {
		return green + msg + reset
	}
	return msg
}

func dimText(s string, color bool) string {
	if color {
		return dim + s + reset
	}
	return s
}

func greenText(s string, color bool) string {
	if color {
		return green + s + reset
	}
	return s
}

func redText(s string, color bool) string {
	if color {
		return red + s + reset
	}
	return s
}

func plural(n int, singular, p string) string {
	if n == 1 {
		return singular
	}
	return p
}

func padding(kind string) string {
	return strings.Repeat(" ", len("ERROR  ")+len(kind))
}
