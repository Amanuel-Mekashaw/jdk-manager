package archive

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"jdkm/internal/config"
)

func TestExtractZipAndMacLayout(t *testing.T) {
	tmp := t.TempDir()
	zipPath := filepath.Join(tmp, "jdk.zip")

	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	javaName := "jdk-21.0.5+11/bin/java"
	if runtime.GOOS == "windows" {
		javaName += ".exe"
	}
	w, err := zw.Create(javaName)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("fake-java")); err != nil {
		t.Fatal(err)
	}
	zw.Close()
	f.Close()

	dest := filepath.Join(tmp, "installed", "temurin", "21.0.5+11")
	if err := Extract(zipPath, "zip", dest); err != nil {
		t.Fatalf("Extract zip failed: %v", err)
	}
	if _, err := os.Stat(config.JavaExecutablePath(dest)); err != nil {
		t.Fatalf("expected java executable in %s: %v", dest, err)
	}
}

func TestExtractTarGzMacContentsHome(t *testing.T) {
	tmp := t.TempDir()
	tgzPath := filepath.Join(tmp, "jdk.tar.gz")

	f, err := os.Create(tgzPath)
	if err != nil {
		t.Fatal(err)
	}
	gw := gzip.NewWriter(f)
	tw := tar.NewWriter(gw)
	javaRel := "jdk-21.0.5+11/Contents/Home/bin/java"
	if runtime.GOOS == "windows" {
		javaRel += ".exe"
	}
	payload := []byte("fake-mac-java")
	if err := tw.WriteHeader(&tar.Header{
		Name: javaRel,
		Mode: 0o755,
		Size: int64(len(payload)),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(payload); err != nil {
		t.Fatal(err)
	}
	tw.Close()
	gw.Close()
	f.Close()

	dest := filepath.Join(tmp, "installed", "temurin", "21.0.5+11")
	if err := Extract(tgzPath, "tar.gz", dest); err != nil {
		t.Fatalf("Extract tar.gz failed: %v", err)
	}
	if _, err := os.Stat(config.JavaExecutablePath(dest)); err != nil {
		t.Fatalf("expected unwrapped Contents/Home java binary in %s: %v", dest, err)
	}
}

func TestExtractRejectsPathTraversal(t *testing.T) {
	tmp := t.TempDir()
	zipPath := filepath.Join(tmp, "evil.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("../../evil.txt")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte("pwn"))
	zw.Close()
	f.Close()

	if err := Extract(zipPath, "zip", filepath.Join(tmp, "out")); err == nil {
		t.Fatalf("expected path traversal error")
	}
}

func TestDownloadAndVerifyChecksum(t *testing.T) {
	payload := []byte("jdk-archive-bytes")
	sum := sha256.Sum256(payload)
	hexSum := hex.EncodeToString(sum[:])

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(payload)
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "file.zip")
	if err := DownloadAndVerify(context.Background(), srv.Client(), srv.URL, dest, hexSum, nil); err != nil {
		t.Fatalf("expected checksum verification to pass: %v", err)
	}
	if err := DownloadAndVerify(context.Background(), srv.Client(), srv.URL, dest, "0000", nil); err == nil {
		t.Fatalf("expected checksum mismatch error")
	}
}
