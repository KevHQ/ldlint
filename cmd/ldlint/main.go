package main

import (
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/kevhq/ldlint/internal/extract"
	"github.com/kevhq/ldlint/internal/reporter"
	"github.com/kevhq/ldlint/internal/validate"
	"github.com/kevhq/ldlint/internal/vocabulary"
)

func main() {
	refresh := flag.Bool("refresh", false, "Force refresh of the schema.org vocabulary cache")
	format := flag.String("format", "text", "Output format: text or json")
	quiet := flag.Bool("quiet", false, "Only show errors (suppress OK schemas)")
	noColor := flag.Bool("no-color", false, "Disable colored output")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: ldlint [flags] <files or directories...>\n\n")
		fmt.Fprintf(os.Stderr, "Validates JSON-LD structured data against the schema.org vocabulary.\n\n")
		fmt.Fprintf(os.Stderr, "Arguments:\n")
		fmt.Fprintf(os.Stderr, "  <path>    HTML or JSON files, or directories to walk recursively\n")
		fmt.Fprintf(os.Stderr, "  -         Read from stdin\n\n")
		fmt.Fprintf(os.Stderr, "Flags:\n")
		flag.PrintDefaults()
	}
	flag.Parse()

	args := flag.Args()
	if len(args) == 0 {
		flag.Usage()
		os.Exit(2)
	}

	// Load vocabulary
	vocab, err := vocabulary.Load(*refresh)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ldlint: failed to load vocabulary: %v\n", err)
		os.Exit(2)
	}

	// Collect files
	files, stdinMode := collectFiles(args)

	var results []validate.Result

	if stdinMode {
		r := processReader(os.Stdin, "<stdin>", vocab)
		results = append(results, r)
	}

	for _, f := range files {
		r := processFile(f, vocab)
		results = append(results, r)
	}

	// Filter quiet mode
	if *quiet {
		results = filterErrorsOnly(results)
	}

	// Detect color support
	useColor := !*noColor && isTerminal()

	// Report
	outFormat := reporter.FormatText
	if *format == "json" {
		outFormat = reporter.FormatJSON
	}

	totalErrors := reporter.Report(os.Stdout, results, outFormat, useColor)
	if totalErrors > 0 {
		os.Exit(1)
	}
}

func collectFiles(args []string) (files []string, stdinMode bool) {
	for _, arg := range args {
		if arg == "-" {
			stdinMode = true
			continue
		}

		info, err := os.Stat(arg)
		if err != nil {
			fmt.Fprintf(os.Stderr, "ldlint: %v\n", err)
			continue
		}

		if info.IsDir() {
			filepath.WalkDir(arg, func(path string, d fs.DirEntry, err error) error {
				if err != nil {
					return nil
				}
				if !d.IsDir() && isValidFile(path) {
					files = append(files, path)
				}
				return nil
			})
		} else {
			files = append(files, arg)
		}
	}
	return
}

func isValidFile(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".html" || ext == ".htm" || ext == ".json" || ext == ".jsonld"
}

func processFile(path string, vocab *vocabulary.Vocab) validate.Result {
	f, err := os.Open(path)
	if err != nil {
		return validate.Result{
			File:         path,
			ExtractError: err.Error(),
		}
	}
	defer f.Close()
	return processReader(f, path, vocab)
}

func processReader(r *os.File, name string, vocab *vocabulary.Vocab) validate.Result {
	blocks, err := extract.FromReader(r)
	if err != nil {
		return validate.Result{
			File:         name,
			ExtractError: err.Error(),
		}
	}

	result := validate.Result{File: name}
	for _, block := range blocks {
		sr := validate.Block(block.Data, vocab)
		result.Schemas = append(result.Schemas, sr)
	}
	return result
}

func filterErrorsOnly(results []validate.Result) []validate.Result {
	var filtered []validate.Result
	for _, r := range results {
		if r.TotalErrors() > 0 {
			fr := validate.Result{File: r.File, ExtractError: r.ExtractError}
			for _, s := range r.Schemas {
				if len(s.Issues) > 0 {
					fr.Schemas = append(fr.Schemas, s)
				}
			}
			filtered = append(filtered, fr)
		}
	}
	return filtered
}

func isTerminal() bool {
	fi, err := os.Stdout.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}
