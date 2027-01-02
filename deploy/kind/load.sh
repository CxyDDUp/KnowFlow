#!/bin/bash
# Import the Docker host architecture only. A cached manifest list can
# include platforms whose layers have never been pulled.
set -euo pipefail
platform=linux/$(docker version --format '{{.Server.Arch}}')
for image in "$@"; do
  docker image save --platform "$platform" "$image" |
    docker exec -i knowflow-control-plane ctr -n k8s.io images import --platform "$platform" -
done
