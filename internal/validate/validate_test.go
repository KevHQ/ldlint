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
