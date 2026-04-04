#!/bin/bash
set -euo pipefail

VERSION="v0.1.1"

gh release create "$VERSION" --title "$VERSION" --notes "$(cat <<'EOF'
Initial release of ldlint -- a CLI for validating JSON-LD against the full schema.org vocabulary.

- Validates HTML, JSON files, or stdin
- Detects invalid properties, unknown types, and misuse
- Supports inheritance and nested schemas
- Fast, offline with cached vocabulary
- JSON output for CI
- explain command for schema inspection
EOF
)"
