#!/bin/sh
# End-to-end test of the updates of Kubernetes workloads, against a cluster
# given as a kubeconfig file (k3s writes /etc/rancher/k3s/k3s.yaml).
#
#   sh tests/kube.sh /path/to/patchbreech /path/to/kubeconfig registry:port
#
# The registry is one that the cluster's nodes and this machine reach over
# plain HTTP and that this machine's Docker may push to (for k3s, list it in
# /etc/rancher/k3s/registries.yaml). Makes a namespace of its own and removes
# it. Looked for: without --kube-update nothing changes; with it, only the
# annotated deployment moves to the new digest, and one whose new version
# exits at once is set back. Needs kubectl and Docker.
set -u
PB=${1:?usage: kube.sh /path/to/patchbreech /path/to/kubeconfig registry:port}
CONFIG=${2:?the kubeconfig file}
REG=${3:?the registry, host:port}
DIR=$(mktemp -d)
NS=pbkube$$
fails=0

check() { # description, output, pattern of grep -E
	if printf '%s\n' "$2" | grep -Eq "$3"; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want it like '$3'"; fails=$((fails + 1)); fi
}
cannot() { echo "CANNOT RUN: $1"; exit 3; }
k() { kubectl --kubeconfig "$CONFIG" -n "$NS" "$@"; }
finish() {
	k delete namespace "$NS" --wait=false >/dev/null 2>&1
	docker image rm -f "$REG/$NS-good:1" "$REG/$NS-bad:1" "$REG/$NS-kept:1" >/dev/null 2>&1
	rm -rf "$DIR"
}

command -v kubectl >/dev/null || cannot "kubectl is not on this machine"
k version >/dev/null 2>&1 || cannot "the cluster does not answer with that kubeconfig file"
docker info >/dev/null 2>&1 || cannot "no Docker engine answers this account on this machine"
trap finish EXIT
k create namespace "$NS" >/dev/null || cannot "no namespace could be made"
push() { # name, version, command the image runs
	printf 'FROM busybox:latest\nRUN echo %s >/version\nCMD %s\n' "$2" "$3" | docker build -q -t "$REG/$NS-$1:1" - >/dev/null && docker push -q "$REG/$NS-$1:1" >/dev/null || cannot "no image could be built and pushed"
}
for name in good bad kept; do
	push $name v1 '["sleep","3600"]'
	k create deployment $name --image="$REG/$NS-$name:1" >/dev/null || cannot "the deployment $name was not made"
	k patch deployment $name -p '{"spec":{"progressDeadlineSeconds":60,"template":{"spec":{"terminationGracePeriodSeconds":1}}}}' >/dev/null
done
k annotate deployment good bad patchbreech.update=true >/dev/null
for name in good bad kept; do k rollout status deployment/$name --timeout=120s >/dev/null || cannot "$name did not become ready"; done
push good v2 '["sleep","3600"]'
push bad v2 '["false"]'
push kept v2 '["sleep","3600"]'

run() { "$PB" --run-once --kubeconfig "$CONFIG" --kube-namespace "$NS" --registry-plain "$REG" --health-timeout 90 "$@" 2>&1; }
image() { k get deployment "$1" -o 'jsonpath={.spec.template.spec.containers[0].image}'; }
check "three have something newer" "$(run)" 'Available=3'
check "and nothing is changed" "$(image good)" ":1\$"
out=$(run --kube-update)
check "one is updated, one fails, one is only listed" "$out" 'Failed=1 .*Updated=1 Available=1'
check "the failure says the old image is back" "$out" 'set back'
check "the good one is pinned to a digest" "$(image good)" ':1@sha256:'
k rollout status deployment/bad --timeout=120s >/dev/null 2>&1
check "the bad one runs its old version" "$(k exec deployment/bad -- cat /version)" '^v1$'
check "the one without the annotation is untouched" "$(image kept)" ":1\$"

if [ $fails -ne 0 ]; then echo "$fails check(s) failed"; exit 1; fi
echo "all checks passed"
