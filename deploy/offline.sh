#!/bin/sh
# Uses the local Go module and npm caches, no private files in build context.
set -eu
dir=bin/image
mkdir -p "$dir"/server
arch=$(docker version --format '{{.Server.Arch}}')
CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath -o "$dir"/server/ ./cmd/...
(cd web && npm run build)
mkdir -p "$dir"/site
cp -R web/dist/. "$dir"/site/
cp deploy/nginx.conf "$dir"/nginx.conf
cat > "$dir"/Dockerfile <<'IMAGE'
FROM golang:1.27.3-alpine AS certs
FROM scratch AS server
COPY --from=certs /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY server/ /app/
WORKDIR /app
USER 10001:10001
EXPOSE 8080
CMD ["/app/api"]
FROM nginx:alpine AS web
COPY site/ /srv
COPY nginx.conf /etc/nginx/nginx.conf
USER 101:101
EXPOSE 8443
ENTRYPOINT ["nginx","-g","daemon off;"]
IMAGE
docker build --network=none -t knowflow:${KF_TAG:-m27} --target server "$dir"
docker build --network=none -t knowflow-web:${KF_TAG:-m27} --target web "$dir"
