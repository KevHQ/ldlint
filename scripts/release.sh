#!/bin/bash
set -euo pipefail

VERSION="${1:?Usage: ./scripts/release.sh v0.1.1}"

# Ensure clean working tree
if [[ -n "$(git status --porcelain)" ]]; then
  echo "error: working tree is dirty" >&2
  exit 1
fi

# Ensure on master
BRANCH=$(git branch --show-current)
if [[ "$BRANCH" != "master" ]]; then
  echo "error: not on master (on $BRANCH)" >&2
  exit 1
fi

# Tag and push
git tag "$VERSION"
git push origin master --tags

# Release with goreleaser
GITHUB_TOKEN=$(gh auth token) goreleaser release --clean
