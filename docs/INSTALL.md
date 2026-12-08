# Installing Relay

This page covers the prebuilt Relay **0.4** release (version **0.4.8**) for Linux and Windows, plus building from source.

- Release page: <https://github.com/badlinuxuser/relay/releases/tag/v0.4>
- Supported systems: Linux `amd64` / `arm64`, Windows `amd64`
- Relay is a single binary. It has no runtime dependencies and stores its data in the user's home directory.

## Release archives

| Platform | Asset |
|---|---|
| Linux x86-64 | `relay-0.4.8-linux-amd64.tar.gz` |
| Linux ARM64 | `relay-0.4.8-linux-arm64.tar.gz` |
| Windows x86-64 | `relay-0.4.8-windows-amd64.zip` |
| Checksums | `checksums.txt` |
| Standalone installers | `relay-install.sh`, `relay-install.ps1` |

Every archive contains the binary, the matching install script, `README.md`, `CHANGELOG.md`, `LICENSE`, `SECURITY.md` and the `docs/` folder.

## Linux

### One command

The installer downloads the right archive for your CPU, verifies it against `checksums.txt` and installs `relay` into `~/.local/bin`.

```sh
curl -fsSL https://github.com/badlinuxuser/relay/releases/download/v0.4/relay-install.sh | bash
```

Options:

```sh
# Install a specific tag
curl -fsSL https://github.com/badlinuxuser/relay/releases/download/v0.4/relay-install.sh | bash -s -- --version v0.4

# Install into another directory
curl -fsSL https://github.com/badlinuxuser/relay/releases/download/v0.4/relay-install.sh | bash -s -- --dir /usr/local/bin

# Do not edit shell startup files
curl -fsSL https://github.com/badlinuxuser/relay/releases/download/v0.4/relay-install.sh | bash -s -- --no-path
```

### From the archive

Download `relay-0.4.8-linux-amd64.tar.gz` (or `arm64`) from the release page, then:

```sh
tar -xzf relay-0.4.8-linux-amd64.tar.gz
cd relay-0.4.8-linux-amd64
./install.sh
```

`install.sh` accepts the same options:

```sh
./install.sh --help
./install.sh --dir "$HOME/.local/bin"
./install.sh --version v0.4 --no-path
```

After installation, open a new terminal and check:

```sh
relay version
```

### Manual install

If you only want the binary:

```sh
tar -xzf relay-0.4.8-linux-amd64.tar.gz
install -m 0755 relay-0.4.8-linux-amd64/relay ~/.local/bin/relay
export PATH="$HOME/.local/bin:$PATH"
relay version
```

### Upgrade

Run the installer again. It replaces the binary and keeps your configuration, keys, sessions and extensions.

```sh
curl -fsSL https://github.com/badlinuxuser/relay/releases/download/v0.4/relay-install.sh | bash
```

### Remove

```sh
relay uninstall
```

This removes the binary and the `PATH` entry. Configuration and keys are kept; the data directory is printed by `relay config`.

## Windows

### PowerShell one command

Open PowerShell and run:

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -Command "irm https://github.com/badlinuxuser/relay/releases/download/v0.4/relay-install.ps1 | iex"
```

The installer downloads the Windows archive, verifies it against `checksums.txt`, installs `relay.exe` into `%LOCALAPPDATA%\Programs\relay` and adds that directory to your **user** `PATH`.

### From the archive

1. Download `relay-0.4.8-windows-amd64.zip` from the release page.
2. Extract it.
3. Run `install.bat` (double-click or from Command Prompt), or in PowerShell:

```powershell
.\install.ps1
```

`install.ps1` options:

```powershell
.\install.ps1 -Version v0.4
.\install.ps1 -InstallDir "C:\Tools\relay"
.\install.ps1 -NoPath
```

Open a **new** terminal afterwards and check:

```powershell
relay version
```

### Manual install

Extract the archive, copy `relay.exe` somewhere on your `PATH` (for example `%LOCALAPPDATA%\Programs\relay`) and add that folder to the user `PATH` in the Windows environment settings.

### Upgrade

Run `install.bat` or the PowerShell one-liner again. Your configuration and keys are preserved.

Close any running Relay window before upgrading so that Windows can replace `relay.exe`.

### Remove

```powershell
relay uninstall
```

This removes `relay.exe` and the `PATH` entry. Configuration and keys are kept; the data directory is printed by `relay config`.

## Verify the download

`checksums.txt` contains SHA-256 sums for every archive and installer.

Linux:

```sh
sha256sum -c checksums.txt --ignore-missing
```

Windows PowerShell:

```powershell
Get-FileHash .\relay-0.4.8-windows-amd64.zip -Algorithm SHA256
# Compare the result with the matching line in checksums.txt
```

## Where Relay keeps its data

| Platform | Directory |
|---|---|
| Linux | `~/.config/relay/` |
| Windows | `%AppData%\relay\` |

The directory contains `config.toml`, `keys.json`, `auth/`, `sessions/`, `usage.json` and `token`. Run `relay config` to print the exact path on your machine.

## Build from source

You need Go 1.24.2 or newer.

```sh
git clone https://github.com/badlinuxuser/relay.git
cd relay
git checkout v0.4
make build          # or: go build -o bin/relay ./cmd/relay
./bin/relay install
```

On Windows:

```powershell
git clone https://github.com/badlinuxuser/relay.git
cd relay
git checkout v0.4
go build -o relay.exe ./cmd/relay
.\relay.exe install
```

To build a release-style binary with the version string embedded:

```sh
go build -trimpath -ldflags="-s -w -X relay/internal/proto.Version=0.4.8" -o relay ./cmd/relay
```

## Troubleshooting

**`relay: command not found` / `relay` is not recognized**
Open a new terminal. The installer edits your shell startup file or the Windows user `PATH`; existing terminals do not pick that up. On Linux you can also run `export PATH="$HOME/.local/bin:$PATH"` for the current shell.

**The script reports an unsupported architecture**
Relay 0.4 ships Linux `amd64`/`arm64` and Windows `amd64`. Windows on ARM runs the `amd64` build under emulation only when the installer detects `amd64`; otherwise build from source.

**PowerShell refuses to run the script**
Use `-ExecutionPolicy Bypass` as shown above. This applies to that one process only and does not change the system policy.

**The checksum does not match**
Delete the downloaded file and download it again from the release page. Do not run a binary whose checksum does not match.

**Windows cannot replace `relay.exe`**
Relay is still running. Close the Relay window and run the installer again.

**Where do I report a problem?**
Open an issue at <https://github.com/badlinuxuser/relay/issues> and include your OS, CPU architecture, `relay version` and the command you ran.
