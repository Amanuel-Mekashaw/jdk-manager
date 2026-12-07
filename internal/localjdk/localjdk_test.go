package localjdk

import (
	"os"
	"path/filepath"
	"testing"

	"jdkm/internal/config"
)

func TestProbeJDKAndAdopt(t *testing.T) {
	tmp := t.TempDir()
	extJDK := filepath.Join(tmp, "external-jdk")
	macHome := filepath.Join(extJDK, "Contents", "Home")
	exe := config.JavaExecutablePath(macHome)
	if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("fake"), 0o755); err != nil {
		t.Fatal(err)
	}
	releaseContent := "JAVA_VERSION=\"21.0.5\"\nIMPLEMENTOR=\"Eclipse Adoptium\"\nIMPLEMENTOR_VERSION=\"Temurin-21.0.5+11\"\n"
	if err := os.WriteFile(filepath.Join(macHome, "release"), []byte(releaseContent), 0o644); err != nil {
		t.Fatal(err)
	}

	resolved, vendor, ver, ok := ProbeJDK(extJDK)
	if !ok {
		t.Fatalf("expected ProbeJDK to succeed on macOS bundle layout")
	}
	if resolved != filepath.Clean(macHome) || vendor != "temurin" || ver != "21.0.5" {
		t.Fatalf("got (%q, %q, %q), want (%q, temurin, 21.0.5)", resolved, vendor, ver, macHome)
	}

	store, err := config.NewStore(filepath.Join(tmp, "jdkm-home"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.EnsureDirs(); err != nil {
		t.Fatal(err)
	}

	jdk, err := Adopt(store, extJDK, "")
	if err != nil {
		t.Fatalf("Adopt failed: %v", err)
	}
	if !jdk.Linked || jdk.ID() != "temurin@21.0.5" {
		t.Fatalf("unexpected adopted JDK: %+v", jdk)
	}

	installed, err := store.ListInstalled()
	if err != nil {
		t.Fatal(err)
	}
	if len(installed) != 1 || !installed[0].Linked || installed[0].ID() != "temurin@21.0.5" {
		t.Fatalf("expected 1 linked JDK in ListInstalled, got %+v", installed)
	}
}
