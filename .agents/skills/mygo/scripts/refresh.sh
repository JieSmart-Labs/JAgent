#!/bin/sh
# Re-download the upstream MyGo docs (github.com/egoist/mygo/docs) into
# references/. This replaces references/ wholesale, so pages deleted
# upstream disappear here too.
set -eu

skill_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
tmp=$(mktemp -d "${TMPDIR:-/tmp}/mygo-docs.XXXXXX")
trap 'rm -rf "$tmp"' EXIT

curl -fsSL https://codeload.github.com/egoist/mygo/tar.gz/refs/heads/main -o "$tmp/mygo.tar.gz"
mkdir "$tmp/src"
tar -xzf "$tmp/mygo.tar.gz" -C "$tmp/src" --strip-components=1 --include='mygo-main/docs/*'

rm -rf "$skill_dir/references"
mkdir -p "$skill_dir/references"
cp -R "$tmp/src/docs/." "$skill_dir/references/"

count=$(find "$skill_dir/references" -type f | wc -l | tr -d ' ')
echo "refreshed $count docs in $skill_dir/references"
