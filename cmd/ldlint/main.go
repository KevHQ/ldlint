package main

import (
	"bytes"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net/http"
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

var version = "0.3.1"

const (
	fetchTimeout  = 30 * time.Second
	maxFetchBytes = 10 << 20 // 10 MiB
)

var httpClient = &http.Client{Timeout: fetchTimeout}

func main() {
	showVersion := flag.Bool("version", false, "Print version and exit")
	refresh := flag.Bool("refresh", false, "Force refresh of the schema.org vocabulary cache")
	explain := flag.String("explain", "", "Show valid properties and ancestors for a schema.org type")
	format := flag.String("format", "text", "Output format: text or json")
	quiet := flag.Bool("quiet", false, "Only show errors and warnings (suppress OK schemas)")
	verbose := flag.Bool("verbose", false, "Show property names for each schema")
	noColor := flag.Bool("no-color", false, "Disable colored output")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: ldlint [flags] <files, directories, or URLs...>\n\n")
		fmt.Fprintf(os.Stderr, "Validates JSON-LD structured data against the schema.org vocabulary.\n\n")
		fmt.Fprintf(os.Stderr, "Arguments:\n")
		fmt.Fprintf(os.Stderr, "  <path>    HTML or JSON files, or directories to walk recursively\n")
		fmt.Fprintf(os.Stderr, "  <url>     http:// or https:// page to fetch and validate\n")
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

	in, inputsOK := collectInputs(args)
	sort.Strings(in.files)
	sort.Strings(in.urls)

	var results []validate.Result

	if in.stdin {
		r := processReader(os.Stdin, "<stdin>", vocab)
		results = append(results, r)
	}

	for _, f := range in.files {
		r := processFile(f, vocab)
		results = append(results, r)
	}

	for _, u := range in.urls {
		r := processURL(u, vocab)
		results = append(results, r)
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

	totalErrors := reporter.Report(os.Stdout, results, reporter.Options{
		Format:  outFormat,
		Color:   useColor,
		Verbose: *verbose,
		Quiet:   *quiet,
		Elapsed: time.Since(start),
	})

	// Outranks validation findings: exiting 0 would let a mistyped path pass CI.
	if !inputsOK {
		os.Exit(2)
	}
	if totalErrors > 0 {
		os.Exit(1)
	}
}

type inputs struct {
	files []string
	urls  []string
	stdin bool
}

// collectInputs resolves arguments into targets. ok is false if any argument
// could not be read, so the caller can fail instead of silently skipping it.
func collectInputs(args []string) (in inputs, ok bool) {
	ok = true
	fail := func(err error) {
		fmt.Fprintf(os.Stderr, "ldlint: %v\n", err)
		ok = false
	}

	// "ldlint dist/ dist/index.html" names the same file twice, which would
	// otherwise be validated twice and double its errors in the summary. Paths
	// are keyed by their resolved form but reported as the user wrote them.
	seenFiles := make(map[string]bool)
	addFile := func(path string) {
		key := path
		if abs, err := filepath.Abs(path); err == nil {
			key = abs
		}
		if seenFiles[key] {
			return
		}
		seenFiles[key] = true
		in.files = append(in.files, path)
	}
	seenURLs := make(map[string]bool)

	for _, arg := range args {
		switch {
		case arg == "-":
			in.stdin = true

		case isURL(arg):
			if !seenURLs[arg] {
				seenURLs[arg] = true
				in.urls = append(in.urls, arg)
			}

		default:
			info, err := os.Stat(arg)
			if err != nil {
				fail(err)
				continue
			}
			if !info.IsDir() {
				addFile(arg)
				continue
			}
			err = filepath.WalkDir(arg, func(path string, d fs.DirEntry, err error) error {
				if err != nil {
					fail(err)
					return nil
				}
				if !d.IsDir() && isValidFile(path) {
					addFile(path)
				}
				return nil
			})
			if err != nil {
				fail(err)
			}
		}
	}
	return in, ok
}

// isURL matches remote targets. Schemes are case-insensitive (RFC 3986).
func isURL(arg string) bool {
	lower := strings.ToLower(arg)
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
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

func processURL(rawURL string, vocab *vocabulary.Vocab) validate.Result {
	fail := func(msg string) validate.Result {
		return validate.Result{File: rawURL, ExtractError: msg}
	}

	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return fail(err.Error())
	}
	req.Header.Set("User-Agent", "ldlint/"+version+" (+https://github.com/KevHQ/ldlint)")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/ld+json;q=0.9,*/*;q=0.8")

	resp, err := httpClient.Do(req)
	if err != nil {
		return fail(err.Error())
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fail(fmt.Sprintf("HTTP %s", resp.Status))
	}

	// One byte past the cap, so an oversized page is reported rather than
	// truncated: JSON-LD past the cut would otherwise pass as OK.
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxFetchBytes+1))
	if err != nil {
		return fail(err.Error())
	}
	if len(body) > maxFetchBytes {
		return fail(fmt.Sprintf("page is larger than the %d MiB fetch limit", maxFetchBytes>>20))
	}
	return processReader(bytes.NewReader(body), rawURL, vocab)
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
		if block.ParseError != "" {
			result.Schemas = append(result.Schemas, validate.ParseFailure(
				fmt.Sprintf("JSON-LD block %d: %s", block.Source, block.ParseError)))
			continue
		}
		result.Schemas = append(result.Schemas, validate.BlockInContext(block.Data, block.Context, vocab))
	}
	return result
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
