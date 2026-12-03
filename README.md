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

Paste this into Terminal:

```
curl -fsSL https://raw.githubusercontent.com/ctamakloe/asyno/main/scripts/install.sh | sh
```

It downloads the latest release, checks it against its published checksum, and installs it to `/usr/local/bin/asyno`, asking for your password if needed. To install to `~/.local/bin` without `sudo`, end the command with `| PREFIX="$HOME/.local" sh` instead.

Check it worked with `asyno version`. The command is `asyno`; older builds were called `acyno`.

Downloading the file from the Releases page in a browser also works, but macOS will block it until you remove the quarantine flag: `xattr -d com.apple.quarantine asyno`. The command above avoids this.

### Build from source

You need Go 1.24+ (`brew install go`) and the Xcode Command Line Tools (`xcode-select --install`).

```
git clone https://github.com/ctamakloe/asyno.git
cd asyno
scripts/install.sh
```

Run from a checkout, the same script builds Asyno instead of downloading it. By hand:

```
go build -o asyno ./cmd/asyno
sudo install -m 0755 asyno /usr/local/bin/asyno
```

See [Building and distribution](docs/building.md) for release builds.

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
