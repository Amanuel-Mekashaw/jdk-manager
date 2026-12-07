package version

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseSpec(t *testing.T) {
	tests := []struct {
		raw      string
		defVend  string
		wantVend string
		wantQ    string
		explicit bool
		isLTS    bool
		isSys    bool
	}{
		{"21", "temurin", "temurin", "21", false, false, false},
		{"corretto@17.0.13", "temurin", "corretto", "17.0.13", true, false, false},
		{"amazon@21", "temurin", "corretto", "21", true, false, false},
		{"graal@21", "temurin", "graalvm", "21", true, false, false},
		{"lts", "temurin", "temurin", "lts", false, true, false},
		{"zulu@lts", "temurin", "zulu", "lts", true, true, false},
		{"temurin-21.0.5", "temurin", "temurin", "21.0.5", true, false, false},
		{"21.0.5-tem", "temurin", "temurin", "21.0.5", true, false, false},
		{"17.0.13-amzn", "temurin", "corretto", "17.0.13", true, false, false},
		{"system", "temurin", "temurin", "system", false, false, true},
	}

	for _, tc := range tests {
		got := ParseSpec(tc.raw, tc.defVend)
		if got.Vendor != tc.wantVend || got.Query != tc.wantQ || got.ExplicitVendor != tc.explicit || got.IsLTS != tc.isLTS || got.IsSystem != tc.isSys {
			t.Errorf("ParseSpec(%q) = %+v, want vendor=%s q=%s explicit=%v lts=%v sys=%v",
				tc.raw, got, tc.wantVend, tc.wantQ, tc.explicit, tc.isLTS, tc.isSys)
		}
	}
}

func TestCompareAndMatches(t *testing.T) {
	if Compare("21.0.5+11", "21.0.4+7") <= 0 {
		t.Fatalf("expected 21.0.5+11 > 21.0.4+7")
	}
	if Compare("21.0.5+11", "21.0.5+9") <= 0 {
		t.Fatalf("expected 21.0.5+11 > 21.0.5+9")
	}
	if Compare("8u432-b06", "1.8.0_402") <= 0 {
		t.Fatalf("expected 8u432-b06 > 1.8.0_402")
	}
	if Compare("17.0.13", "21.0.1") >= 0 {
		t.Fatalf("expected 17.0.13 < 21.0.1")
	}

	if !Matches("21.0.5+11", "21") {
		t.Fatalf("expected 21.0.5+11 to match 21")
	}
	if !Matches("21.0.5+11", "21.0.5") {
		t.Fatalf("expected 21.0.5+11 to match 21.0.5")
	}
	if Matches("21.0.5+11", "2") {
		t.Fatalf("did not expect 21.0.5+11 to match 2")
	}
	if !Matches("8u432-b06", "8") {
		t.Fatalf("expected 8u432-b06 to match 8")
	}
}

func TestFindProjectVersionFile(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	verFile := filepath.Join(root, ".java-version")
	if err := os.WriteFile(verFile, []byte("# project jdk\ncorretto@17 # lts\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	foundPath, spec, ok := FindProjectVersionFile(sub)
	if !ok {
		t.Fatalf("expected to find .java-version from %s", sub)
	}
	if foundPath != verFile || spec != "corretto@17" {
		t.Fatalf("got (%q, %q), want (%q, %q)", foundPath, spec, verFile, "corretto@17")
	}

	sdkDir := t.TempDir()
	sdkFile := filepath.Join(sdkDir, ".sdkmanrc")
	if err := os.WriteFile(sdkFile, []byte("# sdkman\njava=21.0.5-tem\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	foundSDK, specSDK, okSDK := FindProjectVersionFile(sdkDir)
	if !okSDK || foundSDK != sdkFile || specSDK != "21.0.5-tem" {
		t.Fatalf("got (%v, %q, %q), want (true, %q, %q)", okSDK, foundSDK, specSDK, sdkFile, "21.0.5-tem")
	}
}
