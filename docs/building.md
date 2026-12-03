# Building and distribution

Asyno is a single self-contained executable. It uses only frameworks that ship with
macOS (IOKit, CoreFoundation, Security): no hidapi, libusb, Node or other runtime.

## Building from source

Needs Go 1.24+ and the Xcode Command Line Tools. From a checkout of this repository,
`scripts/install.sh` checks both, builds, and installs to `/usr/local/bin` (set
`PREFIX="$HOME/.local"` to install to `~/.local/bin` without `sudo`). By hand:

```sh
go build -o asyno ./cmd/asyno
sudo install -m 0755 asyno /usr/local/bin/asyno
```

A local build reports its version as `dev`; only the release script below stamps one.

## Release builds

```sh
scripts/build-release.sh 0.1.0
```

builds `dist/asyno`, a universal (arm64 + x86_64) binary, a tarball, and the
tarball's SHA-256 in a `.sha256` file. Both architectures are built on one Mac: cgo
cross-compiles through `clang -arch`, so no Intel machine is needed. `dist/` is
gitignored, so anything in it is a local build and may be stale; rerun the script
rather than installing an old one. A tarball is a compressed archive, not the program:
unpack it first, then install the `asyno` file inside:

```sh
tar -xzf asyno-<version>-darwin-universal.tar.gz
sudo install -m 0755 asyno /usr/local/bin/asyno
```

**Signing.** The linker signs only the arm64 slice, so the script signs the universal
binary explicitly (ad-hoc by default; set `CODESIGN_IDENTITY` for a Developer ID with
the hardened runtime). Files downloaded with a browser are quarantined and need a
Developer ID signature plus notarization (`xcrun notarytool submit` on the zipped
binary; a bare executable can't be stapled). Homebrew formulas that build from source,
or install a tarball fetched by `brew`, are not quarantined.

## Publishing a release

`.github/workflows/release.yml` publishes releases. Push a version tag:

```sh
git tag v0.1.0
git push origin v0.1.0
```

On a GitHub macOS runner it runs the tests, then `scripts/build-release.sh 0.1.0`, and
creates the GitHub release `v0.1.0` with the tarball and its `.sha256` attached. The
binary is ad-hoc signed.

The one-line installer in the README (`scripts/install.sh` piped from `curl`) resolves
`releases/latest`, downloads that tarball, checks the checksum and installs it. Files
fetched by `curl` aren't quarantined, so the ad-hoc signature is enough; a browser
download needs `xattr -d com.apple.quarantine asyno` until releases are signed with a
Developer ID and notarized. `ASYNO_VERSION=0.1.0` pins a release. For the installer and
`releases/latest` to work for other people, the repository must be public.

## Homebrew (planned, not available)

A tap with a source-building formula needs no signing account:

```ruby
class Asyno < Formula
  desc "Configure programmable USB buttons"
  url "<source tarball URL>"
  sha256 "<sha256>"
  depends_on "go" => :build
  depends_on :macos

  def install
    system "go", "build", *std_go_args(ldflags: "-s -w -X main.version=#{version}"), "./cmd/asyno"
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/asyno version")
  end
end
```

Prebuilt bottles, or the release tarball above, can follow once hosting and signing are
settled.

## Support status

The arm64 slice is tested with real hardware. The x86_64 slice is built and signed but
has never been run on an Intel Mac, so Intel is "build available, not yet verified"
(see [Platform support](hardware.md#platform-support)) until someone does.
