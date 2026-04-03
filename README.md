# ldlint

A fast CLI tool that validates JSON-LD structured data against the [schema.org](https://schema.org) vocabulary.

Extracts JSON-LD from HTML files, checks every property against the schema.org type hierarchy (including inherited properties), and reports invalid properties with hints about where they actually belong.

## Install

```bash
go install github.com/kevhq/ldlint/cmd/ldlint@latest
```

## Usage

```bash
# Validate HTML files in a directory (recursive)
ldlint dist/

# Validate specific files
ldlint index.html schema.json

# Pipe raw JSON-LD from stdin
echo '{"@type":"TouristTrip","guide":{}}' | ldlint -

# JSON output for CI
ldlint --format json dist/

# Refresh cached vocabulary
ldlint --refresh dist/
```

## Output

```
dist/en/tours/monte-alban/index.html
  TouristTrip
    PROPERTY  "guide" is not a valid property on TouristTrip
              ancestors: Trip > Intangible > Thing
              valid on: CreativeWork, Event, ...
  LocalBusiness        OK (18 properties)
  WebSite              OK (5 properties)

1 file(s), 3 schema(s), 1 error(s)
```

## Error Categories

- **PROPERTY** -- known type, invalid property (with "valid on" hint)
- **TYPE** -- unknown schema.org type
- **PARSE** -- invalid JSON in a JSON-LD block
- **EXTRACT** -- HTML extraction failed

## How It Works

1. Fetches the [schema.org vocabulary](https://schema.org/version/latest/schemaorg-current-https.jsonld) and caches it locally (~7 day TTL)
2. Builds a type hierarchy from `rdfs:subClassOf` and property domains from `schema:domainIncludes`
3. Extracts JSON-LD blocks from HTML using an HTML parser (not regex)
4. Validates each property against the type and all its ancestors

## Flags

| Flag | Description |
|------|-------------|
| `--format text\|json` | Output format (default: text) |
| `--quiet` | Only show schemas with errors |
| `--no-color` | Disable colored output |
| `--refresh` | Force refresh of cached vocabulary |

## Supported Input

- HTML files (extracts `<script type="application/ld+json">` blocks)
- Raw JSON-LD files (`.json`, `.jsonld`)
- Stdin (`-`)
- `@type` as string or array of strings
- Single objects, arrays, or `@graph` wrappers
