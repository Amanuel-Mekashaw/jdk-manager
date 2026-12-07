# jdkm — Cross-Platform JDK Manager

`jdkm` is an `nvm`-inspired JDK version manager written in Go for **Windows, macOS, and Linux**. It supports multiple JDK distributions (Eclipse Temurin by default, plus Amazon Corretto, Azul Zulu, GraalVM, Microsoft OpenJDK, Liberica, SapMachine, IBM Semeru, Oracle OpenJDK, and Dragonwell) and combines **global symlink/junction switching** (for IDEs and new shells) with **optional per-shell hooks** (for session isolation and `.java-version` / `.jdkrc` auto-switching).

## Features

- **Cross-platform single static binary** (`windows`, `linux`, `darwin` on `amd64` and `arm64`)
- **`nvm` command parity**: `install`, `uninstall`, `use`, `ls`, `ls-remote`, `alias`, `unalias`, `current`, `which`, `exec`, `.java-version` / `.jdkrc` / `.sdkmanrc`
- **Multi-vendor**: defaults to Eclipse Temurin (Adoptium API v3), and supports `vendor@version` via Foojay Disco API v3 (including Linux `musl`/Alpine detection)
- **Local JDK adoption & diagnostics**: `scan`, `adopt` (link pre-installed JDKs without copying), and `doctor` (checks `JAVA_HOME`, `PATH` shadowing, and links)
- **SHA-256 verified downloads** with HTTP retries, file locking, `--no-cache`, and clean extraction (including macOS `Contents/Home` unwrapping)
- **Hybrid switching**:
  - **Global default** via `current` symlink (Unix) or directory junction (Windows, no admin required)
  - **Per-shell & auto-switch on `cd`** via `jdkm env` for `pwsh`, `powershell`, `bash`, `zsh`, `fish`, and `cmd`

## Installation

### Build from source (already works locally with Go)

```sh
go build -o jdkm ./cmd/jdkm
```

On Windows:

```powershell
go build -o jdkm.exe ./cmd/jdkm
```

### Via Scoop (Windows)

```powershell
scoop bucket add jdkm https://github.com/Amanuel-Mekashaw/scoop-bucket
scoop install jdkm
```

Or directly from the manifest URL:

```powershell
scoop install https://raw.githubusercontent.com/Amanuel-Mekashaw/jdk-manager/main/bucket/jdkm.json
```

### Via Install Script

- **Windows (PowerShell)**:
  ```powershell
  irm https://raw.githubusercontent.com/Amanuel-Mekashaw/jdk-manager/main/scripts/install.ps1 | iex
  ```
- **Linux / macOS**:
  ```sh
  curl -fsSL https://raw.githubusercontent.com/Amanuel-Mekashaw/jdk-manager/main/scripts/install.sh | sh
  ```

### Download from the Releases Page

Open [GitHub Releases](https://github.com/Amanuel-Mekashaw/jdk-manager/releases) (latest: [`v0.1.0`](https://github.com/Amanuel-Mekashaw/jdk-manager/releases/tag/v0.1.0)) and download the archive for your OS and architecture:

| Platform | Archive |
|---|---|
| Windows (`x64`) | `jdkm_0.1.0_windows_amd64.zip` |
| Windows (`arm64`) | `jdkm_0.1.0_windows_arm64.zip` |
| Linux (`x64`) | `jdkm_0.1.0_linux_amd64.tar.gz` |
| Linux (`arm64`) | `jdkm_0.1.0_linux_arm64.tar.gz` |
| macOS (`Intel / x64`) | `jdkm_0.1.0_darwin_amd64.tar.gz` |
| macOS (`Apple Silicon / arm64`) | `jdkm_0.1.0_darwin_arm64.tar.gz` |

#### Windows Binary (PowerShell)

```powershell
# Use windows_arm64.zip instead of windows_amd64.zip on ARM64
Invoke-WebRequest -Uri "https://github.com/Amanuel-Mekashaw/jdk-manager/releases/download/v0.1.0/jdkm_0.1.0_windows_amd64.zip" -OutFile jdkm.zip
Get-FileHash jdkm.zip -Algorithm SHA256   # Optional: compare with checksums.txt
New-Item -ItemType Directory -Force "$env:LOCALAPPDATA\jdkm\bin" | Out-Null
Expand-Archive jdkm.zip -DestinationPath "$env:LOCALAPPDATA\jdkm\bin" -Force
```

Add `%LOCALAPPDATA%\jdkm\bin` to your `PATH`, then run `jdkm setup` in a new terminal.

#### Linux Binary

```sh
# Use linux_arm64.tar.gz instead of linux_amd64.tar.gz on ARM64
curl -fLO https://github.com/Amanuel-Mekashaw/jdk-manager/releases/download/v0.1.0/jdkm_0.1.0_linux_amd64.tar.gz
curl -fLO https://github.com/Amanuel-Mekashaw/jdk-manager/releases/download/v0.1.0/checksums.txt
sha256sum -c checksums.txt --ignore-missing
mkdir -p ~/.local/bin
tar -xzf jdkm_0.1.0_linux_amd64.tar.gz -C ~/.local/bin
chmod +x ~/.local/bin/jdkm
```

Ensure `~/.local/bin` is on your `PATH` (e.g., `export PATH="$HOME/.local/bin:$PATH"`), then run `jdkm setup`.

#### macOS Binary

```sh
# Apple Silicon (M1/M2/M3/M4): darwin_arm64 | Intel Mac: darwin_amd64
curl -fLO https://github.com/Amanuel-Mekashaw/jdk-manager/releases/download/v0.1.0/jdkm_0.1.0_darwin_arm64.tar.gz
curl -fLO https://github.com/Amanuel-Mekashaw/jdk-manager/releases/download/v0.1.0/checksums.txt
shasum -a 256 -c checksums.txt --ignore-missing
mkdir -p ~/.local/bin
tar -xzf jdkm_0.1.0_darwin_arm64.tar.gz -C ~/.local/bin
chmod +x ~/.local/bin/jdkm
# If downloaded via a browser and blocked by Gatekeeper:
xattr -d com.apple.quarantine ~/.local/bin/jdkm 2>/dev/null || true
```

Ensure `~/.local/bin` is on your `PATH` (e.g., `export PATH="$HOME/.local/bin:$PATH"` in `~/.zshrc`), then run `jdkm setup`.

## Quick Start

1. Configure `JAVA_HOME` and `PATH` for global switching (then **open a new terminal** so the updated environment takes effect):
   ```sh
   jdkm setup
   ```
   > **Note (Windows):** If you already have another JDK on `PATH` (e.g., via Scoop or a system installer), `jdkm setup` places `<jdkm>\current\bin` at the front of your User `PATH`. If a **Machine `PATH`** entry still comes first, run `jdkm doctor` to spot it or use `jdkm env` for per-shell switching.
2. Install JDKs (or adopt existing ones):
   ```sh
   jdkm install 21
   jdkm install corretto@17
   jdkm install lts
   ```
3. Switch versions:
   ```sh
   jdkm use 21
   jdkm use corretto@17
   jdkm alias default 21
   ```
4. Discover and adopt existing locally installed JDKs:
   ```sh
   jdkm scan
   jdkm scan --adopt
   jdkm adopt "C:\Program Files\Java\jdk-21"
   ```
5. Diagnose environment & `PATH` issues:
   ```sh
   jdkm doctor
   ```
6. Run a single command under another JDK without switching:
   ```sh
   jdkm exec 17 -- java -version
   ```

## Per-Shell Switching & `.java-version` Auto-Switch

Add one of the following to your shell profile:

- **PowerShell (`$PROFILE`)**:
  ```powershell
  Invoke-Expression (& jdkm env pwsh --use-on-cd | Out-String)
  ```
- **Bash (`~/.bashrc`) / Zsh (`~/.zshrc`)**:
  ```sh
  eval "$(jdkm env --use-on-cd)"
  ```
- **Fish (`~/.config/fish/config.fish`)**:
  ```fish
  jdkm env fish --use-on-cd | source
  ```

With the hook loaded:
- `jdkm use <version>` switches only the current terminal session.
- `jdkm use --global <version>` updates the global `current` link.
- Entering a directory with a `.java-version`, `.jdkrc`, or `.sdkmanrc` file automatically switches the active JDK for that shell.
- **Important:** When using the shell hook, invoke `jdkm use <version>` (not `.\jdkm.exe use ...`) so the shell wrapper function can update `JAVA_HOME` and `PATH` in your active terminal.

## Supported Version Formats & Flags

- `21`, `21.0.5`, `lts`, `latest`, `system`
- `vendor@version` (e.g., `corretto@17`, `zulu@21`, `graalvm@21`)
- Hyphenated / SDKMAN formats (e.g., `temurin-21.0.5`, `21.0.5-tem`, `17.0.13-amzn`)
- Useful flags:
  - `jdkm install 21 --no-cache` — remove downloaded archive after extraction
  - `jdkm install 21 --libc musl` — force Alpine/musl build on Linux (auto-detected by default)
  - `jdkm vendors` — list all supported distributions and aliases
  - `jdkm cache [dir|clear]` — inspect or clear cached archives

## Troubleshooting

Run `jdkm doctor` if `java --version` does not match `jdkm current`:
- **Same terminal after `jdkm setup`**: Open a **new** terminal (existing shells keep their startup `JAVA_HOME` and `PATH`), or load the hook in the current shell (`Invoke-Expression (& jdkm env pwsh --use-on-cd | Out-String)` in PowerShell, `eval "$(jdkm env --use-on-cd)"` in bash/zsh).
- **Shadowed by another JDK (e.g. Scoop or system installer)**: `jdkm doctor` shows which `java` binary appears first on `PATH`. Re-run `jdkm setup` and open a new terminal, or remove/reorder conflicting Machine `PATH` entries.

## `nvm` Command Mapping

| `nvm` | `jdkm` | Description |
|---|---|---|
| `nvm install 22` | `jdkm install 21` | Install latest Temurin JDK 21 (or `vendor@version`, `lts`) |
| `nvm uninstall <v>` | `jdkm uninstall <v>` | Remove an installed JDK |
| `nvm use <v>` | `jdkm use <v>` | Switch active JDK (shell session or global) |
| `nvm ls` | `jdkm ls` | List installed JDKs and aliases |
| `nvm ls-remote` | `jdkm ls-remote [pattern]` | List remote JDK releases |
| `nvm alias default <v>` | `jdkm alias default <v>` | Manage named aliases |
| `nvm current` | `jdkm current` | Show active JDK |
| `nvm which` | `jdkm which [--home]` | Show path to `java` or `JAVA_HOME` |
| `nvm exec <v> <cmd>` | `jdkm exec <v> -- <cmd>` | Run a command with a specific JDK |
| `.nvmrc` | `.java-version` / `.jdkrc` / `.sdkmanrc` | Project-local JDK version file |

## GitHub Actions (Dormant by Default)

Workflow templates live in `.github/workflow-templates/ci.yml` and `.github/workflow-templates/release.yml` so they consume **zero** GitHub Actions minutes until you are ready. Move or copy them into `.github/workflows/` to activate CI or tag-based GoReleaser releases.
