# Install SafeRM

Each SafeRM package contains the CLI, the desktop app, and SafeRM Notify.

## macOS

Install with Homebrew:

```sh
brew install --cask shdeen/tap/saferm
```

Or use the install script, on macOS 13 or later:

```sh
curl -fsSL https://saferm.app/install.sh | sh
```

Run the script as your regular user. It asks for administrator access when it needs it. It installs `/Applications/SafeRM.app` and links the CLI at `/usr/local/bin/saferm`.

## Windows

In PowerShell 5.1 or later:

```powershell
irm https://saferm.app/install.ps1 | iex
```

SafeRM installs for the current user, by default in `AppData\Local\Programs\SafeRM` in your profile. The installer adds that folder to your user `PATH`, including in the current PowerShell session.

The desktop app needs Microsoft Edge WebView2, which the installer doesn't install. If WebView2 is missing when you open SafeRM, choose **OK** to download Microsoft's Evergreen Bootstrapper, run the downloaded installer, then open SafeRM again. The CLI works without WebView2.

## Linux

```sh
curl -fsSL https://saferm.app/install.sh | sh
```

Run the script as your regular user. It asks for administrator access when it needs it. It verifies the download with `sha256sum` or `shasum`.

| System | What the script installs |
| --- | --- |
| Ubuntu 24.04 or a compatible APT system | A `.deb` package. The binaries go to `/usr/lib/saferm`, with the CLI linked at `/usr/bin/saferm`. |
| Fedora 44 or a compatible DNF system | An `.rpm` package, in the same locations. |

The script doesn't add an APT repository or an RPM signing key. Other Linux distributions may need to provide GTK 4 and WebKitGTK 6.

## After installation

Open SafeRM once from the applications menu. On macOS and Linux, its first launch sets SafeRM Notify to start when you log in. On macOS, approve the login item and notifications in System Settings if asked. On Windows, the first launch asks whether to start SafeRM Notify now and whenever you sign in. See [Notifications](notifications.md).

## Choose a version or install location

The install scripts use the defaults below. To change one, set its environment variable before you run the install command.

| Variable | Platforms | Default |
| --- | --- | --- |
| `SAFERM_VERSION` | All | Latest release |
| `SAFERM_INSTALL_DIR` | macOS, Windows | `/Applications` on macOS. On Windows, `AppData\Local\Programs\SafeRM`, or the folder of an existing installation. |
| `SAFERM_BIN_DIR` | macOS | `/usr/local/bin` |

Paths must be absolute. On macOS, if both folders already exist and are writable, the script doesn't ask for administrator access.

## Install a package yourself

Download the package for your operating system and processor from the [Releases page](https://github.com/shdeen/saferm/releases).

| System | Package | Install it with |
| --- | --- | --- |
| macOS | `.dmg` | Drag SafeRM to Applications. To run `saferm` by name, link `/Applications/SafeRM.app/Contents/MacOS/saferm` into a folder on your `PATH`. |
| Windows | `.exe` | Run the installer. |
| Ubuntu 24.04 or a compatible APT system | `.deb` | `sudo apt install ./<file>.deb` |
| Fedora 44 or a compatible DNF system | `.rpm` | `sudo dnf install ./<file>.rpm` |

## Install the CLI only

The CLI works without the desktop app and SafeRM Notify. To install only the CLI, [install Go](https://go.dev/dl/) 1.27 or later, then run:

```sh
go install github.com/shdeen/saferm/cmd/saferm@latest
```

Go installs `saferm` in its `bin` folder, usually `~/go/bin`. That folder must be on your `PATH`.

Without SafeRM Notify, check for pending requests with `saferm list --status pending`.

## Upgrade

Close SafeRM and run the install command again. Your configuration, history, and trash are kept. If the download or the checksum check fails, the installed version stays in place. On Windows, an upgrade keeps the existing installation folder unless `SAFERM_INSTALL_DIR` names another one.

## Uninstall

- **macOS:** delete `/Applications/SafeRM.app` and the `saferm` link.
- **Windows:** remove SafeRM in **Installed apps**. This also removes its folder from your user `PATH`.
- **Linux:** run `sudo apt remove saferm-app` or `sudo dnf remove saferm-app`.
- **CLI installed with Go:** delete `saferm` from the folder that Go put it in.

Uninstalling leaves `~/.saferm` in place, with your configuration, history, and the default trash directory.

Revised 2026-12-06
