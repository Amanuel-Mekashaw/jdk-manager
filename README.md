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

Once you publish releases to GitHub and update `YOUR_GITHUB_USER` in `bucket/jdkm.json` and `.goreleaser.yaml`:

```powershell
scoop bucket add jdkm https://github.com/YOUR_GITHUB_USER/scoop-bucket
scoop install jdkm
```

Or directly from a manifest file:

```powershell
scoop install ./bucket/jdkm.json
```

### Via Binary / Install Script

- **Windows**: `scripts/install.ps1`
- **Linux / macOS**: `scripts/install.sh`

## Quick Start

1. Configure `JAVA_HOME` and `PATH` for global switching:
   ```sh
   jdkm setup
   ```
2. Install JDKs:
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
- Entering a directory with a `.java-version` or `.jdkrc` file automatically switches the active JDK for that shell.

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

Workflow templates live in `.github/workflows/ci.yml.disabled` and `.github/workflows/release.yml.disabled` so they consume **zero** GitHub Actions minutes until you are ready. Remove the `.disabled` suffix to activate CI or tag-based GoReleaser releases.
