#!/bin/sh
# Build a second release of the same API, with linker metadata for the probe.
set -eu
dir=bin/image
test -f "$dir/Dockerfile"
arch=$(docker version --format '{{.Server.Arch}}')
CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath -ldflags "-s -w -X main.release=m27-candidate" -o "$dir/server/api" ./cmd/api
docker build --target server -t knowflow:m27-candidate "$dir"
./deploy/kind/load.sh knowflow:m27-candidate
