package localjdk

import (
	"os"
	"path/filepath"
	"runtime"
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

func TestScoopRootsAndScan(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("scoop scan is Windows-only")
	}
	tmp := t.TempDir()
	userScoop := filepath.Join(tmp, "user-scoop")
	globalScoop := filepath.Join(tmp, "global-scoop")

	// Valid Scoop JDK (any app name, e.g. graalvm-jdk21)
	graalDir := filepath.Join(userScoop, "apps", "graalvm-jdk21", "21.0.2")
	if err := os.MkdirAll(filepath.Join(graalDir, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(graalDir, "bin", "java.exe"), []byte("fake"), 0o755)
	_ = os.WriteFile(filepath.Join(graalDir, "bin", "javac.exe"), []byte("fake"), 0o755)
	_ = os.WriteFile(filepath.Join(graalDir, "release"), []byte("JAVA_VERSION=\"21.0.2\"\nIMPLEMENTOR=\"GraalVM Community\"\n"), 0o644)

	// Global Scoop JDK
	zuluDir := filepath.Join(globalScoop, "apps", "zulu17", "17.0.10")
	if err := os.MkdirAll(filepath.Join(zuluDir, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(zuluDir, "bin", "java.exe"), []byte("fake"), 0o755)
	_ = os.WriteFile(filepath.Join(zuluDir, "bin", "javac.exe"), []byte("fake"), 0o755)
	_ = os.WriteFile(filepath.Join(zuluDir, "release"), []byte("JAVA_VERSION=\"17.0.10\"\nIMPLEMENTOR=\"Azul Systems, Inc.\"\n"), 0o644)

	// JRE-only app (missing javac.exe) should be skipped
	jreOnly := filepath.Join(userScoop, "apps", "some-jre-app", "1.0")
	_ = os.MkdirAll(filepath.Join(jreOnly, "bin"), 0o755)
	_ = os.WriteFile(filepath.Join(jreOnly, "bin", "java.exe"), []byte("fake"), 0o755)

	t.Setenv("SCOOP", userScoop)
	t.Setenv("SCOOP_GLOBAL", globalScoop)

	found := Scan(filepath.Join(tmp, "jdkm-home"))
	var hasGraal, hasZulu, hasJRE bool
	for _, d := range found {
		switch d.Path {
		case filepath.Clean(graalDir):
			hasGraal = d.Source == "scoop" && d.Vendor == "graalvm" && d.Version == "21.0.2"
		case filepath.Clean(zuluDir):
			hasZulu = d.Source == "scoop" && d.Vendor == "zulu" && d.Version == "17.0.10"
		case filepath.Clean(jreOnly):
			hasJRE = true
		}
	}
	if !hasGraal || !hasZulu || hasJRE {
		t.Fatalf("unexpected Scoop scan results (graal=%v, zulu=%v, jre=%v): %+v", hasGraal, hasZulu, hasJRE, found)
	}
}
