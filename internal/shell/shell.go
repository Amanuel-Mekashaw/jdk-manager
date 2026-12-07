package shell

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Supported shells.
const (
	ShellPwsh       = "pwsh"
	ShellPowerShell = "powershell"
	ShellBash       = "bash"
	ShellZsh        = "zsh"
	ShellFish       = "fish"
	ShellCmd        = "cmd"
)

// Detect guesses the active shell from environment variables or OS defaults.
func Detect() string {
	if s := strings.TrimSpace(os.Getenv("JDKM_SHELL_TYPE")); s != "" {
		return Normalize(s)
	}
	if os.Getenv("FISH_VERSION") != "" {
		return ShellFish
	}
	if os.Getenv("ZSH_VERSION") != "" {
		return ShellZsh
	}
	if os.Getenv("BASH_VERSION") != "" {
		return ShellBash
	}
	if sh := os.Getenv("SHELL"); sh != "" {
		base := strings.ToLower(filepath.Base(sh))
		switch {
		case strings.Contains(base, "zsh"):
			return ShellZsh
		case strings.Contains(base, "fish"):
			return ShellFish
		case strings.Contains(base, "bash"):
			return ShellBash
		case strings.Contains(base, "pwsh"):
			return ShellPwsh
		}
	}
	if os.Getenv("PSModulePath") != "" {
		return ShellPwsh
	}
	if runtime.GOOS == "windows" {
		return ShellPwsh
	}
	return ShellBash
}

// Normalize canonicalizes user-provided shell names.
func Normalize(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "pwsh", "powershell-core":
		return ShellPwsh
	case "powershell", "ps", "windows-powershell":
		return ShellPowerShell
	case "bash":
		return ShellBash
	case "zsh":
		return ShellZsh
	case "fish":
		return ShellFish
	case "cmd", "batch", "cmd.exe":
		return ShellCmd
	default:
		return strings.ToLower(strings.TrimSpace(raw))
	}
}

// InitScript returns shell initialization code that enables per-shell `jdkm use`
// and optional `.java-version` / `.jdkrc` auto-switching on directory change.
func InitScript(sh, currentLink string, useOnCD bool) (string, error) {
	sh = Normalize(sh)
	switch sh {
	case ShellPwsh, ShellPowerShell:
		return pwshInitScript(sh, currentLink, useOnCD), nil
	case ShellBash, ShellZsh:
		return posixInitScript(sh, currentLink, useOnCD), nil
	case ShellFish:
		return fishInitScript(currentLink, useOnCD), nil
	case ShellCmd:
		return cmdInitScript(currentLink), nil
	default:
		return "", fmt.Errorf("unsupported shell %q (supported: pwsh, powershell, bash, zsh, fish, cmd)", sh)
	}
}

// EvalUse emits shell commands to activate a JDK directory in the current shell session.
func EvalUse(sh, jdkHome, activeID string) (string, error) {
	sh = Normalize(sh)
	binDir := filepath.Join(jdkHome, "bin")

	switch sh {
	case ShellPwsh, ShellPowerShell:
		return fmt.Sprintf(
			"$prev = $env:JDKM_ACTIVE_BIN\n"+
				"if ($prev) {\n"+
				"  $parts = $env:PATH -split [IO.Path]::PathSeparator | Where-Object { $_ -and $_ -ne $prev }\n"+
				"  $env:PATH = $parts -join [IO.Path]::PathSeparator\n"+
				"}\n"+
				"$env:JAVA_HOME = %s\n"+
				"$env:JDKM_ACTIVE = %s\n"+
				"$env:JDKM_ACTIVE_BIN = %s\n"+
				"$env:PATH = $env:JDKM_ACTIVE_BIN + [IO.Path]::PathSeparator + $env:PATH\n",
			psQuote(jdkHome), psQuote(activeID), psQuote(binDir),
		), nil
	case ShellBash, ShellZsh:
		return fmt.Sprintf(
			"if [ -n \"${JDKM_ACTIVE_BIN:-}\" ]; then\n"+
				"  PATH=\":$PATH:\"\n"+
				"  PATH=\"${PATH//:$JDKM_ACTIVE_BIN:/:}\"\n"+
				"  PATH=\"${PATH#:}\"; PATH=\"${PATH%%:}\"\n"+
				"fi\n"+
				"export JAVA_HOME=%s\n"+
				"export JDKM_ACTIVE=%s\n"+
				"export JDKM_ACTIVE_BIN=%s\n"+
				"export PATH=\"$JDKM_ACTIVE_BIN:$PATH\"\n",
			shQuote(jdkHome), shQuote(activeID), shQuote(binDir),
		), nil
	case ShellFish:
		return fmt.Sprintf(
			"if set -q JDKM_ACTIVE_BIN\n"+
				"  set -l idx (contains -i -- \"$JDKM_ACTIVE_BIN\" $PATH)\n"+
				"  if test -n \"$idx\"\n"+
				"    set -e PATH[$idx]\n"+
				"  end\n"+
				"end\n"+
				"set -gx JAVA_HOME %s\n"+
				"set -gx JDKM_ACTIVE %s\n"+
				"set -gx JDKM_ACTIVE_BIN %s\n"+
				"set -gx PATH $JDKM_ACTIVE_BIN $PATH\n",
			shQuote(jdkHome), shQuote(activeID), shQuote(binDir),
		), nil
	case ShellCmd:
		return fmt.Sprintf(
			"set \"JAVA_HOME=%s\"\r\nset \"JDKM_ACTIVE=%s\"\r\nset \"JDKM_ACTIVE_BIN=%s\"\r\nset \"PATH=%s;%%PATH%%\"\r\n",
			jdkHome, activeID, binDir, binDir,
		), nil
	default:
		return "", fmt.Errorf("unsupported shell %q", sh)
	}
}

func pwshInitScript(sh, currentLink string, useOnCD bool) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("$env:JDKM_SHELL = '1'\n$env:JDKM_SHELL_TYPE = %s\n", psQuote(sh)))
	if currentLink != "" {
		currentBin := filepath.Join(currentLink, "bin")
		b.WriteString(fmt.Sprintf(
			"if (-not $env:JDKM_ACTIVE_BIN -and (Test-Path %s)) {\n"+
				"  $env:JAVA_HOME = %s\n"+
				"  $env:JDKM_ACTIVE_BIN = %s\n"+
				"  $env:PATH = $env:JDKM_ACTIVE_BIN + [IO.Path]::PathSeparator + $env:PATH\n"+
				"}\n",
			psQuote(currentLink), psQuote(currentLink), psQuote(currentBin),
		))
	}
	b.WriteString(`
$_jdkm_bin = (Get-Command jdkm -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1).Source
if (-not $_jdkm_bin) { $_jdkm_bin = 'jdkm' }

function global:jdkm {
  if ($args.Count -ge 1 -and $args[0] -eq 'use' -and -not ($args -contains '--global') -and -not ($args -contains '-g') -and -not ($args -contains '--help') -and -not ($args -contains '-h')) {
    $rest = @()
    if ($args.Count -gt 1) { $rest = $args[1..($args.Count - 1)] }
    $out = (& $_jdkm_bin use --eval --shell ` + sh + ` @rest | Out-String)
    if ($LASTEXITCODE -eq 0 -and $out.Trim()) {
      Invoke-Expression $out
    }
    return
  }
  & $_jdkm_bin @args
}
`)
	if useOnCD {
		b.WriteString(`
function global:_jdkm_autoload {
  $dir = (Get-Location).Path
  while ($dir) {
    if ((Test-Path (Join-Path $dir '.java-version')) -or (Test-Path (Join-Path $dir '.jdkrc')) -or (Test-Path (Join-Path $dir '.sdkmanrc'))) {
      $out = (& $_jdkm_bin use --eval --silent --shell ` + sh + ` | Out-String)
      if ($LASTEXITCODE -eq 0 -and $out.Trim()) {
        Invoke-Expression $out
      }
      return
    }
    $parent = Split-Path $dir -Parent
    if (-not $parent -or $parent -eq $dir) { break }
    $dir = $parent
  }
}
if (-not $global:_jdkm_hook_installed) {
  $global:_jdkm_prev_location_action = $ExecutionContext.SessionState.InvokeCommand.LocationChangedAction
  $ExecutionContext.SessionState.InvokeCommand.LocationChangedAction = {
    param($sender, $e)
    if ($global:_jdkm_prev_location_action) {
      & $global:_jdkm_prev_location_action $sender $e
    }
    _jdkm_autoload
  }
  $global:_jdkm_hook_installed = $true
}
_jdkm_autoload
`)
	}
	return b.String()
}

func posixInitScript(sh, currentLink string, useOnCD bool) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("export JDKM_SHELL=1\nexport JDKM_SHELL_TYPE=%s\n", shQuote(sh)))
	if currentLink != "" {
		currentBin := filepath.Join(currentLink, "bin")
		b.WriteString(fmt.Sprintf(
			"if [ -z \"${JDKM_ACTIVE_BIN:-}\" ] && [ -e %s ]; then\n"+
				"  export JAVA_HOME=%s\n"+
				"  export JDKM_ACTIVE_BIN=%s\n"+
				"  export PATH=\"$JDKM_ACTIVE_BIN:$PATH\"\n"+
				"fi\n",
			shQuote(currentLink), shQuote(currentLink), shQuote(currentBin),
		))
	}
	b.WriteString(`
jdkm() {
  if [ "${1:-}" = "use" ]; then
    local global_flag=0
    local arg
    for arg in "$@"; do
      case "$arg" in
        --global|-g|--help|-h) global_flag=1 ;;
      esac
    done
    if [ "$global_flag" -eq 0 ]; then
      shift
      local out
      out="$(command jdkm use --eval --shell ` + sh + ` "$@")" || return $?
      if [ -n "$out" ]; then
        eval "$out"
      fi
      return 0
    fi
  fi
  command jdkm "$@"
}
`)
	if useOnCD {
		b.WriteString(`
_jdkm_autoload() {
  local dir="$PWD"
  while [ -n "$dir" ]; do
    if [ -f "$dir/.java-version" ] || [ -f "$dir/.jdkrc" ] || [ -f "$dir/.sdkmanrc" ]; then
      local out
      out="$(command jdkm use --eval --silent --shell ` + sh + `)" || return 0
      if [ -n "$out" ]; then
        eval "$out"
      fi
      return 0
    fi
    [ "$dir" = "/" ] && break
    dir="${dir%/*}"
    [ -z "$dir" ] && dir="/"
  done
}
`)
		if sh == ShellZsh {
			b.WriteString("autoload -U add-zsh-hook\nadd-zsh-hook chpwd _jdkm_autoload\n_jdkm_autoload\n")
		} else {
			b.WriteString(`
_jdkm_prev_pwd=""
_jdkm_prompt_hook() {
  if [ "$PWD" != "$_jdkm_prev_pwd" ]; then
    _jdkm_prev_pwd="$PWD"
    _jdkm_autoload
  fi
}
if [[ "$(declare -p PROMPT_COMMAND 2>/dev/null)" == "declare -a"* ]]; then
  _jdkm_has_hook=0
  for _jdkm_pc in "${PROMPT_COMMAND[@]}"; do
    [ "$_jdkm_pc" = "_jdkm_prompt_hook" ] && _jdkm_has_hook=1
  done
  [ "$_jdkm_has_hook" -eq 0 ] && PROMPT_COMMAND+=(_jdkm_prompt_hook)
  unset _jdkm_has_hook _jdkm_pc
else
  case ";${PROMPT_COMMAND:-};" in
    *"_jdkm_prompt_hook"*) ;;
    *) PROMPT_COMMAND="_jdkm_prompt_hook${PROMPT_COMMAND:+;$PROMPT_COMMAND}" ;;
  esac
fi
_jdkm_autoload
`)
		}
	}
	return b.String()
}

func fishInitScript(currentLink string, useOnCD bool) string {
	var b strings.Builder
	b.WriteString("set -gx JDKM_SHELL 1\nset -gx JDKM_SHELL_TYPE fish\n")
	if currentLink != "" {
		currentBin := filepath.Join(currentLink, "bin")
		b.WriteString(fmt.Sprintf(
			"if not set -q JDKM_ACTIVE_BIN; and test -e %s\n"+
				"  set -gx JAVA_HOME %s\n"+
				"  set -gx JDKM_ACTIVE_BIN %s\n"+
				"  set -gx PATH $JDKM_ACTIVE_BIN $PATH\n"+
				"end\n",
			shQuote(currentLink), shQuote(currentLink), shQuote(currentBin),
		))
	}
	b.WriteString(`
function jdkm
  if test (count $argv) -ge 1; and test "$argv[1]" = "use"
    if not contains -- --global $argv; and not contains -- -g $argv; and not contains -- --help $argv; and not contains -- -h $argv
      set -l out (command jdkm use --eval --shell fish $argv[2..-1] | string collect)
      or return $status
      if test -n "$out"
        eval $out
      end
      return 0
    end
  end
  command jdkm $argv
end
`)
	if useOnCD {
		b.WriteString(`
function _jdkm_autoload --on-variable PWD
  set -l dir $PWD
  while test -n "$dir"
    if test -f "$dir/.java-version"; or test -f "$dir/.jdkrc"; or test -f "$dir/.sdkmanrc"
      set -l out (command jdkm use --eval --silent --shell fish | string collect)
      if test $status -eq 0; and test -n "$out"
        eval $out
      end
      return
    end
    if test "$dir" = "/"
      break
    end
    set dir (path dirname "$dir")
  end
end
_jdkm_autoload
`)
	}
	return b.String()
}

func cmdInitScript(currentLink string) string {
	currentBin := filepath.Join(currentLink, "bin")
	return fmt.Sprintf(
		"@echo off\r\n"+
			"REM Run `jdkm setup` for persistent global switching in cmd.exe.\r\n"+
			"REM Or execute the output of `jdkm use --eval --shell cmd <version>` in a batch script.\r\n"+
			"set \"JAVA_HOME=%s\"\r\n"+
			"set \"PATH=%s;%%PATH%%\"\r\n",
		currentLink, currentBin,
	)
}

func psQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

func shQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'"
}
