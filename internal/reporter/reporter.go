// Package reporter formats validation results for terminal or JSON output.
package reporter

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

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
func Report(w io.Writer, results []validate.Result, format Format, useColor bool) int {
	if format == FormatJSON {
		return reportJSON(w, results)
	}
	return reportText(w, results, useColor)
}

func reportJSON(w io.Writer, results []validate.Result) int {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(results)

	total := 0
	for _, r := range results {
		total += r.TotalErrors()
	}
	return total
}

func reportText(w io.Writer, results []validate.Result, color bool) int {
	totalFiles := len(results)
	totalSchemas := 0
	totalErrors := 0

	for _, r := range results {
		if r.ExtractError != "" {
			fmt.Fprintf(w, "%s\n", filePath(r.File, color))
			fmt.Fprintf(w, "  %s %s\n", errorTag("EXTRACT", color), r.ExtractError)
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
				typeName = "(no @type)"
			}

			if len(s.Issues) == 0 {
				fmt.Fprintf(w, "  %-20s %s\n", typeName, okMsg(s.Properties, color))
				continue
			}

			fmt.Fprintf(w, "  %s\n", typeName)
			for _, issue := range s.Issues {
				totalErrors++
				tag := errorTag(string(issue.Kind), color)
				fmt.Fprintf(w, "    %s  %s\n", tag, issue.Message)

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
	summary := fmt.Sprintf("%d file(s), %d schema(s), %d error(s)", totalFiles, totalSchemas, totalErrors)
	if totalErrors == 0 {
		fmt.Fprintf(w, "%s\n", greenText(summary, color))
	} else {
		fmt.Fprintf(w, "%s\n", redText(summary, color))
	}

	return totalErrors
}

func filePath(path string, color bool) string {
	if color {
		return bold + path + reset
	}
	return path
}

func errorTag(kind string, color bool) string {
	tag := fmt.Sprintf("%-8s", kind)
	if color {
		return red + tag + reset
	}
	return tag
}

func okMsg(props int, color bool) string {
	msg := fmt.Sprintf("OK (%d properties)", props)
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

func padding(kind string) string {
	return strings.Repeat(" ", len(kind)+8)
}
