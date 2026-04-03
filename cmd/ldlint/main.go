package main

import (
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/kevhq/ldlint/internal/extract"
	"github.com/kevhq/ldlint/internal/reporter"
	"github.com/kevhq/ldlint/internal/validate"
	"github.com/kevhq/ldlint/internal/vocabulary"
)

var version = "0.1.0"

func main() {
	showVersion := flag.Bool("version", false, "Print version and exit")
	refresh := flag.Bool("refresh", false, "Force refresh of the schema.org vocabulary cache")
	explain := flag.String("explain", "", "Show valid properties and ancestors for a schema.org type")
	format := flag.String("format", "text", "Output format: text or json")
	quiet := flag.Bool("quiet", false, "Only show errors (suppress OK schemas)")
	verbose := flag.Bool("verbose", false, "Show property names for each schema")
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

	if *showVersion {
		fmt.Printf("ldlint %s\n", version)
		os.Exit(0)
	}

	// Load vocabulary
	vocab, err := vocabulary.Load(*refresh)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ldlint: failed to load vocabulary: %v\n", err)
		os.Exit(2)
	}

	args := flag.Args()

	// Support "ldlint explain <Type>" as subcommand
	if len(args) >= 2 && args[0] == "explain" {
		explainType(args[1], vocab, !*noColor)
		os.Exit(0)
	}
	if *explain != "" {
		explainType(*explain, vocab, !*noColor)
		os.Exit(0)
	}

	if len(args) == 0 {
		if *refresh {
			fmt.Println("Vocabulary cache refreshed.")
			os.Exit(0)
		}
		flag.Usage()
		os.Exit(2)
	}

	start := time.Now()

	// Collect files
	files, stdinMode := collectFiles(args)
	sort.Strings(files)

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
	var outFormat reporter.Format
	switch *format {
	case "text":
		outFormat = reporter.FormatText
	case "json":
		outFormat = reporter.FormatJSON
	default:
		fmt.Fprintf(os.Stderr, "ldlint: unknown format %q (use \"text\" or \"json\")\n", *format)
		os.Exit(2)
	}

	elapsed := time.Since(start)
	totalErrors := reporter.Report(os.Stdout, results, outFormat, useColor, *verbose, elapsed)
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

func processReader(r io.Reader, name string, vocab *vocabulary.Vocab) validate.Result {
	blocks, err := extract.FromReader(r)
	if err != nil {
		return validate.Result{
			File:         name,
			ExtractError: err.Error(),
		}
	}

	result := validate.Result{File: name, Schemas: []validate.SchemaResult{}}
	for _, block := range blocks {
		results := validate.Blocks(block.Data, vocab)
		result.Schemas = append(result.Schemas, results...)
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

func explainType(typeName string, vocab *vocabulary.Vocab, color bool) {
	const (
		reset = "\033[0m"
		bold  = "\033[1m"
		dim   = "\033[2m"
		cyan  = "\033[36m"
	)

	if !vocab.IsKnownType(typeName) {
		fmt.Fprintf(os.Stderr, "ldlint: %q is not a known schema.org type\n", typeName)
		os.Exit(1)
	}

	// Type name
	if color {
		fmt.Printf("%s%s%s\n", bold, typeName, reset)
	} else {
		fmt.Println(typeName)
	}

	// Ancestors
	ancestors := vocab.AncestorsOf(typeName)
	if len(ancestors) > 0 {
		label := "  ancestors: "
		if color {
			label = dim + label + reset
		}
		fmt.Printf("%s%s\n", label, strings.Join(ancestors, " > "))
	}

	// Properties
	props := vocab.PropertiesOf(typeName)
	sort.Strings(props)
	fmt.Printf("\n  %d valid properties:\n", len(props))
	for _, p := range props {
		if color {
			fmt.Printf("    %s%s%s\n", cyan, p, reset)
		} else {
			fmt.Printf("    %s\n", p)
		}
	}
}
