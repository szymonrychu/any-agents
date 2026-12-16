#!/bin/sh
# Runs the git check of the push gate inside the image, as the image is meant to
# run: not root, nothing writable but /tmp, no network. Needs mise run docker:build.
set -eu
image=${1:-any-agents:ci}
dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT
GOOS=linux GOARCH=amd64 go test -c -o "$dir/gitgate.test" ./internal/gitgate
chmod 755 "$dir" "$dir/gitgate.test"

in_image() {
	entrypoint=$1
	shift
	docker run --rm --platform linux/amd64 --read-only --tmpfs /tmp --network none --cap-drop ALL \
		--security-opt no-new-privileges -v "$dir:/smoke:ro" --entrypoint "$entrypoint" "$image" "$@"
}

in_image /any-agents version
in_image /bin/sh -c 'test -s /etc/ssl/certs/ca-certificates.crt || { echo "no CA certificates" >&2; exit 1; }
	if (: >/any-agents.probe) 2>/dev/null; then echo "/ can be written" >&2; exit 1; fi'
user=$(docker image inspect --format '{{.Config.User}}' "$image")
case $user in "" | 0 | 0:* | root*)
	echo "the image runs as root" >&2
	exit 1
	;;
esac
in_image /smoke/gitgate.test -test.v -test.run '^TestCheckGit$' | tee "$dir/out"
grep -q '^--- PASS: TestCheckGit ' "$dir/out"
