#!/bin/sh
# The historical binary images may be unavailable. Build the original release.
set -eu
mkdir -p bin/minio-src bin/minio-image
tag=RELEASE.2025-10-15T17-29-55Z
file=bin/minio-src.tgz
if [ ! -f "$file" ]; then
  curl -fLSs --retry 3 "https://codeload.github.com/minio/minio/tar.gz/refs/tags/$tag" -o "$file"
fi
echo "be6d0bd3696c3a13a35f02d3a0280b64319c67918b4501c5c3d87f96d000085c  $file" | shasum -a 256 -c -
tar -xzf "$file" -C bin/minio-src --strip-components 1
arch=$(docker version --format '{{.Server.Arch}}')
(cd bin/minio-src && CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -p 3 -trimpath -ldflags "-s -w -X github.com/minio/minio/cmd.Version=2025-10-15T17:29:55Z -X github.com/minio/minio/cmd.ReleaseTag=$tag" -o ../minio-image/minio .)
cp bin/minio-src/LICENSE bin/minio-image/LICENSE
cat > bin/minio-image/Dockerfile <<'IMAGE'
FROM scratch
COPY minio /minio
COPY LICENSE /LICENSE
COPY --chown=10001:10001 data/ /data/
USER 10001:10001
ENV HOME=/data
ENTRYPOINT ["/minio"]
IMAGE
mkdir -p bin/minio-image/data
touch bin/minio-image/data/.keep
docker build -t knowflow-minio:20251015 bin/minio-image
