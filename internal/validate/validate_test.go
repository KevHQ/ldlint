package validate

import (
	"encoding/json"
	"testing"

	"github.com/kevhq/ldlint/internal/vocabulary"
)

func loadTestVocab(t *testing.T) *vocabulary.Vocab {
	t.Helper()
	vocab, err := vocabulary.Load(false)
	if err != nil {
		t.Fatalf("failed to load vocabulary: %v", err)
	}
	return vocab
}

func TestValidBlock(t *testing.T) {
	vocab := loadTestVocab(t)
	data := json.RawMessage(`{
		"@context": "https://schema.org",
		"@type": "Person",
		"name": "Dora",
		"jobTitle": "Tour Guide",
		"url": "https://example.com"
	}`)

	result := Block(data, vocab)
	if len(result.Issues) != 0 {
		t.Errorf("expected no issues, got %d: %v", len(result.Issues), result.Issues)
	}
	if result.Properties != 3 { // name, jobTitle, url (not @context, @type)
		t.Errorf("expected 3 properties, got %d", result.Properties)
	}
}

func TestInvalidProperty(t *testing.T) {
	vocab := loadTestVocab(t)
	data := json.RawMessage(`{
		"@type": "TouristTrip",
		"name": "Monte Alban",
		"guide": {"@type": "Person", "name": "Dora"}
	}`)

	result := Block(data, vocab)
	found := false
	for _, issue := range result.Issues {
		if issue.Kind == KindProperty && issue.Property == "guide" {
			found = true
		}
	}
	if !found {
		t.Error("expected PROPERTY error for 'guide' on TouristTrip")
	}
}

func TestUnknownType(t *testing.T) {
	vocab := loadTestVocab(t)
	data := json.RawMessage(`{
		"@type": "FakeType123",
		"name": "test"
	}`)

	result := Block(data, vocab)
	found := false
	for _, issue := range result.Issues {
		if issue.Kind == KindType {
			found = true
		}
	}
	if !found {
		t.Error("expected TYPE error for unknown type")
	}
}

func TestMultiType(t *testing.T) {
	vocab := loadTestVocab(t)
	// LocalBusiness is both a Place and Organization
	data := json.RawMessage(`{
		"@type": ["LocalBusiness", "Store"],
		"name": "Test Store",
		"telephone": "+1234567890"
	}`)

	result := Block(data, vocab)
	if len(result.Issues) != 0 {
		t.Errorf("expected no issues for multi-type, got %d: %v", len(result.Issues), result.Issues)
	}
}

func TestNestedValidation(t *testing.T) {
	vocab := loadTestVocab(t)
	data := json.RawMessage(`{
		"@type": "WebPage",
		"name": "Test Page",
		"about": {
			"@type": "TouristTrip",
			"name": "Tour",
			"guide": {"@type": "Person", "name": "Dora"}
		}
	}`)

	result := Block(data, vocab)
	found := false
	for _, issue := range result.Issues {
		if issue.Kind == KindProperty && issue.Property == "guide" {
			found = true
		}
	}
	if !found {
		t.Error("expected nested PROPERTY error for 'guide' on TouristTrip")
	}
}

func TestParseError(t *testing.T) {
	vocab := loadTestVocab(t)
	data := json.RawMessage(`not json`)

	result := Block(data, vocab)
	if len(result.Issues) == 0 {
		t.Error("expected parse error")
	}
	if result.Issues[0].Kind != KindParse {
		t.Errorf("expected PARSE kind, got %s", result.Issues[0].Kind)
	}
}

func TestSupersededPropertyWarns(t *testing.T) {
	vocab := loadTestVocab(t)
	data := json.RawMessage(`{"@type":"Organization","name":"Acme","serviceArea":"Ireland"}`)

	result := Block(data, vocab)
	if len(result.Issues) != 1 {
		t.Fatalf("got %d issues, want 1: %+v", len(result.Issues), result.Issues)
	}
	issue := result.Issues[0]
	if issue.Kind != KindSuperseded {
		t.Errorf("Kind = %s, want %s", issue.Kind, KindSuperseded)
	}
	if issue.Severity != SeverityWarning {
		t.Errorf("Severity = %s, want %s -- deprecated markup must not fail a build", issue.Severity, SeverityWarning)
	}
	if issue.ReplacedBy != "areaServed" {
		t.Errorf("ReplacedBy = %q, want areaServed", issue.ReplacedBy)
	}
}

func TestSupersededTypeWarns(t *testing.T) {
	vocab := loadTestVocab(t)
	result := Block(json.RawMessage(`{"@type":"Code","name":"x"}`), vocab)

	if len(result.Issues) != 1 || result.Issues[0].Kind != KindSuperseded {
		t.Fatalf("want one SUPERSEDED issue, got %+v", result.Issues)
	}
	if result.Issues[0].ReplacedBy != "SoftwareSourceCode" {
		t.Errorf("ReplacedBy = %q, want SoftwareSourceCode", result.Issues[0].ReplacedBy)
	}
}

func TestWarningsDoNotCountAsErrors(t *testing.T) {
	vocab := loadTestVocab(t)
	r := Result{Schemas: []SchemaResult{
		Block(json.RawMessage(`{"@type":"Organization","serviceArea":"IE","bogusProp":1}`), vocab),
	}}
	if got := r.TotalErrors(); got != 1 {
		t.Errorf("TotalErrors = %d, want 1 (the warning must not count)", got)
	}
	if got := r.TotalWarnings(); got != 1 {
		t.Errorf("TotalWarnings = %d, want 1", got)
	}
	if got := r.TotalIssues(); got != 2 {
		t.Errorf("TotalIssues = %d, want 2", got)
	}
}

func TestEveryIssueCarriesSeverity(t *testing.T) {
	vocab := loadTestVocab(t)
	blocks := []string{
		`{"@type":"Organization","bogusProp":1}`,
		`{"@type":"NotARealType"}`,
		`{"@type":"Organization","serviceArea":"IE"}`,
		`42`,
	}
	for _, b := range blocks {
		for _, issue := range Block(json.RawMessage(b), vocab).Issues {
			if issue.Severity == "" {
				t.Errorf("%s: issue %s has no severity", b, issue.Kind)
			}
			if issue.Severity != issue.Kind.Severity() {
				t.Errorf("%s: severity %q does not match kind %s", b, issue.Severity, issue.Kind)
			}
		}
	}
}
