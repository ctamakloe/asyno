# Asyno

Pronounced ah-SIGH-no.

Configure programmable USB buttons on your Mac. No manufacturer software required.

Assign a keyboard key to your button using a simple command or a browser-based workspace. The button remembers its assignment, so Asyno doesn't need to keep running.

Perfect for push-to-talk dictation, shortcuts and other one-button workflows.

## Getting started

Asyno currently supports CH552-based USB buttons with device ID `5131:2019`.

[See the tested button on Amazon](https://www.amazon.co.uk/dp/B0FY3CHDKQ).

macOS: Apple Silicon tested. Intel build available but not yet verified. Linux and Windows are not currently supported.

## Install

No release has been published yet, so build Asyno from source. You need Go 1.24+ and the Xcode Command Line Tools. From a checkout of this repository:

```
go build -o asyno ./cmd/asyno
sudo install -m 0755 asyno /usr/local/bin/asyno
```

## Use Asyno

Bind your button to a key:

```
asyno bind F13
```

Or open the browser workspace:

```
asyno open
```

Other useful commands:

```
asyno devices    # Find connected buttons
asyno status     # Check your button
asyno keys       # See available keys
```

Your button keeps its assignment even after you unplug it.

## Documentation

For supported keys, troubleshooting, building from source, development and technical details, see [Documentation](docs/README.md).

## Licence

See [LICENSE](LICENSE).
