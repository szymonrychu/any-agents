#!/bin/sh
# Download the API server of the envtest tests once, before the packages run in parallel and each
# fetch it on its own. The version is the one kubetest looks up. Tries three times.
set -eu
cd "$(dirname "$0")/.."

version=$(sed -n 's/^const k8sVersion = "\(.*\)"$/\1/p' internal/kube/kubetest/kubetest.go)
if [ -z "$version" ]; then
	echo "test:assets: no k8sVersion in internal/kube/kubetest/kubetest.go" >&2
	exit 1
fi
for try in 1 2 3; do
	if setup-envtest use -p path "$version"; then
		exit 0
	fi
	[ "$try" -lt 3 ] && sleep 5
done
echo "test:assets: setup-envtest could not fetch Kubernetes $version" >&2
exit 1
