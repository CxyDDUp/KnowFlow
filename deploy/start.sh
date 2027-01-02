#!/bin/sh
set -eu
group=${1:-base}
./deploy/init.sh
case "$group" in media|full) docker image inspect knowflow-minio:20251015 >/dev/null 2>&1 || ./deploy/minio.sh ;; esac
# Several services share one server tag. Publish it to the local daemon once.
./deploy/stack.sh "$group" build api web
./deploy/stack.sh "$group" up -d --no-build
case "$group" in
  events|search|full) python3 deploy/connect/configure.py "$group" ;;
esac
