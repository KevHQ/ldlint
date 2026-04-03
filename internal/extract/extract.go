// Package extract pulls JSON-LD blocks from HTML files or parses raw JSON-LD input.
package extract

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"golang.org/x/net/html"
)

// Block represents a single JSON-LD block extracted from a file.
type Block struct {
	Data json.RawMessage
	// Index is the 0-based index of this block within the file.
	Index int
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
		return fromHTML(data)
	}
	return fromRawJSON([]byte(trimmed))
}

// fromHTML uses an HTML tokenizer to extract <script type="application/ld+json"> content.
func fromHTML(data []byte) ([]Block, error) {
	tokenizer := html.NewTokenizer(strings.NewReader(string(data)))
	var blocks []Block
	idx := 0
	inLDJSON := false

	for {
		tt := tokenizer.Next()
		switch tt {
		case html.ErrorToken:
			err := tokenizer.Err()
			if err == io.EOF {
				return blocks, nil
			}
			return blocks, nil // partial parse is OK

		case html.StartTagToken:
			tn, hasAttr := tokenizer.TagName()
			if string(tn) == "script" && hasAttr {
				isLDJSON := false
				for {
					key, val, more := tokenizer.TagAttr()
					if string(key) == "type" && string(val) == "application/ld+json" {
						isLDJSON = true
					}
					if !more {
						break
					}
				}
				inLDJSON = isLDJSON
			}

		case html.TextToken:
			if inLDJSON {
				text := strings.TrimSpace(tokenizer.Token().Data)
				if text != "" {
					if !json.Valid([]byte(text)) {
						return nil, fmt.Errorf("JSON-LD block %d: invalid JSON", idx)
					}
					blocks = append(blocks, Block{
						Data:  json.RawMessage(text),
						Index: idx,
					})
					idx++
				}
				inLDJSON = false
			}

		case html.EndTagToken:
			inLDJSON = false
		}
	}
}

// fromRawJSON parses raw JSON-LD input. Supports:
// - Single object: {"@type": "Thing", ...}
// - Array: [{"@type": "Thing"}, {"@type": "Person"}]
// - @graph wrapper: {"@context": "...", "@graph": [...]}
func fromRawJSON(data []byte) ([]Block, error) {
	if !json.Valid(data) {
		return nil, fmt.Errorf("invalid JSON")
	}

	// Try as single object first
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(data, &obj); err == nil {
		// Check for @graph
		if graphRaw, ok := obj["@graph"]; ok {
			var graphItems []json.RawMessage
			if err := json.Unmarshal(graphRaw, &graphItems); err == nil {
				var blocks []Block
				for i, item := range graphItems {
					blocks = append(blocks, Block{Data: item, Index: i})
				}
				return blocks, nil
			}
		}
		// Single object
		return []Block{{Data: data, Index: 0}}, nil
	}

	// Try as array
	var arr []json.RawMessage
	if err := json.Unmarshal(data, &arr); err == nil {
		var blocks []Block
		for i, item := range arr {
			blocks = append(blocks, Block{Data: item, Index: i})
		}
		return blocks, nil
	}

	return nil, fmt.Errorf("JSON-LD input is not an object, array, or @graph wrapper")
}
