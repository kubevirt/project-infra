#!/bin/bash

set -x
set -euo pipefail

function usage {
    cat <<EOF
usage: $0 <kubevirt-builder-dockerfile> <Containerfile/Dockerfile ...>

    Bump the go version (GIMME_GO_VERSION) of golang based container
    images to the version used by the KubeVirt builder image

EOF
}


if [ ! "$#" -ge 2 ]; then
    usage
    exit 1
fi

BUILDER_DOCKERFILE=$1
shift

if [ ! -f "$BUILDER_DOCKERFILE" ]; then
    echo "KubeVirt builder Dockerfile not found at $BUILDER_DOCKERFILE" >&2
    exit 1
fi

for BUILD_FILE in "$@"; do
    if [ ! -f "$BUILD_FILE" ];  then
        echo "Containerfile not found at $BUILD_FILE" >&2
        exit 1
    fi
    if ! grep -q 'GIMME_GO_VERSION=' "$BUILD_FILE"; then
        echo "No GIMME_GO_VERSION assignment found in $BUILD_FILE" >&2
        exit 1
    fi
done

# Get the go version used by the KubeVirt builder image. Extract the complete
# value up to the first whitespace so unexpected suffixes (e.g. prerelease
# markers) are rejected below instead of being truncated to a numeric prefix.
# sed (unlike grep) succeeds with an empty result when there is no match, so
# the missing-version diagnostic below is reached instead of errexit.

GIMME_GO_VERSION=$(sed -n 's/^ENV GIMME_GO_VERSION=\([^[:space:]]*\).*$/\1/p' "$BUILDER_DOCKERFILE" | head -1)

if [ -z "$GIMME_GO_VERSION" ]; then
    echo "Could not determine GIMME_GO_VERSION from $BUILDER_DOCKERFILE" >&2
    exit 1
fi

if ! [[ "$GIMME_GO_VERSION" =~ ^[0-9]+(\.[0-9]+)*$ ]]; then
    echo "Unexpected GIMME_GO_VERSION '$GIMME_GO_VERSION' in $BUILDER_DOCKERFILE" >&2
    exit 1
fi

# Replace the complete target value, quoted or not, so a quoted value cannot
# be mangled into a partial update. The version is validated above, so no
# sed metacharacters can leak into the replacement.

sed -i -E "s/GIMME_GO_VERSION=(\"[^\"]*\"|'[^']*'|[^[:space:]]*)/GIMME_GO_VERSION=$GIMME_GO_VERSION/" "$@"
