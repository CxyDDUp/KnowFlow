#!/bin/bash
# macOS arm64 GitHub runner, all data lives in temporary directories.
set -euo pipefail
test "$(uname -m)" = arm64
export HOMEBREW_NO_AUTO_UPDATE=1
brew install mysql@8.4 redis kafka k6
echo "MYSQL_BIN=$(brew --prefix mysql@8.4)/bin" >> "$GITHUB_ENV"
echo "$(brew --prefix kafka)/libexec/bin" >> "$GITHUB_PATH"
echo "$(brew --prefix openjdk)/bin" >> "$GITHUB_PATH"
mkdir -p bin/elastic bin/connect38 bin/minio-src
echo "$PWD/bin" >> "$GITHUB_PATH"
curl -fsSL --retry 3 https://codeload.github.com/minio/minio/tar.gz/refs/tags/RELEASE.2025-10-15T17-29-55Z -o bin/minio-src.tgz
echo 'be6d0bd3696c3a13a35f02d3a0280b64319c67918b4501c5c3d87f96d000085c  bin/minio-src.tgz' | shasum -a 256 -c -
tar -xzf bin/minio-src.tgz -C bin/minio-src --strip-components 1
(cd bin/minio-src && go build -trimpath -o ../minio .)
curl -fsSL --retry 3 https://repo.maven.apache.org/maven2/io/debezium/debezium-connector-mysql/3.8.0.Final/debezium-connector-mysql-3.8.0.Final-plugin.tar.gz -o bin/mysql-cdc.tar.gz
echo '0ab07ee41046a84dc5afd5f9741aedb1247f0f9eb0fd64b858ca7f4c7166c034  bin/mysql-cdc.tar.gz' | shasum -a 256 -c -
tar -xzf bin/mysql-cdc.tar.gz -C bin/connect38
curl -fsSL --retry 3 https://artifacts.elastic.co/downloads/elasticsearch/elasticsearch-8.19.3-darwin-aarch64.tar.gz -o bin/search.tar.gz
echo '1e7e55a00abdc806ff66a1c802d6a07dc35f757a5d9758fac2d220b35a51044aa16f68ec39c4b8ef2028f266148ec31c4ac79d00cce75cfd90cf55ecd628c63c  bin/search.tar.gz' | shasum -a 512 -c -
tar -xzf bin/search.tar.gz -C bin/elastic
