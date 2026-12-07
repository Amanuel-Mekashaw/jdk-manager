package archive

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"jdkm/internal/config"
)

// DownloadAndVerify downloads url to destPath and verifies its SHA-256 digest if provided.
func DownloadAndVerify(ctx context.Context, client *http.Client, url, destPath, expectedSHA256 string, out io.Writer) error {
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("download failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("download returned HTTP %d", resp.StatusCode)
	}

	tmpPath := destPath + ".part"
	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	defer func() {
		f.Close()
		_ = os.Remove(tmpPath)
	}()

	hasher := sha256.New()
	writer := io.MultiWriter(f, hasher)

	total := resp.ContentLength
	var downloaded int64
	buf := make([]byte, 64*1024)
	lastPrint := time.Now()

	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, wErr := writer.Write(buf[:n]); wErr != nil {
				return wErr
			}
			downloaded += int64(n)
			if out != nil && time.Since(lastPrint) >= 250*time.Millisecond {
				printProgress(out, downloaded, total)
				lastPrint = time.Now()
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return readErr
		}
	}
	if out != nil {
		printProgress(out, downloaded, total)
		fmt.Fprintln(out)
	}

	if err := f.Close(); err != nil {
		return err
	}

	if expectedSHA256 != "" {
		actual := hex.EncodeToString(hasher.Sum(nil))
		if !strings.EqualFold(actual, strings.TrimSpace(expectedSHA256)) {
			return fmt.Errorf("SHA-256 mismatch: expected %s, got %s", expectedSHA256, actual)
		}
	}

	_ = os.Remove(destPath)
	return os.Rename(tmpPath, destPath)
}

func printProgress(out io.Writer, downloaded, total int64) {
	mb := float64(downloaded) / (1024 * 1024)
	if total > 0 {
		totalMB := float64(total) / (1024 * 1024)
		pct := float64(downloaded) * 100 / float64(total)
		fmt.Fprintf(out, "\rDownloading: %.1f / %.1f MB (%.0f%%)", mb, totalMB, pct)
	} else {
		fmt.Fprintf(out, "\rDownloading: %.1f MB", mb)
	}
}

// Extract extracts a .zip or .tar.gz JDK archive into destDir, unwrapping top-level
// archive folders (and macOS Contents/Home) so destDir is a direct JAVA_HOME.
func Extract(archivePath, archiveType, destDir string) error {
	parent := filepath.Dir(destDir)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}

	stageDir, err := os.MkdirTemp(parent, ".extract-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stageDir)

	switch strings.ToLower(archiveType) {
	case "zip":
		if err := extractZip(archivePath, stageDir); err != nil {
			return err
		}
	case "tar.gz", "tgz", "":
		if err := extractTarGz(archivePath, stageDir); err != nil {
			return err
		}
	default:
		return fmt.Errorf("unsupported archive type %q", archiveType)
	}

	jdkRoot, err := locateJDKRoot(stageDir)
	if err != nil {
		return err
	}

	if err := os.RemoveAll(destDir); err != nil {
		return err
	}
	if err := os.Rename(jdkRoot, destDir); err != nil {
		return err
	}
	if _, err := os.Stat(config.JavaExecutablePath(destDir)); err != nil {
		return fmt.Errorf("extracted JDK is missing java binary at %s", config.JavaExecutablePath(destDir))
	}
	ensureExecutablePermissions(destDir)
	return nil
}

func ensureExecutablePermissions(jdkRoot string) {
	if runtime.GOOS == "windows" {
		return
	}
	binDir := filepath.Join(jdkRoot, "bin")
	if entries, err := os.ReadDir(binDir); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			_ = os.Chmod(filepath.Join(binDir, e.Name()), 0o755)
		}
	}
	jspawn := filepath.Join(jdkRoot, "lib", "jspawnhelper")
	if info, err := os.Stat(jspawn); err == nil && !info.IsDir() {
		_ = os.Chmod(jspawn, 0o755)
	}
}

func locateJDKRoot(stageDir string) (string, error) {
	cur := stageDir
	for range 4 {
		if _, err := os.Stat(config.JavaExecutablePath(cur)); err == nil {
			return cur, nil
		}
		// macOS JDK bundle layout: <root>/Contents/Home/bin/java
		macHome := filepath.Join(cur, "Contents", "Home")
		if _, err := os.Stat(config.JavaExecutablePath(macHome)); err == nil {
			return macHome, nil
		}

		entries, err := os.ReadDir(cur)
		if err != nil {
			return "", err
		}
		var subdirs []os.DirEntry
		for _, e := range entries {
			if e.IsDir() {
				subdirs = append(subdirs, e)
			}
		}
		if len(subdirs) != 1 {
			break
		}
		cur = filepath.Join(cur, subdirs[0].Name())
	}
	return "", fmt.Errorf("could not locate JDK bin/java inside extracted archive")
}

func safeJoin(baseDir, relPath string) (string, error) {
	cleanBase := filepath.Clean(baseDir)
	target := filepath.Clean(filepath.Join(cleanBase, relPath))
	prefix := cleanBase + string(os.PathSeparator)
	if target != cleanBase && !strings.HasPrefix(target, prefix) {
		return "", fmt.Errorf("unsafe archive path %q escapes destination", relPath)
	}
	return target, nil
}

func extractZip(archivePath, destDir string) error {
	r, err := zip.OpenReader(archivePath)
	if err != nil {
		return err
	}
	defer r.Close()

	for _, f := range r.File {
		target, err := safeJoin(destDir, f.Name)
		if err != nil {
			return err
		}
		mode := f.Mode()
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if mode&os.ModeSymlink != 0 {
			rc, err := f.Open()
			if err != nil {
				return err
			}
			linkBytes, err := io.ReadAll(rc)
			rc.Close()
			if err != nil {
				return err
			}
			_ = os.Remove(target)
			if err := os.Symlink(string(linkBytes), target); err != nil {
				return err
			}
			continue
		}

		perm := mode.Perm()
		if perm == 0 {
			perm = 0o644
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
		if err != nil {
			rc.Close()
			return err
		}
		_, copyErr := io.Copy(out, rc)
		closeErr := out.Close()
		rc.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}

func extractTarGz(archivePath, destDir string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()

	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		target, err := safeJoin(destDir, hdr.Name)
		if err != nil {
			return err
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			perm := os.FileMode(hdr.Mode).Perm()
			if perm == 0 {
				perm = 0o644
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
			if err != nil {
				return err
			}
			_, copyErr := io.Copy(out, tr)
			closeErr := out.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
		case tar.TypeSymlink:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			_ = os.Remove(target)
			if err := os.Symlink(hdr.Linkname, target); err != nil {
				return err
			}
		case tar.TypeLink:
			linkTarget, err := safeJoin(destDir, hdr.Linkname)
			if err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			_ = os.Remove(target)
			if err := os.Link(linkTarget, target); err != nil {
				return err
			}
		}
	}
	return nil
}
