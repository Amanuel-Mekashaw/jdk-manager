package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"jdkm/internal/config"
	"jdkm/internal/provider"
)

func seedFakeJDK(t *testing.T, store *config.Store, vendor, ver string) string {
	t.Helper()
	dir := store.VersionDir(vendor, ver)
	exe := config.JavaExecutablePath(dir)
	if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("fake"), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestCLIWorkflowAndAliases(t *testing.T) {
	home := t.TempDir()
	store, err := config.NewStore(home)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.EnsureDirs(); err != nil {
		t.Fatal(err)
	}

	seedFakeJDK(t, store, "temurin", "21.0.5+11")
	seedFakeJDK(t, store, "corretto", "17.0.13")

	var out, errBuf bytes.Buffer
	app := &App{
		Store:     store,
		Providers: provider.NewManager(),
		Out:       &out,
		Err:       &errBuf,
		Build:     BuildInfo{Version: "test"},
	}

	if code := app.Run([]string{"alias", "default", "21"}); code != 0 {
		t.Fatalf("alias default failed: %s", errBuf.String())
	}
	if !strings.Contains(out.String(), "default -> temurin@21.0.5+11") {
		t.Fatalf("unexpected alias output: %q", out.String())
	}

	out.Reset()
	if code := app.Run([]string{"use", "corretto@17"}); code != 0 {
		t.Fatalf("use corretto@17 failed: %s", errBuf.String())
	}

	out.Reset()
	if code := app.Run([]string{"current"}); code != 0 {
		t.Fatalf("current failed: %s", errBuf.String())
	}
	if !strings.Contains(out.String(), "corretto@17.0.13") {
		t.Fatalf("expected current to be corretto@17.0.13, got %q", out.String())
	}

	out.Reset()
	if code := app.Run([]string{"ls"}); code != 0 {
		t.Fatalf("ls failed: %s", errBuf.String())
	}
	if !strings.Contains(out.String(), "-> corretto@17.0.13") || !strings.Contains(out.String(), "(default)") {
		t.Fatalf("unexpected ls output:\n%s", out.String())
	}

	out.Reset()
	if code := app.Run([]string{"use", "--eval", "--shell", "pwsh", "21"}); code != 0 {
		t.Fatalf("use --eval failed: %s", errBuf.String())
	}
	if !strings.Contains(out.String(), "$env:JAVA_HOME") || !strings.Contains(out.String(), "21.0.5+11") {
		t.Fatalf("unexpected pwsh eval output:\n%s", out.String())
	}

	out.Reset()
	if code := app.Run([]string{"which", "--home", "21"}); code != 0 {
		t.Fatalf("which --home failed: %s", errBuf.String())
	}
	if !strings.Contains(out.String(), "21.0.5+11") {
		t.Fatalf("unexpected which output: %q", out.String())
	}

	out.Reset()
	if code := app.Run([]string{"unalias", "default"}); code != 0 {
		t.Fatalf("unalias failed: %s", errBuf.String())
	}

	out.Reset()
	if code := app.Run([]string{"uninstall", "corretto@17"}); code != 0 {
		t.Fatalf("uninstall failed: %s", errBuf.String())
	}
}

func TestEnvScriptsForAllShells(t *testing.T) {
	store, _ := config.NewStore(t.TempDir())
	for _, sh := range []string{"pwsh", "powershell", "bash", "zsh", "fish", "cmd"} {
		var out, errBuf bytes.Buffer
		app := &App{Store: store, Providers: provider.NewManager(), Out: &out, Err: &errBuf}
		if code := app.Run([]string{"env", sh, "--use-on-cd"}); code != 0 {
			t.Fatalf("env %s failed: %s", sh, errBuf.String())
		}
		if out.Len() == 0 {
			t.Fatalf("env %s returned empty script", sh)
		}
	}
}

func TestAdoptUninstallPreservesExternalAndDoctor(t *testing.T) {
	tmp := t.TempDir()
	store, err := config.NewStore(filepath.Join(tmp, "jdkm-home"))
	if err != nil {
		t.Fatal(err)
	}
	extJDK := filepath.Join(tmp, "ext-java")
	exe := config.JavaExecutablePath(extJDK)
	if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("fake"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(extJDK, "release"), []byte("JAVA_VERSION=\"21.0.5\"\nIMPLEMENTOR=\"Amazon.com Inc.\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var out, errBuf bytes.Buffer
	app := &App{Store: store, Providers: provider.NewManager(), Out: &out, Err: &errBuf}

	if code := app.Run([]string{"adopt", extJDK}); code != 0 {
		t.Fatalf("adopt failed: %s", errBuf.String())
	}
	if !strings.Contains(out.String(), "Adopted corretto@21.0.5") {
		t.Fatalf("unexpected adopt output: %q", out.String())
	}

	out.Reset()
	if code := app.Run([]string{"ls"}); code != 0 {
		t.Fatalf("ls failed: %s", errBuf.String())
	}
	if !strings.Contains(out.String(), "linked") {
		t.Fatalf("expected ls to mark adopted JDK as linked, got:\n%s", out.String())
	}

	out.Reset()
	if code := app.Run([]string{"doctor"}); code != 0 {
		t.Fatalf("doctor failed: %s", errBuf.String())
	}
	if !strings.Contains(out.String(), "current link:") {
		t.Fatalf("expected doctor to report current link, got:\n%s", out.String())
	}

	out.Reset()
	if code := app.Run([]string{"uninstall", "corretto@21.0.5"}); code != 0 {
		t.Fatalf("uninstall adopted JDK failed: %s", errBuf.String())
	}
	if _, err := os.Stat(exe); err != nil {
		t.Fatalf("expected external JDK executable to remain untouched after uninstall: %v", err)
	}
}
