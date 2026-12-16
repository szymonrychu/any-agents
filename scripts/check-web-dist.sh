#!/bin/sh
# Fails when internal/webui/dist does not hold the built web app: the binary would serve the placeholder.
set -eu
dir=${1:-internal/webui/dist}
index=$dir/index.html
[ -f "$index" ] || { echo "$index missing: run mise run web:build" >&2; exit 1; }
grep -q 'not built into this binary' "$index" && { echo "$index is the placeholder" >&2; exit 1; }
src=$(sed -n 's/.*<script[^>]*type="module"[^>]*src="\/\{0,1\}\([^"]*\)".*/\1/p' "$index" | head -n 1)
[ -n "$src" ] && [ -s "$dir/$src" ] || { echo "$index names no entry script that exists in $dir" >&2; exit 1; }
