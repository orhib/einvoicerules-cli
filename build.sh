#!/bin/sh
# Builds all downloads into dist/. Usage: ./build.sh v1.0.0
set -eu
rm -rf dist && mkdir dist
for target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64; do
  os=${target%/*} arch=${target#*/} ext=
  [ "$os" = windows ] && ext=.exe
  CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -ldflags "-s -w -X main.version=${1#v}" -o "dist/eir-$os-$arch$ext" ./cmd/eir
done
cd dist && sha256sum eir-* > checksums.txt
