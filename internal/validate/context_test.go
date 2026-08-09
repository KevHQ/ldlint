package validate

import (
	"encoding/json"
	"testing"
)

func TestIsSchemaOrgIRI(t *testing.T) {
	yes := []string{
		"https://schema.org", "http://schema.org", "https://schema.org/",
		"//schema.org", "https://www.schema.org/", " https://schema.org ",
		"https://schema.org#",
	}
	no := []string{"", "https://example.org", "https://schema.org.evil.com", "https://pending.schema.org"}
	for _, s := range yes {
		if !isSchemaOrgIRI(s) {
			t.Errorf("isSchemaOrgIRI(%q) = false, want true", s)
		}
	}
	for _, s := range no {
		if isSchemaOrgIRI(s) {
			t.Errorf("isSchemaOrgIRI(%q) = true, want false", s)
		}
	}
}

func TestParseContextShapes(t *testing.T) {
	cases := []struct {
		name      string
		raw       string
		schemaOrg bool
	}{
		{"string", `"https://schema.org"`, true},
		{"http string", `"http://schema.org"`, true},
		{"foreign string", `"https://example.org/v"`, false},
		{"array with schema.org", `["https://schema.org",{"ex":"https://example.org/"}]`, true},
		{"array without", `["https://example.org/a","https://example.org/b"]`, false},
		{"vocab schema.org", `{"@vocab":"https://schema.org/"}`, true},
		{"vocab foreign", `{"@vocab":"https://example.org/"}`, false},
		{"prefix-only schema.org", `{"schema":"https://schema.org/"}`, true},
		{"prefix-only foreign", `{"ex":"https://example.org/"}`, false},
	}
	for _, c := range cases {
		ctx := parseContext(json.RawMessage(c.raw), nil)
		if ctx.schemaOrg != c.schemaOrg {
			t.Errorf("%s: schemaOrg = %v, want %v", c.name, ctx.schemaOrg, c.schemaOrg)
		}
		if !ctx.declared {
			t.Errorf("%s: declared = false, want true", c.name)
		}
	}
}

func TestParseContextDefaultsAndInheritance(t *testing.T) {
	// No @context at all: schema.org is assumed, which keeps ldlint useful on
	// the very common context-less block.
	ctx := parseContext(nil, nil)
	if !ctx.schemaOrg || ctx.declared {
		t.Errorf("absent context: got schemaOrg=%v declared=%v, want true/false", ctx.schemaOrg, ctx.declared)
	}

	// A nested node without its own context keeps the enclosing one.
	foreign := parseContext(json.RawMessage(`"https://example.org/v"`), nil)
	if got := parseContext(nil, foreign); got != foreign {
		t.Error("a node without @context should inherit the active context")
	}

	// Its own context wins over the inherited one.
	own := parseContext(json.RawMessage(`"https://schema.org"`), foreign)
	if !own.schemaOrg {
		t.Error("a declared @context should override the inherited one")
	}
}

func TestResolveTerms(t *testing.T) {
	ctx := parseContext(json.RawMessage(
		`["https://schema.org",{"ex":"https://example.org/","sprockets":"https://example.org/s"}]`), nil)

	cases := []struct {
		term string
		name string
		ok   bool
	}{
		{"name", "name", true},                    // plain schema.org term
		{"ex:widget", "", false},                  // foreign prefix
		{"sprockets", "", false},                  // defined by the context itself
		{"unknownprefix:thing", "", false},        // undeclared prefix
		{"https://schema.org/name", "name", true}, // full schema.org IRI
		{"https://example.org/name", "", false},   // full foreign IRI
	}
	for _, c := range cases {
		name, ok := ctx.resolve(c.term)
		if name != c.name || ok != c.ok {
			t.Errorf("resolve(%q) = (%q, %v), want (%q, %v)", c.term, name, ok, c.name, c.ok)
		}
	}

	// Under a schema.org prefix mapping, the prefixed form resolves.
	pref := parseContext(json.RawMessage(`{"schema":"https://schema.org/"}`), nil)
	if name, ok := pref.resolve("schema:name"); name != "name" || !ok {
		t.Errorf(`resolve("schema:name") = (%q, %v), want ("name", true)`, name, ok)
	}
}

func TestForeignContextIsNotedNotErrored(t *testing.T) {
	// Regression: a non-schema.org vocabulary reported every term as invented,
	// which would have measured ldlint's bug rather than the site's markup.
	vocab := loadTestVocab(t)
	result := Block(json.RawMessage(
		`{"@context":"https://example.org/v","@type":"Widget","sprocketCount":3}`), vocab)

	if len(result.Issues) != 1 {
		t.Fatalf("got %d issues, want 1: %+v", len(result.Issues), result.Issues)
	}
	issue := result.Issues[0]
	if issue.Kind != KindContext {
		t.Errorf("Kind = %s, want %s", issue.Kind, KindContext)
	}
	if issue.Severity != SeverityInfo {
		t.Errorf("Severity = %s, want %s", issue.Severity, SeverityInfo)
	}

	r := Result{Schemas: []SchemaResult{result}}
	if r.TotalErrors() != 0 {
		t.Errorf("TotalErrors = %d, want 0 -- a foreign vocabulary must not fail a build", r.TotalErrors())
	}
	if r.TotalInfo() != 1 {
		t.Errorf("TotalInfo = %d, want 1", r.TotalInfo())
	}
}

func TestForeignTermsSkippedButSchemaTermsStillChecked(t *testing.T) {
	vocab := loadTestVocab(t)
	result := Block(json.RawMessage(
		`{"@context":["https://schema.org",{"ex":"https://example.org/"}],
		  "@type":"Person","name":"a","ex:sprockets":3,"bogusProp":1}`), vocab)

	var kinds []string
	for _, i := range result.Issues {
		kinds = append(kinds, string(i.Kind)+":"+i.Property)
	}
	if len(result.Issues) != 1 || result.Issues[0].Property != "bogusProp" {
		t.Fatalf("issues = %v, want only PROPERTY:bogusProp", kinds)
	}
}

func TestContextNotedOncePerBlock(t *testing.T) {
	vocab := loadTestVocab(t)
	result := Block(json.RawMessage(
		`{"@context":"https://example.org/v","@type":"Widget","part":{"@type":"Sprocket","teeth":9}}`), vocab)

	if len(result.Issues) != 1 {
		t.Errorf("got %d issues, want 1 -- nested nodes share the context and must not repeat the note: %+v",
			len(result.Issues), result.Issues)
	}
}

func TestLocallyDefinedTermIsNotJudged(t *testing.T) {
	vocab := loadTestVocab(t)
	result := Block(json.RawMessage(
		`{"@context":{"@vocab":"https://schema.org/","sprockets":"https://example.org/s"},
		  "@type":"Person","name":"a","sprockets":3}`), vocab)

	if len(result.Issues) != 0 {
		t.Errorf("expected no issues, got %+v", result.Issues)
	}
	if result.Properties != 2 {
		t.Errorf("Properties = %d, want 2 (a skipped term is still counted)", result.Properties)
	}
}

func TestSchemaOrgAliasIsStillValidated(t *testing.T) {
	// A context may alias a schema.org term instead of drawing it from a
	// vocabulary. Treating the alias as context-defined silently skipped it.
	vocab := loadTestVocab(t)
	const doc = `{"@context":{"@vocab":"https://schema.org/","recipeYield":"https://schema.org/recipeYield"},
	              "@type":"Person","recipeYield":"4"}`

	result := Block(json.RawMessage(doc), vocab)
	if len(result.Issues) != 1 || result.Issues[0].Kind != KindProperty {
		t.Fatalf("recipeYield is not valid on Person and must still be reported, got %+v", result.Issues)
	}

	// An alias to another vocabulary is still skipped.
	foreign := Block(json.RawMessage(
		`{"@context":{"@vocab":"https://schema.org/","sprockets":"https://example.org/s"},
		  "@type":"Person","sprockets":3}`), vocab)
	if len(foreign.Issues) != 0 {
		t.Errorf("a foreign alias should be skipped, got %+v", foreign.Issues)
	}
}

func TestNestedForeignContextIsNoted(t *testing.T) {
	// A nested node that switches vocabulary goes unvalidated, so it has to say
	// so -- otherwise the parent reports OK and the subtree vanishes.
	vocab := loadTestVocab(t)
	const doc = `{"@context":"https://schema.org","@type":"Person",
	              "knowsAbout":{"@context":"https://example.org/v","@type":"Widget","sprockets":9}}`

	result := Block(json.RawMessage(doc), vocab)
	var notes []Issue
	for _, i := range result.Issues {
		if i.Kind == KindContext {
			notes = append(notes, i)
		}
	}
	if len(notes) != 1 {
		t.Fatalf("want one CONTEXT note for the nested vocabulary switch, got %+v", result.Issues)
	}
	if notes[0].Path != "knowsAbout" {
		t.Errorf("note Path = %q, want knowsAbout so the subtree is locatable", notes[0].Path)
	}
}

func TestResolveAliasedTerm(t *testing.T) {
	ctx := parseContext(json.RawMessage(`{"@vocab":"https://schema.org/","alias":"https://schema.org/name"}`), nil)
	if name, ok := ctx.resolve("alias"); name != "name" || !ok {
		t.Errorf(`resolve("alias") = (%q, %v), want ("name", true)`, name, ok)
	}
}
