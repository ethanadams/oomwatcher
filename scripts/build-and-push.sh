#!/usr/bin/env bash
set -euo pipefail

REGISTRY="ghcr.io/ethanadams"
TAG="${1:-latest}"
PLATFORMS="linux/amd64,linux/arm64"

echo "Building and pushing multi-arch images with tag: ${TAG}"
echo "Platforms: ${PLATFORMS}"

# Ensure logged in to ghcr
if ! docker info 2>/dev/null | grep -q "ghcr.io"; then
    echo "Note: You may need to login first:"
    echo "  echo \$GITHUB_TOKEN | docker login ghcr.io -u USERNAME --password-stdin"
    echo ""
fi

# Create/use buildx builder
BUILDER_NAME="oomwatcher-builder"
if ! docker buildx inspect "${BUILDER_NAME}" &>/dev/null; then
    echo "==> Creating buildx builder..."
    docker buildx create --name "${BUILDER_NAME}" --use
else
    docker buildx use "${BUILDER_NAME}"
fi

# Build and push oomwatcher
echo "==> Building and pushing oomwatcher:${TAG}..."
docker buildx build \
    --platform "${PLATFORMS}" \
    --tag "${REGISTRY}/oomwatcher:${TAG}" \
    --file Dockerfile \
    --push \
    .

# Build and push dumpserver
echo "==> Building and pushing dumpserver:${TAG}..."
docker buildx build \
    --platform "${PLATFORMS}" \
    --tag "${REGISTRY}/dumpserver:${TAG}" \
    --file Dockerfile.dumpserver \
    --push \
    .

# Also tag as latest if a version tag was provided
if [[ "${TAG}" != "latest" ]]; then
    echo "==> Tagging as latest..."
    docker buildx build \
        --platform "${PLATFORMS}" \
        --tag "${REGISTRY}/oomwatcher:latest" \
        --file Dockerfile \
        --push \
        .
    docker buildx build \
        --platform "${PLATFORMS}" \
        --tag "${REGISTRY}/dumpserver:latest" \
        --file Dockerfile.dumpserver \
        --push \
        .
fi

echo ""
echo "Done! Multi-arch images pushed:"
echo "  ${REGISTRY}/oomwatcher:${TAG}"
echo "  ${REGISTRY}/dumpserver:${TAG}"
echo "Platforms: ${PLATFORMS}"
