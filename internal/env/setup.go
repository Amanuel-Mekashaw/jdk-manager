package env

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// Setup configures user-level JAVA_HOME and PATH so the global `current` link
// works in new terminals and IDEs without requiring a shell wrapper.
func Setup(currentLink string, out io.Writer) error {
	if runtime.GOOS == "windows" {
		return setupWindows(currentLink, out)
	}
	return setupUnix(currentLink, out)
}

func setupWindows(currentLink string, out io.Writer) error {
	// Update HKCU\Environment safely using .NET Registry APIs so existing REG_EXPAND_SZ
	// variables in PATH are preserved unexpanded and WM_SETTINGCHANGE is broadcast.
	psScript := fmt.Sprintf(`
$ErrorActionPreference = 'Stop'
$current = '%s'
$binDir = '%s'

Add-Type -Namespace Win32 -Name NativeMethods -MemberDefinition @'
[DllImport("user32.dll", SetLastError = true, CharSet = CharSet.Auto)]
public static extern IntPtr SendMessageTimeout(IntPtr hWnd, uint Msg, UIntPtr wParam, string lParam, uint fuFlags, uint uTimeout, out UIntPtr lpdwResult);
'@

$key = [Microsoft.Win32.Registry]::CurrentUser.OpenSubKey('Environment', $true)
$key.SetValue('JAVA_HOME', $current, [Microsoft.Win32.RegistryValueKind]::String)

$rawPath = [string]$key.GetValue('Path', '', [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames)
$parts = @()
if ($rawPath) {
  $parts = $rawPath -split ';' | Where-Object { $_ -and $_.Trim() -ne '' }
}

$javaBinToken = '%%JAVA_HOME%%\bin'
$filtered = @($parts | Where-Object {
  $_.TrimEnd('\') -ine $binDir.TrimEnd('\') -and $_.TrimEnd('\') -ine $javaBinToken
})
$newParts = @($binDir) + $filtered
$newPath = $newParts -join ';'
$key.SetValue('Path', $newPath, [Microsoft.Win32.RegistryValueKind]::ExpandString)
$key.Close()

$result = [UIntPtr]::Zero
[Win32.NativeMethods]::SendMessageTimeout([IntPtr]0xffff, 0x001A, [UIntPtr]::Zero, 'Environment', 2, 5000, [ref]$result) | Out-Null
`, escapePS(currentLink), escapePS(filepath.Join(currentLink, "bin")))

	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", psScript)
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("failed to update Windows user environment: %w (%s)", err, strings.TrimSpace(string(output)))
	}

	fmt.Fprintf(out, "Configured Windows user environment:\n")
	fmt.Fprintf(out, "  JAVA_HOME = %s\n", currentLink)
	fmt.Fprintf(out, "  PATH      = %s;...\n\n", filepath.Join(currentLink, "bin"))
	fmt.Fprintf(out, "Open a new terminal (or restart your IDE) for changes to take effect.\n")
	fmt.Fprintf(out, "Optional: add per-shell switching + .java-version auto-switch to PowerShell ($PROFILE):\n")
	fmt.Fprintf(out, "  Invoke-Expression (& jdkm env pwsh --use-on-cd | Out-String)\n")
	return nil
}

func setupUnix(currentLink string, out io.Writer) error {
	shellPath := os.Getenv("SHELL")
	base := filepath.Base(shellPath)
	fmt.Fprintf(out, "Add the following to your shell profile")
	switch base {
	case "zsh":
		fmt.Fprintf(out, " (~/.zshrc):\n\n")
	case "fish":
		fmt.Fprintf(out, " (~/.config/fish/config.fish):\n\n")
		fmt.Fprintf(out, "  set -gx JAVA_HOME %q\n", currentLink)
		fmt.Fprintf(out, "  fish_add_path %q\n", filepath.Join(currentLink, "bin"))
		fmt.Fprintf(out, "  jdkm env fish --use-on-cd | source\n")
		return nil
	default:
		fmt.Fprintf(out, " (~/.bashrc or ~/.profile):\n\n")
	}

	fmt.Fprintf(out, "  export JAVA_HOME=%q\n", currentLink)
	fmt.Fprintf(out, "  export PATH=\"$JAVA_HOME/bin:$PATH\"\n")
	fmt.Fprintf(out, "  eval \"$(jdkm env --use-on-cd)\"\n")
	return nil
}

func escapePS(s string) string {
	return strings.ReplaceAll(s, "'", "''")
}
