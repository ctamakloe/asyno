#!/bin/sh
# Builds a universal (arm64 + x86_64) macOS acyno binary into dist/.
#
#   scripts/build-release.sh 0.1.0
#   CODESIGN_IDENTITY="Developer ID Application: …" scripts/build-release.sh 0.1.0
#
# Needs only the Go toolchain and Apple's command-line tools (clang, lipo, codesign).
# Both architectures are built on one Mac: cgo cross-compiles with `clang -arch`.
set -eu

version=${1:?usage: build-release.sh <version>}
identity=${CODESIGN_IDENTITY:--} # "-" = ad-hoc signature
out=dist
mkdir -p "$out"

build() {
	CGO_ENABLED=1 GOOS=darwin GOARCH=$1 CC="clang -arch $2" \
		go build -trimpath -ldflags "-s -w -X main.version=$version" \
		-o "$out/acyno-$1" ./cmd/acyno
}
build arm64 arm64
build amd64 x86_64

lipo -create -output "$out/acyno" "$out/acyno-arm64" "$out/acyno-amd64"
rm "$out/acyno-arm64" "$out/acyno-amd64"

# The linker signs arm64 automatically but not x86_64, and lipo's output carries no
# valid signature for the whole file, so sign explicitly. Apple Silicon refuses to run
# unsigned code.
if [ "$identity" = "-" ]; then
	codesign --force --sign - "$out/acyno"
else
	codesign --force --options runtime --timestamp --sign "$identity" "$out/acyno"
fi
codesign --verify "$out/acyno"

tar -C "$out" -czf "$out/acyno-$version-darwin-universal.tar.gz" acyno
lipo -info "$out/acyno"
shasum -a 256 "$out/acyno-$version-darwin-universal.tar.gz"
