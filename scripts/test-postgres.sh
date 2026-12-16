#!/bin/sh
# Run the tests that need a real Postgres: every package whose tests import
# internal/store/storetest, found from the import graph. Fails when it finds no
# package, and when no test ran. storetest uses ANY_AGENTS_TEST_POSTGRES_URL
# when set, else the Postgres of the mise tool.
set -eu
cd "$(dirname "$0")/.."

module=$(go list -m)
pkgs=$(go list -f '{{.ImportPath}} {{join .TestImports " "}} {{join .XTestImports " "}}' ./... |
	awk -v dep="$module/internal/store/storetest" '{ for (i = 2; i <= NF; i++) if ($i == dep) { print $1; break } }')
if [ -z "$pkgs" ]; then
	echo "test:postgres: no package imports internal/store/storetest" >&2
	exit 1
fi

out=$(mktemp)
trap 'rm -f "$out"' EXIT
# -p 1: the packages share one server
# shellcheck disable=SC2086
status=0
go test -p 1 -count=1 -v $pkgs >"$out" 2>&1 || status=$?
cat "$out"
if [ "$status" -ne 0 ]; then
	echo "test:postgres: tests failed" >&2
	exit 1
fi
ran=$(grep -c '^--- PASS' "$out" || true)
if [ "$ran" -eq 0 ]; then
	echo "test:postgres: no test ran" >&2
	exit 1
fi
echo "test:postgres: $ran tests passed in: $(echo $pkgs | tr '\n' ' ')"
