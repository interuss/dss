#!/usr/bin/env bash

# Checks that the container images used by the Tanka configuration are the same
# as the ones used by the Helm chart.

set -eo pipefail

OS=$(uname)
if [[ "$OS" == "Darwin" ]]; then
	BASEDIR="$(dirname "$0")"
else
	BASEDIR=$(readlink -e "$(dirname "$0")")
fi
cd "${BASEDIR}/../.." || exit 1

CHART="deploy/services/helm-charts/dss"
TANKA="deploy/services/tanka"
YQ_IMAGE="${YQ_IMAGE:-mikefarah/yq:4.54.3}"

status=0

check() {
	local expected repo refs
	expected=$(docker run --rm -v "$(pwd):/workspace" -w /workspace "${YQ_IMAGE}" \
		".$2.repository + \":\" + .$2.tag" "$1")
	repo="${expected%%:*}"
	refs=$(grep -rhoE "image: *['\"]${repo}:[^'\"]+" "${TANKA}" | sed -E "s/^image: *['\"]//" | sort -u)
	if [[ -z "${refs}" ]]; then
		echo "ERROR: ${repo} (${expected} in ${1}) is not used in ${TANKA}"
		status=1
		return
	fi
	while read -r ref; do
		if [[ "${ref}" == "${expected}" || ( "${expected}" != *@* && "${ref}" == "${expected}@"* ) ]]; then
			echo "OK: ${ref}"
		else
			echo "ERROR: ${ref} in ${TANKA} does not match ${expected} in ${1}"
			status=1
		fi
	done <<< "${refs}"
}

check "${CHART}/values.yaml" waitForHttp.image
check "${CHART}/values.yaml" yugabyteProxy.image
check "${CHART}/values.yaml" yugabyte.Image
check "${CHART}/values.yaml" grafana.image
check "${CHART}/values.example.yaml" cockroachdb.image

exit "${status}"
