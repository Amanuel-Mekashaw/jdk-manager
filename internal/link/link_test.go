package link

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSetReadAndRemoveLinkPreservesTarget(t *testing.T) {
	tmp := t.TempDir()
	target1 := filepath.Join(tmp, "versions", "temurin", "21")
	target2 := filepath.Join(tmp, "versions", "temurin", "17")
	for _, dir := range []string{target1, target2} {
		if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "bin", "marker"), []byte(dir), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	current := filepath.Join(tmp, "current")
	if err := SetCurrent(current, target1); err != nil {
		t.Fatalf("SetCurrent target1 failed: %v", err)
	}
	got, err := ReadCurrentTarget(current)
	if err != nil {
		t.Fatalf("ReadCurrentTarget failed: %v", err)
	}
	if got != filepath.Clean(target1) {
		t.Fatalf("got target %q, want %q", got, target1)
	}

	// Switching to target2 must NOT delete files inside target1.
	if err := SetCurrent(current, target2); err != nil {
		t.Fatalf("SetCurrent target2 failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(target1, "bin", "marker")); err != nil {
		t.Fatalf("target1 marker was unexpectedly deleted when replacing link: %v", err)
	}
	got2, err := ReadCurrentTarget(current)
	if err != nil {
		t.Fatalf("ReadCurrentTarget failed: %v", err)
	}
	if got2 != filepath.Clean(target2) {
		t.Fatalf("got target %q, want %q", got2, target2)
	}

	// Removing link must NOT delete files inside target2.
	if err := RemoveLink(current); err != nil {
		t.Fatalf("RemoveLink failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(target2, "bin", "marker")); err != nil {
		t.Fatalf("target2 marker was unexpectedly deleted when removing link: %v", err)
	}
}
