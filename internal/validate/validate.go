// Package validate checks JSON-LD blocks against the schema.org vocabulary.
package validate

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/kevhq/ldlint/internal/vocabulary"
)

// ErrorKind categorizes validation errors.
type ErrorKind string

const (
	KindParse      ErrorKind = "PARSE"
	KindType       ErrorKind = "TYPE"
	KindProperty   ErrorKind = "PROPERTY"
	KindSuperseded ErrorKind = "SUPERSEDED"
)

// Severity separates markup that is wrong from markup that still works but has
// been deprecated. Only errors affect the exit code.
type Severity string

const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
)

// Severity reports how a kind of issue should be treated.
func (k ErrorKind) Severity() Severity {
	if k == KindSuperseded {
		return SeverityWarning
	}
	return SeverityError
}

// Issue represents a single validation problem.
type Issue struct {
	Kind      ErrorKind `json:"kind"`
	Severity  Severity  `json:"severity"`
	TypeName  string    `json:"type,omitempty"`
	Property  string    `json:"property,omitempty"`
	Message   string    `json:"message"`
	Ancestors []string  `json:"ancestors,omitempty"`
	ValidOn   []string  `json:"validOn,omitempty"`
	Path      string    `json:"path,omitempty"`
	// ReplacedBy names the term that supersedes this one, for SUPERSEDED issues.
	ReplacedBy string `json:"replacedBy,omitempty"`
}

// SchemaResult holds the validation result for a single JSON-LD schema block.
type SchemaResult struct {
	Types         []string `json:"types"`
	Issues        []Issue  `json:"issues,omitempty"`
	Properties    int      `json:"properties"`
	PropertyNames []string `json:"propertyNames,omitempty"`
}

// Result holds the validation results for a single file.
type Result struct {
	File    string         `json:"file"`
	Schemas []SchemaResult `json:"schemas"`
	// ExtractError is set if JSON-LD extraction failed.
	ExtractError string `json:"extractError,omitempty"`
}

// TotalErrors returns the count of errors across all schemas. Warnings are
// excluded so deprecated-but-working markup does not fail a build.
func (r *Result) TotalErrors() int {
	n := 0
	if r.ExtractError != "" {
		n++
	}
	for _, s := range r.Schemas {
		for _, issue := range s.Issues {
			if issue.Severity != SeverityWarning {
				n++
			}
		}
	}
	return n
}

// TotalWarnings returns the count of warnings across all schemas.
func (r *Result) TotalWarnings() int {
	n := 0
	for _, s := range r.Schemas {
		for _, issue := range s.Issues {
			if issue.Severity == SeverityWarning {
				n++
			}
		}
	}
	return n
}

// TotalIssues returns errors and warnings together.
func (r *Result) TotalIssues() int {
	return r.TotalErrors() + r.TotalWarnings()
}

// Block validates a single JSON-LD block against the vocabulary.
func Block(data json.RawMessage, vocab *vocabulary.Vocab) SchemaResult {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(data, &obj); err != nil {
		return ParseFailure("JSON-LD must be an object, an array, or an @graph wrapper")
	}

	return validateObject(obj, vocab, "")
}

// ParseFailure builds a result for a JSON-LD block that could not be read,
// so one malformed block does not discard the blocks around it.
func ParseFailure(message string) SchemaResult {
	return SchemaResult{Issues: []Issue{{
		Kind:     KindParse,
		Severity: KindParse.Severity(),
		Message:  message,
	}}}
}

func validateObject(obj map[string]json.RawMessage, vocab *vocabulary.Vocab, path string) SchemaResult {
	types := extractTypes(obj)
	result := SchemaResult{Types: types}

	if len(types) == 0 {
		// No @type -- skip property validation (could be a plain nested object)
		return result
	}

	// Check all types are known
	for _, t := range types {
		if !vocab.IsKnownType(t) {
			result.Issues = append(result.Issues, Issue{
				Kind:     KindType,
				Severity: KindType.Severity(),
				TypeName: t,
				Message:  fmt.Sprintf("%q is not a known schema.org type", t),
				Path:     path,
			})
			continue
		}
		if replacement, ok := vocab.SupersededType(t); ok {
			result.Issues = append(result.Issues, Issue{
				Kind:       KindSuperseded,
				Severity:   KindSuperseded.Severity(),
				TypeName:   t,
				Message:    fmt.Sprintf("%q is superseded by %q", t, replacement),
				ReplacedBy: replacement,
				Path:       path,
			})
		}
	}

	// Check properties
	for key, val := range obj {
		if isJSONLDKeyword(key) {
			continue
		}
		result.Properties++
		result.PropertyNames = append(result.PropertyNames, key)

		valid := false
		for _, t := range types {
			if vocab.IsValidProperty(t, key) {
				valid = true
				break
			}
		}

		switch {
		case !valid && anyTypeKnown(types, vocab):
			ancestors := collectAncestors(types, vocab)
			domains := vocab.DomainsOf(key)

			result.Issues = append(result.Issues, Issue{
				Kind:      KindProperty,
				Severity:  KindProperty.Severity(),
				TypeName:  strings.Join(types, ", "),
				Property:  key,
				Message:   fmt.Sprintf("%q is not valid on %s", key, strings.Join(types, ", ")),
				Ancestors: ancestors,
				ValidOn:   limitSlice(domains, 5),
				Path:      propertyPath(path, key),
			})

		case valid:
			// The property works, but schema.org names a successor for it.
			if replacement, ok := vocab.SupersededProperty(key); ok {
				result.Issues = append(result.Issues, Issue{
					Kind:       KindSuperseded,
					Severity:   KindSuperseded.Severity(),
					TypeName:   strings.Join(types, ", "),
					Property:   key,
					Message:    fmt.Sprintf("%q is superseded by %q", key, replacement),
					ReplacedBy: replacement,
					Path:       propertyPath(path, key),
				})
			}
		}

		// Recurse into nested objects
		recurseIntoValue(val, vocab, propertyPath(path, key), &result)
	}

	sort.Strings(result.PropertyNames)
	return result
}

func recurseIntoValue(val json.RawMessage, vocab *vocabulary.Vocab, path string, parent *SchemaResult) {
	// Try as object
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(val, &obj); err == nil {
		if _, hasType := obj["@type"]; hasType {
			nested := validateObject(obj, vocab, path)
			parent.Issues = append(parent.Issues, nested.Issues...)
		}
		return
	}
	// Try as array
	var arr []json.RawMessage
	if err := json.Unmarshal(val, &arr); err == nil {
		for i, item := range arr {
			itemPath := fmt.Sprintf("%s[%d]", path, i)
			var itemObj map[string]json.RawMessage
			if err := json.Unmarshal(item, &itemObj); err == nil {
				if _, hasType := itemObj["@type"]; hasType {
					nested := validateObject(itemObj, vocab, itemPath)
					parent.Issues = append(parent.Issues, nested.Issues...)
				}
			}
		}
	}
}

func extractTypes(obj map[string]json.RawMessage) []string {
	raw, ok := obj["@type"]
	if !ok {
		return nil
	}
	// String
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return []string{s}
	}
	// Array of strings
	var arr []string
	if err := json.Unmarshal(raw, &arr); err == nil {
		return arr
	}
	return nil
}

func isJSONLDKeyword(key string) bool {
	return strings.HasPrefix(key, "@")
}

func anyTypeKnown(types []string, vocab *vocabulary.Vocab) bool {
	for _, t := range types {
		if vocab.IsKnownType(t) {
			return true
		}
	}
	return false
}

func collectAncestors(types []string, vocab *vocabulary.Vocab) []string {
	seen := make(map[string]bool)
	var result []string
	for _, t := range types {
		for _, a := range vocab.AncestorsOf(t) {
			if !seen[a] {
				seen[a] = true
				result = append(result, a)
			}
		}
	}
	return result
}

func propertyPath(parent, key string) string {
	if parent == "" {
		return key
	}
	return parent + "." + key
}

func limitSlice(s []string, max int) []string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}
