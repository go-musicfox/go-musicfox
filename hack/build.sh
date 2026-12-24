#!/usr/bin/env bash

set -o nounset
set -o pipefail
set -x

export GO111MODULE=auto

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "${ROOT}" || exit 1

ACTION=${1:-build}
GOBINARY=${GOBINARY:-go}
BUILD_GOOS=${GOOS:-$(${GOBINARY} env GOOS)}
BUILD_GOARCH=${GOARCH:-$(${GOBINARY} env GOARCH)}
LDFLAGS=${LDFLAGS:-""}
INJECT_PACKAGE=${INJECT_PACKAGE:-"github.com/go-musicfox/go-musicfox/internal/types"}
LASTFM_KEY=${LASTFM_KEY:-""}
LASTFM_SECRET=${LASTFM_SECRET:-""}
BUILD_TARGET=${BUILD_TARGET:-""}
BUILD_TAGS=${BUILD_TAGS:-""}

if [[ "${ACTION}" = "build" ]]; then
	mkdir -p "${ROOT}/bin"
	BUILD_OUTPUT="${ROOT}/bin/musicfox"
	# Build to a temporary file and rename atomically. Overwriting a running
	# executable in place poisons its code signature on macOS, so subsequent
	# launches of that path are killed with SIGKILL (Code Signature Invalid).
	BUILD_TARGET="-o ${BUILD_OUTPUT}.tmp.$$"
	trap 'rm -f "${BUILD_OUTPUT}.tmp.$$"' EXIT
fi

VERSION_INFO=$(mktemp)
"${ROOT}"/hack/version.sh >"${VERSION_INFO}"

while read -r line; do
	read -r KEY VALUE < <(echo "$line")
	LDFLAGS=${LDFLAGS}" -X ${INJECT_PACKAGE}.${KEY}=${VALUE}"
done <"${VERSION_INFO}"

LDFLAGS=${LDFLAGS}" -X ${INJECT_PACKAGE}.LastfmKey=${LASTFM_KEY}"
LDFLAGS=${LDFLAGS}" -X ${INJECT_PACKAGE}.LastfmSecret=${LASTFM_SECRET}"
LDFLAGS=${LDFLAGS}" -X ${INJECT_PACKAGE}.BuildTags=${BUILD_TAGS}"

	CGO_ENABLED=1 GOOS=${BUILD_GOOS} GOARCH=${BUILD_GOARCH} ${GOBINARY} "${ACTION}" \
	-tags "${BUILD_TAGS}" \
	-ldflags "${LDFLAGS}" ${BUILD_TARGET} \
	./cmd
BUILD_STATUS=$?
if [[ ${BUILD_STATUS} -ne 0 ]]; then
	exit ${BUILD_STATUS}
fi

if [[ "${ACTION}" = "build" ]]; then
	mv -f "${BUILD_OUTPUT}.tmp.$$" "${BUILD_OUTPUT}"
fi
