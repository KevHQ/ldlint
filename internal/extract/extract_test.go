package extract

import (
	"encoding/json"
	"strings"
	"testing"
)

// blocksFrom runs FromReader over s and fails the test on a reader error.
func blocksFrom(t *testing.T, s string) []Block {
	t.Helper()
	blocks, err := FromReader(strings.NewReader(s))
	if err != nil {
		t.Fatalf("FromReader: %v", err)
	}
	return blocks
}

// types collects the @type of each block, using "!" for blocks that failed to parse.
func types(t *testing.T, blocks []Block) []string {
	t.Helper()
	var out []string
	for _, b := range blocks {
		if b.ParseError != "" {
			out = append(out, "!")
			continue
		}
		var obj struct {
			Type string `json:"@type"`
		}
		if err := json.Unmarshal(b.Data, &obj); err != nil {
			t.Fatalf("block %d: %v", b.Source, err)
		}
		out = append(out, obj.Type)
	}
	return out
}

func TestGraphUnwrappedInHTML(t *testing.T) {
	// Regression: KevHQ/ldlint#1 -- @graph in HTML validated as one typeless
	// object and reported OK.
	const doc = `<html><head>
<script type="application/ld+json">
{"@context":"https://schema.org","@graph":[
  {"@type":"Organization","name":"David Gardiner"},
  {"@type":"WebSite","name":"Dave's Daydreams"}
]}
</script>
</head></html>`

	got := types(t, blocksFrom(t, doc))
	want := []string{"Organization", "WebSite"}
	if !equal(got, want) {
		t.Errorf("types = %v, want %v", got, want)
	}
}

func TestGraphInHTMLMatchesRawJSON(t *testing.T) {
	const jsonLD = `{"@context":"https://schema.org","@graph":[{"@type":"Organization"},{"@type":"WebSite"}]}`

	raw := types(t, blocksFrom(t, jsonLD))
	embedded := types(t, blocksFrom(t, `<script type="application/ld+json">`+jsonLD+`</script>`))
	if !equal(raw, embedded) {
		t.Errorf("raw JSON gave %v but the same markup in HTML gave %v", raw, embedded)
	}
}

func TestScriptTypeMatching(t *testing.T) {
	// Missing a block here silently reports the page as clean.
	accept := []string{
		`application/ld+json`,
		`application/LD+JSON`,
		`Application/Ld+Json`,
		` application/ld+json `,
		`application/ld+json; charset=utf-8`,
	}
	for _, typ := range accept {
		doc := `<script type="` + typ + `">{"@type":"Person"}</script>`
		if got := blocksFrom(t, doc); len(got) != 1 {
			t.Errorf("type=%q: got %d blocks, want 1", typ, len(got))
		}
	}

	reject := []string{`application/json`, `text/javascript`, `application/ld+jsonx`, ``}
	for _, typ := range reject {
		doc := `<script type="` + typ + `">{"@type":"Person"}</script>`
		if got := blocksFrom(t, doc); len(got) != 0 {
			t.Errorf("type=%q: got %d blocks, want 0", typ, len(got))
		}
	}
}

func TestBadBlockDoesNotDiscardGoodBlocks(t *testing.T) {
	const doc = `<html><head>
<script type="application/ld+json">{"@type":"Person"}</script>
<script type="application/ld+json">{"@type": broken,,}</script>
<script type="application/ld+json">{"@type":"Organization"}</script>
</head></html>`

	blocks := blocksFrom(t, doc)
	got := types(t, blocks)
	want := []string{"Person", "!", "Organization"}
	if !equal(got, want) {
		t.Fatalf("types = %v, want %v", got, want)
	}
	if blocks[1].Source != 1 {
		t.Errorf("bad block Source = %d, want 1", blocks[1].Source)
	}
	if strings.Contains(blocks[1].ParseError, "json.RawMessage") {
		t.Errorf("ParseError leaks Go internals: %q", blocks[1].ParseError)
	}
}

func TestSourceIndexPerScriptTag(t *testing.T) {
	// Blocks unwrapped from one @graph share the Source of their script tag.
	const doc = `<script type="application/ld+json">{"@type":"Person"}</script>
<script type="application/ld+json">{"@graph":[{"@type":"A"},{"@type":"B"}]}</script>`

	blocks := blocksFrom(t, doc)
	var got []int
	for _, b := range blocks {
		got = append(got, b.Source)
	}
	if want := []int{0, 1, 1}; !equalInt(got, want) {
		t.Errorf("Source indices = %v, want %v", got, want)
	}
}

func TestTopLevelArray(t *testing.T) {
	got := types(t, blocksFrom(t, `[{"@type":"Person"},{"@type":"Organization"}]`))
	if want := []string{"Person", "Organization"}; !equal(got, want) {
		t.Errorf("types = %v, want %v", got, want)
	}
}

func TestNonSchemaJSON(t *testing.T) {
	// Valid JSON that is not a schema should be flagged, not silently accepted.
	for _, doc := range []string{`"a string"`, `42`, `true`} {
		blocks := blocksFrom(t, doc)
		if len(blocks) != 1 || blocks[0].ParseError == "" {
			t.Errorf("%s: expected a parse error, got %+v", doc, blocks)
		}
	}
}

func TestIgnoresNonLDScripts(t *testing.T) {
	const doc = `<script>var x = {"@type":"Person"};</script>
<script src="app.js"></script>
<script type="application/ld+json">{"@type":"Person"}</script>`

	if got := blocksFrom(t, doc); len(got) != 1 {
		t.Errorf("got %d blocks, want 1", len(got))
	}
}

func TestDeeplyNestedInputIsRejectedNotFatal(t *testing.T) {
	// expand() recurses through nested arrays, so a hostile page could exhaust
	// the stack -- reachable now that ldlint fetches URLs.
	deep := strings.Repeat("[", 100000) + `{"@type":"Person"}` + strings.Repeat("]", 100000)

	blocks := blocksFrom(t, deep)
	if len(blocks) != 1 || blocks[0].ParseError == "" {
		t.Fatalf("expected one parse error, got %d blocks", len(blocks))
	}
	if !strings.Contains(blocks[0].ParseError, "invalid JSON") {
		t.Errorf("ParseError = %q, want an invalid-JSON message", blocks[0].ParseError)
	}
}

func TestParseErrorMessages(t *testing.T) {
	// Malformed JSON and wrong-shape JSON must not collapse into one message.
	blocks := blocksFrom(t, `{"@type": broken,,}`)
	if got := blocks[0].ParseError; !strings.Contains(got, "invalid JSON") {
		t.Errorf("malformed JSON: ParseError = %q, want an invalid-JSON message", got)
	}
	blocks = blocksFrom(t, `42`)
	if got := blocks[0].ParseError; !strings.Contains(got, "must be an object") {
		t.Errorf("wrong shape: ParseError = %q, want a shape message", got)
	}
}

func TestEmptyInput(t *testing.T) {
	if got := blocksFrom(t, "   \n\t "); len(got) != 0 {
		t.Errorf("got %d blocks, want 0", len(got))
	}
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func equalInt(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestGraphItemsInheritWrapperContext(t *testing.T) {
	// An unwrapped @graph entry loses the wrapper's @context unless it is carried
	// across, and would then be validated against the wrong vocabulary.
	blocks := blocksFrom(t, `{"@context":"https://example.org/v","@graph":[{"@type":"Widget"},{"@type":"Gadget"}]}`)
	if len(blocks) != 2 {
		t.Fatalf("got %d blocks, want 2", len(blocks))
	}
	for i, b := range blocks {
		if string(b.Context) != `"https://example.org/v"` {
			t.Errorf("block %d Context = %q, want the wrapper's context", i, b.Context)
		}
	}
}

func TestOwnContextBeatsInherited(t *testing.T) {
	blocks := blocksFrom(t, `{"@context":"https://example.org/v","@graph":[{"@context":"https://schema.org","@type":"Person"}]}`)
	if len(blocks) != 1 {
		t.Fatalf("got %d blocks, want 1", len(blocks))
	}
	// The block declares its own context, so nothing is inherited.
	if blocks[0].Context != nil {
		t.Errorf("Context = %q, want nil when the block declares its own", blocks[0].Context)
	}
}

func TestBlockWithoutWrapperHasNoInheritedContext(t *testing.T) {
	blocks := blocksFrom(t, `{"@context":"https://schema.org","@type":"Person"}`)
	if len(blocks) != 1 || blocks[0].Context != nil {
		t.Errorf("want one block with no inherited context, got %+v", blocks)
	}
}
