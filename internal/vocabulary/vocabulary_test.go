package vocabulary

import (
	"testing"
)

func loadTestVocab(t *testing.T) *Vocab {
	t.Helper()
	vocab, err := Load(false)
	if err != nil {
		t.Fatalf("failed to load vocabulary: %v", err)
	}
	return vocab
}

func TestKnownTypes(t *testing.T) {
	vocab := loadTestVocab(t)

	known := []string{"Thing", "Person", "LocalBusiness", "WebPage", "TouristTrip", "FAQPage", "ItemList", "Offer"}
	for _, typ := range known {
		if !vocab.IsKnownType(typ) {
			t.Errorf("expected %q to be a known type", typ)
		}
	}

	if vocab.IsKnownType("FakeType123") {
		t.Error("expected FakeType123 to be unknown")
	}
}

func TestAncestors(t *testing.T) {
	vocab := loadTestVocab(t)

	ancestors := vocab.AncestorsOf("LocalBusiness")
	want := map[string]bool{"Place": true, "Organization": true, "Thing": true}
	for _, a := range ancestors {
		delete(want, a)
	}
	if len(want) > 0 {
		t.Errorf("missing ancestors for LocalBusiness: %v", want)
	}

	ancestors = vocab.AncestorsOf("TouristTrip")
	found := false
	for _, a := range ancestors {
		if a == "Trip" {
			found = true
		}
	}
	if !found {
		t.Error("expected TouristTrip to have Trip as ancestor")
	}
}

func TestValidProperties(t *testing.T) {
	vocab := loadTestVocab(t)

	// name is on Thing, should be valid on everything
	if !vocab.IsValidProperty("Person", "name") {
		t.Error("expected 'name' to be valid on Person")
	}
	if !vocab.IsValidProperty("LocalBusiness", "name") {
		t.Error("expected 'name' to be valid on LocalBusiness")
	}

	// telephone is on Organization and ContactPoint
	if !vocab.IsValidProperty("LocalBusiness", "telephone") {
		t.Error("expected 'telephone' to be valid on LocalBusiness")
	}

	// guide was never valid on TouristTrip
	if vocab.IsValidProperty("TouristTrip", "guide") {
		t.Error("expected 'guide' to NOT be valid on TouristTrip")
	}

	// availableLanguage is not valid on Offer
	if vocab.IsValidProperty("Offer", "availableLanguage") {
		t.Error("expected 'availableLanguage' to NOT be valid on Offer")
	}

	// availableLanguage IS valid on TouristAttraction
	if !vocab.IsValidProperty("TouristAttraction", "availableLanguage") {
		t.Error("expected 'availableLanguage' to be valid on TouristAttraction")
	}
}

func TestPropertyDomains(t *testing.T) {
	vocab := loadTestVocab(t)

	domains := vocab.DomainsOf("name")
	if len(domains) == 0 {
		t.Error("expected 'name' to have at least one domain")
	}
	found := false
	for _, d := range domains {
		if d == "Thing" {
			found = true
		}
	}
	if !found {
		t.Error("expected 'name' to be in domain of Thing")
	}
}

func TestSupersededTerms(t *testing.T) {
	vocab := loadTestVocab(t)

	if got, ok := vocab.SupersededProperty("serviceArea"); !ok || got != "areaServed" {
		t.Errorf("SupersededProperty(serviceArea) = %q, %v; want areaServed, true", got, ok)
	}
	if got, ok := vocab.SupersededType("Code"); !ok || got != "SoftwareSourceCode" {
		t.Errorf("SupersededType(Code) = %q, %v; want SoftwareSourceCode, true", got, ok)
	}
	if _, ok := vocab.SupersededProperty("name"); ok {
		t.Error("'name' is current and must not be reported as superseded")
	}
	if _, ok := vocab.SupersededType("Person"); ok {
		t.Error("'Person' is current and must not be reported as superseded")
	}
	// Season is superseded as both a type and a property, which is why the two
	// are tracked separately.
	if _, ok := vocab.SupersededType("Season"); !ok {
		t.Error("expected the Season type to be superseded")
	}
	if _, ok := vocab.SupersededProperty("season"); !ok {
		t.Error("expected the season property to be superseded")
	}
	// A superseded property is still valid markup.
	if !vocab.IsValidProperty("Organization", "serviceArea") {
		t.Error("serviceArea should still be a valid property on Organization")
	}
}

func TestFetchClientHasTimeout(t *testing.T) {
	// A bare http.Get has no timeout, so a stalled schema.org connection would
	// hang ldlint forever instead of falling back to the cache.
	if httpClient.Timeout <= 0 {
		t.Error("vocabulary fetch client has no timeout")
	}
}
