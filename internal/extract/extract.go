// Package extract pulls JSON-LD blocks from HTML files or parses raw JSON-LD input.
package extract

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"golang.org/x/net/html"
)

const ldJSONType = "application/ld+json"

// Block represents a single JSON-LD schema extracted from a file.
type Block struct {
	Data json.RawMessage
	// Source indexes the <script> tag (HTML) or document (raw JSON) this came
	// from. Blocks unwrapped from one @graph share a Source.
	Source int
	// Context carries the wrapper's @context when this block declares none of
	// its own, so an unwrapped @graph entry keeps the vocabulary it was written
	// against.
	Context json.RawMessage
	// ParseError describes why the source block could not be read as JSON-LD.
	// When set, Data holds the raw text and the block carries no schema.
	ParseError string
}

// FromReader extracts JSON-LD blocks from an io.Reader.
// It auto-detects whether the input is HTML or raw JSON-LD.
func FromReader(r io.Reader) ([]Block, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("reading input: %w", err)
	}

	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" {
		return nil, nil
	}

	// Detect HTML vs raw JSON by first non-whitespace character
	if strings.HasPrefix(trimmed, "<") {
		return fromHTML(data), nil
	}
	return expand([]byte(trimmed), 0, nil), nil
}

// fromHTML extracts <script type="application/ld+json"> content. A block that
// fails to parse is reported alone; the rest of the document is still extracted.
func fromHTML(data []byte) []Block {
	tokenizer := html.NewTokenizer(strings.NewReader(string(data)))
	var blocks []Block
	source, current := 0, 0
	inLDJSON := false

	for {
		switch tokenizer.Next() {
		case html.ErrorToken:
			return blocks // EOF or malformed tail: keep whatever parsed cleanly

		case html.StartTagToken:
			tn, hasAttr := tokenizer.TagName()
			if string(tn) != "script" {
				continue
			}
			inLDJSON = false
			for hasAttr {
				key, val, more := tokenizer.TagAttr()
				if string(key) == "type" && isLDJSONType(string(val)) {
					inLDJSON = true
				}
				hasAttr = more
			}
			if inLDJSON {
				current = source
				source++
			}

		case html.TextToken:
			if !inLDJSON {
				continue
			}
			inLDJSON = false
			text := strings.TrimSpace(tokenizer.Token().Data)
			if text == "" {
				continue
			}
			blocks = append(blocks, expand([]byte(text), current, nil)...)

		case html.EndTagToken:
			inLDJSON = false
		}
	}
}

// isLDJSONType matches the script type attribute. MIME types are
// case-insensitive (RFC 2045) and the value may carry whitespace or parameters.
func isLDJSONType(val string) bool {
	if i := strings.IndexByte(val, ';'); i >= 0 {
		val = val[:i]
	}
	return strings.EqualFold(strings.TrimSpace(val), ldJSONType)
}

// expand turns one raw JSON-LD document into individual schema blocks,
// unwrapping @graph containers and arrays. Both the HTML and the raw JSON paths
// go through it, so the same markup validates identically from either source.
func expand(data []byte, source int, inherited json.RawMessage) []Block {
	fail := func(msg string) []Block {
		return []Block{{Data: data, Source: source, ParseError: msg}}
	}

	// Decoding into an object separates the failure modes: a syntax error means
	// this is not JSON, a type error only means it is not an object.
	var obj map[string]json.RawMessage
	err := json.Unmarshal(data, &obj)
	var syntaxErr *json.SyntaxError
	if errors.As(err, &syntaxErr) {
		// Also catches input nested past encoding/json's depth limit, which is
		// what keeps the recursion below from exhausting the stack.
		return fail(fmt.Sprintf("invalid JSON: %s (at byte %d)", syntaxErr.Error(), syntaxErr.Offset))
	}

	if err == nil {
		own := obj["@context"]
		context := own
		if len(context) == 0 {
			context = inherited
		}
		schema := func() []Block {
			b := Block{Data: data, Source: source}
			if len(own) == 0 {
				b.Context = inherited
			}
			return []Block{b}
		}

		graphRaw, ok := obj["@graph"]
		if !ok {
			return schema()
		}
		var items []json.RawMessage
		if err := json.Unmarshal(graphRaw, &items); err != nil {
			return schema() // @graph present but not an array: validate as-is
		}
		return expandAll(items, source, context)
	}

	var arr []json.RawMessage
	if json.Unmarshal(data, &arr) == nil {
		return expandAll(arr, source, inherited)
	}

	return fail("JSON-LD must be an object, an array, or an @graph wrapper")
}

func expandAll(items []json.RawMessage, source int, inherited json.RawMessage) []Block {
	var blocks []Block
	for _, item := range items {
		blocks = append(blocks, expand(item, source, inherited)...)
	}
	return blocks
}
