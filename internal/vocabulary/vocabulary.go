// Package vocabulary fetches, caches, and queries the schema.org vocabulary.
package vocabulary

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	vocabURL  = "https://schema.org/version/latest/schemaorg-current-https.jsonld"
	cacheTTL  = 7 * 24 * time.Hour
	cacheFile = "vocabulary.jsonld"
	metaFile  = "cache-meta.json"
	// fetchTimeout bounds the whole request. Without it a stalled connection
	// hangs ldlint indefinitely rather than falling back to the cache.
	fetchTimeout = 30 * time.Second
)

var httpClient = &http.Client{Timeout: fetchTimeout}

// Vocab holds the parsed schema.org vocabulary lookups.
type Vocab struct {
	// ValidProperties maps a schema.org type to its valid properties (including inherited).
	ValidProperties map[string]map[string]bool
	// TypeAncestors maps a schema.org type to its ancestor types (via rdfs:subClassOf).
	TypeAncestors map[string][]string
	// PropertyDomains maps a property name to the types it is valid on.
	PropertyDomains map[string][]string
	// SupersededTypes and SupersededProperties map a deprecated term to its
	// replacement. Kept apart because a type and a property can share a name
	// (Season and season are both superseded).
	SupersededTypes      map[string]string
	SupersededProperties map[string]string
}

// SupersededType returns the replacement for a deprecated type.
func (v *Vocab) SupersededType(typeName string) (string, bool) {
	replacement, ok := v.SupersededTypes[typeName]
	return replacement, ok
}

// SupersededProperty returns the replacement for a deprecated property.
func (v *Vocab) SupersededProperty(property string) (string, bool) {
	replacement, ok := v.SupersededProperties[property]
	return replacement, ok
}

// PropertiesOf returns all valid properties for a type (including inherited). Not sorted.
func (v *Vocab) PropertiesOf(typeName string) []string {
	props, ok := v.ValidProperties[typeName]
	if !ok {
		return nil
	}
	result := make([]string, 0, len(props))
	for p := range props {
		result = append(result, p)
	}
	return result
}

// IsKnownType returns true if the type exists in the vocabulary.
func (v *Vocab) IsKnownType(typeName string) bool {
	_, ok := v.ValidProperties[typeName]
	return ok
}

// IsValidProperty returns true if the property is valid on the given type (including ancestors).
func (v *Vocab) IsValidProperty(typeName, property string) bool {
	props, ok := v.ValidProperties[typeName]
	if !ok {
		return false
	}
	return props[property]
}

// AncestorsOf returns the ancestor chain for a type.
func (v *Vocab) AncestorsOf(typeName string) []string {
	return v.TypeAncestors[typeName]
}

// DomainsOf returns the types a property is valid on.
func (v *Vocab) DomainsOf(property string) []string {
	return v.PropertyDomains[property]
}

// Load loads the vocabulary, using cache if available and fresh.
func Load(refresh bool) (*Vocab, error) {
	cacheDir, err := cacheDirectory()
	if err != nil {
		return nil, err
	}

	vocabPath := filepath.Join(cacheDir, cacheFile)
	metaPath := filepath.Join(cacheDir, metaFile)

	if !refresh && isCacheFresh(metaPath) {
		data, err := os.ReadFile(vocabPath)
		if err == nil {
			return parse(data)
		}
	}

	data, err := fetch()
	if err != nil {
		// Fall back to stale cache if fetch fails
		data, readErr := os.ReadFile(vocabPath)
		if readErr != nil {
			return nil, fmt.Errorf("fetch failed: %w (no cached vocabulary available)", err)
		}
		fmt.Fprintf(os.Stderr, "ldlint: fetch failed, using stale cache: %v\n", err)
		return parse(data)
	}

	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(vocabPath, data, 0o644); err != nil {
		return nil, err
	}
	meta, _ := json.Marshal(map[string]string{"fetched": time.Now().UTC().Format(time.RFC3339)})
	_ = os.WriteFile(metaPath, meta, 0o644)

	return parse(data)
}

func cacheDirectory() (string, error) {
	cacheHome := os.Getenv("XDG_CACHE_HOME")
	if cacheHome == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		cacheHome = filepath.Join(home, ".cache")
	}
	return filepath.Join(cacheHome, "ldlint"), nil
}

func isCacheFresh(metaPath string) bool {
	data, err := os.ReadFile(metaPath)
	if err != nil {
		return false
	}
	var meta map[string]string
	if err := json.Unmarshal(data, &meta); err != nil {
		return false
	}
	fetched, err := time.Parse(time.RFC3339, meta["fetched"])
	if err != nil {
		return false
	}
	return time.Since(fetched) < cacheTTL
}

func fetch() ([]byte, error) {
	resp, err := httpClient.Get(vocabURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d from %s", resp.StatusCode, vocabURL)
	}
	return io.ReadAll(resp.Body)
}

// rawVocab is the top-level structure of the schema.org JSON-LD vocabulary.
type rawVocab struct {
	Graph []json.RawMessage `json:"@graph"`
}

// graphNode represents a single entry in the @graph array.
// The vocabulary uses "schema:" prefixed keys, not full URLs.
type graphNode struct {
	ID             string          `json:"@id"`
	Type           json.RawMessage `json:"@type"`
	Label          json.RawMessage `json:"rdfs:label"`
	SubClassOf     json.RawMessage `json:"rdfs:subClassOf"`
	DomainIncludes json.RawMessage `json:"schema:domainIncludes"`
	RangeIncludes  json.RawMessage `json:"schema:rangeIncludes"`
	SupersededBy   json.RawMessage `json:"schema:supersededBy"`
}

func parse(data []byte) (*Vocab, error) {
	var raw rawVocab
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parsing vocabulary: %w", err)
	}

	// First pass: collect all classes and their parent classes
	classParents := make(map[string][]string) // type -> direct parents
	// Second pass: collect all properties and their domains (using sets to dedupe)
	propertyDomainSets := make(map[string]map[string]bool) // property -> set of types

	supersededTypes := make(map[string]string)
	supersededProperties := make(map[string]string)

	for _, rawNode := range raw.Graph {
		var node graphNode
		if err := json.Unmarshal(rawNode, &node); err != nil {
			continue
		}

		name := stripPrefix(node.ID)
		if name == "" {
			continue
		}

		types := extractStringOrArray(node.Type)

		var supersededBy string
		if refs := extractIDRefs(node.SupersededBy); len(refs) > 0 {
			supersededBy = stripPrefix(refs[0])
		}

		if containsAny(types, "rdfs:Class") {
			parents := extractIDRefs(node.SubClassOf)
			for i, p := range parents {
				parents[i] = stripPrefix(p)
			}
			classParents[name] = parents
			if supersededBy != "" {
				supersededTypes[name] = supersededBy
			}
		}

		if containsAny(types, "rdf:Property") {
			domains := extractIDRefs(node.DomainIncludes)
			if propertyDomainSets[name] == nil {
				propertyDomainSets[name] = make(map[string]bool)
			}
			for _, d := range domains {
				propertyDomainSets[name][stripPrefix(d)] = true
			}
			if supersededBy != "" {
				supersededProperties[name] = supersededBy
			}
		}
	}

	// Flatten domain sets to slices
	propertyDomains := make(map[string][]string, len(propertyDomainSets))
	for prop, domainSet := range propertyDomainSets {
		for d := range domainSet {
			propertyDomains[prop] = append(propertyDomains[prop], d)
		}
	}

	// Build ancestor chains
	typeAncestors := make(map[string][]string)
	for typeName := range classParents {
		typeAncestors[typeName] = buildAncestors(typeName, classParents)
	}

	// Invert the ancestor chains once. Walking every type looking for each
	// domain instead costs types x ancestors per property, which dominates startup.
	descendants := make(map[string][]string, len(classParents))
	for typeName, ancestors := range typeAncestors {
		for _, ancestor := range ancestors {
			descendants[ancestor] = append(descendants[ancestor], typeName)
		}
	}

	// Build valid properties per type
	validProperties := make(map[string]map[string]bool, len(classParents))
	for typeName := range classParents {
		validProperties[typeName] = make(map[string]bool)
	}
	for prop, domains := range propertyDomains {
		for _, domain := range domains {
			// Add to the domain type itself
			if props, ok := validProperties[domain]; ok {
				props[prop] = true
			}
			// Add to all descendants of the domain type
			for _, typeName := range descendants[domain] {
				props, ok := validProperties[typeName]
				if !ok {
					props = make(map[string]bool)
					validProperties[typeName] = props
				}
				props[prop] = true
			}
		}
	}

	return &Vocab{
		ValidProperties:      validProperties,
		TypeAncestors:        typeAncestors,
		PropertyDomains:      propertyDomains,
		SupersededTypes:      supersededTypes,
		SupersededProperties: supersededProperties,
	}, nil
}

func buildAncestors(typeName string, classParents map[string][]string) []string {
	seen := make(map[string]bool)
	var result []string
	var walk func(string)
	walk = func(t string) {
		parents, ok := classParents[t]
		if !ok {
			return
		}
		for _, p := range parents {
			if p != "" && !seen[p] {
				seen[p] = true
				result = append(result, p)
				walk(p)
			}
		}
	}
	walk(typeName)
	return result
}

func stripPrefix(id string) string {
	id = strings.TrimPrefix(id, "https://schema.org/")
	id = strings.TrimPrefix(id, "http://schema.org/")
	id = strings.TrimPrefix(id, "schema:")
	return id
}

func extractStringOrArray(raw json.RawMessage) []string {
	if raw == nil {
		return nil
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return []string{s}
	}
	var arr []string
	if err := json.Unmarshal(raw, &arr); err == nil {
		return arr
	}
	return nil
}

func extractIDRefs(raw json.RawMessage) []string {
	if raw == nil {
		return nil
	}
	// Single object: {"@id": "..."}
	var single struct {
		ID string `json:"@id"`
	}
	if err := json.Unmarshal(raw, &single); err == nil && single.ID != "" {
		return []string{single.ID}
	}
	// Array of objects: [{"@id": "..."}, ...]
	var arr []struct {
		ID string `json:"@id"`
	}
	if err := json.Unmarshal(raw, &arr); err == nil {
		var ids []string
		for _, a := range arr {
			if a.ID != "" {
				ids = append(ids, a.ID)
			}
		}
		return ids
	}
	return nil
}

func containsAny(slice []string, targets ...string) bool {
	for _, s := range slice {
		for _, t := range targets {
			if s == t {
				return true
			}
		}
	}
	return false
}
