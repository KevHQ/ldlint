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
	bold   = "\033[1m"
	dim    = "\033[2m"
)

// Format is the output format type.
type Format string

const (
	FormatText Format = "text"
	FormatJSON Format = "json"
)

// Report writes validation results to the writer.
func Report(w io.Writer, results []validate.Result, format Format, useColor bool, verbose bool, elapsed time.Duration) int {
	if format == FormatJSON {
		return reportJSON(w, results, elapsed)
	}
	return reportText(w, results, useColor, verbose, elapsed)
}

func reportJSON(w io.Writer, results []validate.Result, elapsed time.Duration) int {
	totalFiles := len(results)
	totalSchemas := 0
	totalErrors := 0
	totalWarnings := 0
	for _, r := range results {
		totalErrors += r.TotalErrors()
		totalWarnings += r.TotalWarnings()
		totalSchemas += len(r.Schemas)
	}

	output := struct {
		Results       []validate.Result `json:"results"`
		TotalFiles    int               `json:"totalFiles"`
		TotalSchemas  int               `json:"totalSchemas"`
		TotalErrors   int               `json:"totalErrors"`
		TotalWarnings int               `json:"totalWarnings"`
		Elapsed       string            `json:"elapsed"`
	}{
		Results:       results,
		TotalFiles:    totalFiles,
		TotalSchemas:  totalSchemas,
		TotalErrors:   totalErrors,
		TotalWarnings: totalWarnings,
		Elapsed:       fmt.Sprintf("%.2fs", elapsed.Seconds()),
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(output)

	return totalErrors
}

func reportText(w io.Writer, results []validate.Result, color bool, verbose bool, elapsed time.Duration) int {
	totalFiles := len(results)
	totalSchemas := 0
	totalErrors := 0
	totalWarnings := 0

	for _, r := range results {
		if r.ExtractError != "" {
			fmt.Fprintf(w, "%s\n", filePath(r.File, color))
			fmt.Fprintf(w, "  %s %s\n", issueTag(validate.SeverityError, "EXTRACT", color), r.ExtractError)
			totalErrors++
			continue
		}

		if len(r.Schemas) == 0 {
			continue
		}

		fmt.Fprintf(w, "%s\n", filePath(r.File, color))

		for _, s := range r.Schemas {
			totalSchemas++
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
				if issue.Severity == validate.SeverityWarning {
					totalWarnings++
				} else {
					totalErrors++
				}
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
		totalFiles, plural(totalFiles, "file", "files"),
		totalSchemas, plural(totalSchemas, "schema", "schemas"),
		totalErrors, plural(totalErrors, "error", "errors"))
	if totalWarnings > 0 {
		summary += fmt.Sprintf(", %d %s", totalWarnings, plural(totalWarnings, "warning", "warnings"))
	}
	summary += fmt.Sprintf(" (%.2fs)", elapsed.Seconds())
	if totalErrors == 0 {
		fmt.Fprintf(w, "%s\n", greenText(summary, color))
	} else {
		fmt.Fprintf(w, "%s\n", redText(summary, color))
	}

	return totalErrors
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
	if severity == validate.SeverityWarning {
		label, c = "WARN", yellow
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
