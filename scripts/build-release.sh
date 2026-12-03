#!/bin/sh
# Builds a universal (arm64 + x86_64) macOS asyno binary into dist/.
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
		-o "$out/asyno-$1" ./cmd/asyno
}
build arm64 arm64
build amd64 x86_64

lipo -create -output "$out/asyno" "$out/asyno-arm64" "$out/asyno-amd64"
rm "$out/asyno-arm64" "$out/asyno-amd64"

# The linker signs arm64 automatically but not x86_64, and lipo's output carries no
# valid signature for the whole file, so sign explicitly. Apple Silicon refuses to run
# unsigned code.
if [ "$identity" = "-" ]; then
	codesign --force --sign - "$out/asyno"
else
	codesign --force --options runtime --timestamp --sign "$identity" "$out/asyno"
fi
codesign --verify "$out/asyno"

tar -C "$out" -czf "$out/asyno-$version-darwin-universal.tar.gz" asyno
lipo -info "$out/asyno"
tarball="asyno-$version-darwin-universal.tar.gz"
(cd "$out" && shasum -a 256 "$tarball" | tee "$tarball.sha256")
