package validate

import (
	"encoding/json"
	"strings"
)

// jsonldContext is the active @context for a node: which vocabularies supply its
// terms. Without it every property is judged against schema.org, so markup from
// another vocabulary reports as invented.
type jsonldContext struct {
	// declared is false when no @context was seen, in which case schema.org is
	// assumed -- the pragmatic default for a schema.org linter.
	declared  bool
	schemaOrg bool
	// prefixes maps a compact-IRI prefix to the vocabulary it names.
	prefixes map[string]string
	// terms are names the context defines itself rather than drawing from a
	// vocabulary, so schema.org has no opinion on them.
	terms map[string]bool
	// sources names the non-schema.org vocabularies, for reporting.
	sources []string
}

func assumedSchemaOrg() *jsonldContext {
	return &jsonldContext{schemaOrg: true}
}

// parseContext resolves a node's @context, falling back to the enclosing one.
// A nested node without its own @context inherits the active context.
func parseContext(raw json.RawMessage, inherited *jsonldContext) *jsonldContext {
	if len(raw) == 0 {
		if inherited != nil {
			return inherited
		}
		return assumedSchemaOrg()
	}
	ctx := &jsonldContext{
		declared: true,
		prefixes: make(map[string]string),
		terms:    make(map[string]bool),
	}
	ctx.absorb(raw)
	return ctx
}

func (c *jsonldContext) absorb(raw json.RawMessage) {
	var iri string
	if json.Unmarshal(raw, &iri) == nil {
		c.addVocabulary(iri)
		return
	}

	var arr []json.RawMessage
	if json.Unmarshal(raw, &arr) == nil {
		for _, entry := range arr {
			c.absorb(entry)
		}
		return
	}

	var obj map[string]json.RawMessage
	if json.Unmarshal(raw, &obj) != nil {
		return
	}
	for key, val := range obj {
		if key == "@vocab" {
			var vocab string
			if json.Unmarshal(val, &vocab) == nil {
				c.addVocabulary(vocab)
			}
			continue
		}
		if strings.HasPrefix(key, "@") {
			continue
		}
		// A string value is a prefix mapping or a term IRI; either way the
		// context, not schema.org, defines what the name means.
		var mapped string
		if json.Unmarshal(val, &mapped) == nil {
			c.prefixes[key] = mapped
			if isSchemaOrgIRI(mapped) {
				// {"schema": "https://schema.org/"} still means schema.org.
				c.schemaOrg = true
			}
		}
		c.terms[key] = true
	}
}

func (c *jsonldContext) addVocabulary(iri string) {
	switch {
	case iri == "":
	case isSchemaOrgIRI(iri):
		c.schemaOrg = true
	default:
		c.sources = append(c.sources, iri)
	}
}

// resolve maps a term to the schema.org name to validate it under. ok is false
// when the term belongs to another vocabulary and schema.org cannot judge it.
func (c *jsonldContext) resolve(term string) (name string, ok bool) {
	// A context may alias a schema.org term rather than draw it from a
	// vocabulary: {"name": "https://schema.org/name"}. That is still schema.org,
	// so resolve through the mapping before giving up on the term.
	if iri, mapped := c.prefixes[term]; mapped {
		if base, local, found := splitIRI(iri); found && isSchemaOrgIRI(base) {
			return local, true
		}
		return "", false
	}
	if c.terms[term] {
		return "", false
	}
	i := strings.IndexByte(term, ':')
	if i < 0 {
		return term, true
	}
	prefix, local := term[:i], term[i+1:]
	if iri, mapped := c.prefixes[prefix]; mapped {
		if isSchemaOrgIRI(iri) {
			return local, true
		}
		return "", false
	}
	// A term written as a full IRI rather than through a prefix.
	if base, name, found := splitIRI(term); found && isSchemaOrgIRI(base) {
		return name, true
	}
	return "", false
}

// splitIRI separates a term IRI into its vocabulary and its local name.
func splitIRI(term string) (base, name string, ok bool) {
	i := strings.LastIndexAny(term, "/#")
	if i < 0 || i+1 >= len(term) {
		return "", "", false
	}
	return term[:i], term[i+1:], true
}

// describe names the vocabularies in play, for an operator-facing message.
func (c *jsonldContext) describe() string {
	if len(c.sources) == 0 {
		return "a non-schema.org vocabulary"
	}
	return strings.Join(c.sources, ", ")
}

func isSchemaOrgIRI(iri string) bool {
	s := strings.TrimSpace(iri)
	s = strings.TrimRight(s, "/#")
	for _, scheme := range []string{"https://", "http://", "//"} {
		s = strings.TrimPrefix(s, scheme)
	}
	s = strings.TrimPrefix(s, "www.")
	return s == "schema.org"
}
