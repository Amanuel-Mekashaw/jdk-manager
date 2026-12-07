package localjdk

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"jdkm/internal/config"
	"jdkm/internal/link"
	"jdkm/internal/version"
)

// DiscoveredJDK describes a pre-installed JDK found on the host machine.
type DiscoveredJDK struct {
	Vendor  string
	Version string
	Path    string
	Source  string
}

// ProbeJDK inspects a candidate directory and returns its canonical vendor and version.
// Automatically unwraps macOS Contents/Home if a .jdk bundle root is passed.
func ProbeJDK(dir string) (resolvedHome, vendor, ver string, ok bool) {
	clean := filepath.Clean(dir)
	if macHome := filepath.Join(clean, "Contents", "Home"); dirExists(macHome) {
		if _, err := os.Stat(config.JavaExecutablePath(macHome)); err == nil {
			clean = macHome
		}
	}
	javaExe := config.JavaExecutablePath(clean)
	if info, err := os.Stat(javaExe); err != nil || info.IsDir() {
		return "", "", "", false
	}

	if v, verStr, found := parseReleaseFile(filepath.Join(clean, "release")); found {
		return clean, v, verStr, true
	}

	if v, verStr, _, found := probeJavaBinary(javaExe); found {
		return clean, v, verStr, true
	}
	return clean, "local", filepath.Base(clean), true
}

// ResolveJavaHomeFromExe determines the real JAVA_HOME for a java executable,
// falling back to `java -XshowSettings:properties -version` when the binary is a shim.
func ResolveJavaHomeFromExe(javaExe string) (string, error) {
	resolved, err := filepath.EvalSymlinks(javaExe)
	if err != nil {
		resolved = javaExe
	}
	candidate := filepath.Dir(filepath.Dir(resolved))
	if _, err := os.Stat(filepath.Join(candidate, "release")); err == nil {
		return filepath.Clean(candidate), nil
	}
	if dirExists(filepath.Join(candidate, "lib")) && dirExists(filepath.Join(candidate, "bin")) {
		return filepath.Clean(candidate), nil
	}

	_, _, javaHome, ok := probeJavaBinary(javaExe)
	if ok && javaHome != "" {
		return filepath.Clean(javaHome), nil
	}
	return filepath.Clean(candidate), nil
}

// Scan searches standard OS locations, IDE directories, Scoop/SDKMAN, and PATH
// for pre-installed JDKs outside jdkmHome.
func Scan(jdkmHome string) []DiscoveredJDK {
	type rootSource struct {
		glob   string
		source string
	}

	var patterns []rootSource
	userHome, _ := os.UserHomeDir()

	switch runtime.GOOS {
	case "windows":
		progFiles := os.Getenv("ProgramFiles")
		if progFiles == "" {
			progFiles = `C:\Program Files`
		}
		for _, sub := range []string{
			"Java", "Eclipse Adoptium", "AdoptOpenJDK", "Microsoft",
			"Amazon Corretto", "Zulu", "BellSoft", "SapMachine", "Semeru",
		} {
			patterns = append(patterns, rootSource{filepath.Join(progFiles, sub, "*"), "standard"})
		}
		if userHome != "" {
			patterns = append(patterns, rootSource{filepath.Join(userHome, ".jdks", "*"), "ide"})
		}
		for _, sr := range scoopRoots(userHome) {
			patterns = append(patterns, rootSource{filepath.Join(sr, "apps", "*", "*"), "scoop"})
		}
	case "darwin":
		patterns = append(patterns,
			rootSource{"/Library/Java/JavaVirtualMachines/*", "standard"},
			rootSource{"/opt/homebrew/opt/*/libexec/openjdk.jdk", "homebrew"},
			rootSource{"/usr/local/opt/*/libexec/openjdk.jdk", "homebrew"},
		)
		if userHome != "" {
			patterns = append(patterns,
				rootSource{filepath.Join(userHome, "Library/Java/JavaVirtualMachines/*"), "standard"},
				rootSource{filepath.Join(userHome, ".sdkman/candidates/java/*"), "sdkman"},
				rootSource{filepath.Join(userHome, ".jdks/*"), "ide"},
			)
		}
	default:
		patterns = append(patterns,
			rootSource{"/usr/lib/jvm/*", "standard"},
			rootSource{"/usr/java/*", "standard"},
			rootSource{"/opt/jdk*", "standard"},
			rootSource{"/opt/java*", "standard"},
		)
		if userHome != "" {
			patterns = append(patterns,
				rootSource{filepath.Join(userHome, ".sdkman/candidates/java/*"), "sdkman"},
				rootSource{filepath.Join(userHome, ".jdks/*"), "ide"},
			)
		}
	}

	homePrefix := strings.ToLower(filepath.Clean(jdkmHome) + string(os.PathSeparator))
	seen := make(map[string]bool)
	var out []DiscoveredJDK

	addCandidate := func(dir, source string) {
		resolved, vendor, ver, ok := ProbeJDK(dir)
		if !ok {
			return
		}
		resolved = resolveRealDir(resolved)
		lower := strings.ToLower(resolved)
		if jdkmHome != "" && (strings.HasPrefix(lower, homePrefix) || lower == strings.ToLower(filepath.Clean(jdkmHome))) {
			return
		}
		if seen[lower] {
			return
		}
		seen[lower] = true
		out = append(out, DiscoveredJDK{
			Vendor:  vendor,
			Version: ver,
			Path:    resolved,
			Source:  source,
		})
	}

	for _, pat := range patterns {
		matches, err := filepath.Glob(pat.glob)
		if err != nil {
			continue
		}
		for _, m := range matches {
			if pat.source == "scoop" {
				if strings.EqualFold(filepath.Base(m), "current") {
					continue
				}
				// Require javac.exe so JRE-only tools inside Scoop aren't treated as JDKs.
				if _, err := os.Stat(filepath.Join(m, "bin", "javac.exe")); err != nil {
					continue
				}
			}
			addCandidate(m, pat.source)
		}
	}

	// Also check JAVA_HOME and PATH.
	if jh := strings.TrimSpace(os.Getenv("JAVA_HOME")); jh != "" {
		addCandidate(jh, "env")
	}
	exeName := "java"
	if runtime.GOOS == "windows" {
		exeName = "java.exe"
	}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if dir == "" {
			continue
		}
		exe := filepath.Join(dir, exeName)
		if info, err := os.Stat(exe); err == nil && !info.IsDir() {
			if jh, err := ResolveJavaHomeFromExe(exe); err == nil {
				addCandidate(jh, "path")
			}
		}
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].Vendor != out[j].Vendor {
			return out[i].Vendor < out[j].Vendor
		}
		return version.Compare(out[i].Version, out[j].Version) > 0
	})
	return out
}

// Adopt registers an existing local JDK directory into jdkm's versions store
// using a symlink (Unix) or directory junction (Windows) without copying files.
func Adopt(store *config.Store, sourcePath, customSpec string) (config.InstalledJDK, error) {
	resolvedHome, probedVendor, probedVer, ok := ProbeJDK(sourcePath)
	if !ok {
		return config.InstalledJDK{}, fmt.Errorf("%q is not a valid JDK directory (missing bin/java)", sourcePath)
	}

	vendor := probedVendor
	ver := probedVer
	if strings.TrimSpace(customSpec) != "" {
		spec := version.ParseSpec(customSpec, probedVendor)
		vendor = spec.Vendor
		if spec.Query != "" && spec.Query != "latest" && spec.Query != "lts" {
			ver = spec.Query
		}
	}

	destDir := store.VersionDir(vendor, ver)
	if _, err := os.Lstat(destDir); err == nil {
		return config.InstalledJDK{}, fmt.Errorf("%s@%s already exists at %s", vendor, ver, destDir)
	}
	if err := os.MkdirAll(filepath.Dir(destDir), 0o755); err != nil {
		return config.InstalledJDK{}, err
	}
	if err := link.SetCurrent(destDir, resolvedHome); err != nil {
		return config.InstalledJDK{}, err
	}

	return config.InstalledJDK{
		Vendor:  vendor,
		Version: ver,
		Path:    destDir,
		Linked:  true,
	}, nil
}

func parseReleaseFile(path string) (vendor, ver string, ok bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", "", false
	}
	props := make(map[string]string)
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, hasEq := strings.Cut(line, "=")
		if !hasEq {
			continue
		}
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		props[strings.TrimSpace(k)] = v
	}

	ver = props["JAVA_VERSION"]
	if ver == "" {
		return "", "", false
	}
	vendor = classifyVendor(props["IMPLEMENTOR"], props["IMPLEMENTOR_VERSION"], props["GRAALVM_VERSION"])
	if vendor == "" {
		vendor = "local"
	}
	return vendor, ver, true
}

func probeJavaBinary(javaExe string) (vendor, ver, javaHome string, ok bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, javaExe, "-XshowSettings:properties", "-version")
	out, err := cmd.CombinedOutput()
	if err != nil && len(out) == 0 {
		return "", "", "", false
	}
	var rawVendor string
	for _, line := range strings.Split(string(out), "\n") {
		k, v, hasEq := strings.Cut(line, "=")
		if !hasEq {
			continue
		}
		key := strings.TrimSpace(k)
		val := strings.TrimSpace(v)
		switch key {
		case "java.version":
			ver = val
		case "java.vendor":
			rawVendor = val
		case "java.home":
			javaHome = val
		}
	}
	if ver == "" {
		return "", "", "", false
	}
	vendor = classifyVendor(rawVendor, "", "")
	if vendor == "" {
		vendor = "local"
	}
	return vendor, ver, javaHome, true
}

func classifyVendor(implementor, implVer, graalVer string) string {
	combined := strings.ToLower(implementor + " " + implVer + " " + graalVer)
	switch {
	case strings.Contains(combined, "graal"):
		return "graalvm"
	case strings.Contains(combined, "adoptium"), strings.Contains(combined, "temurin"), strings.Contains(combined, "adoptopenjdk"):
		return "temurin"
	case strings.Contains(combined, "amazon"), strings.Contains(combined, "corretto"):
		return "corretto"
	case strings.Contains(combined, "azul"), strings.Contains(combined, "zulu"):
		return "zulu"
	case strings.Contains(combined, "microsoft"):
		return "microsoft"
	case strings.Contains(combined, "bellsoft"), strings.Contains(combined, "liberica"):
		return "liberica"
	case strings.Contains(combined, "sap"):
		return "sapmachine"
	case strings.Contains(combined, "ibm"), strings.Contains(combined, "semeru"):
		return "semeru"
	case strings.Contains(combined, "alibaba"), strings.Contains(combined, "dragonwell"):
		return "dragonwell"
	case strings.Contains(combined, "oracle"):
		return "oracle"
	default:
		return "local"
	}
}

func resolveRealDir(dir string) string {
	cur := filepath.Clean(dir)
	for range 5 {
		target, err := link.ReadCurrentTarget(cur)
		if err != nil || target == "" || strings.EqualFold(target, cur) {
			break
		}
		cur = target
	}
	if eval, err := filepath.EvalSymlinks(cur); err == nil {
		cur = filepath.Clean(eval)
	}
	return cur
}

func dirExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

func scoopRoots(userHome string) []string {
	var candidates []string
	if v := strings.TrimSpace(os.Getenv("SCOOP")); v != "" {
		candidates = append(candidates, v)
	}
	if v := strings.TrimSpace(os.Getenv("SCOOP_GLOBAL")); v != "" {
		candidates = append(candidates, v)
	}
	if userHome != "" {
		candidates = append(candidates, filepath.Join(userHome, "scoop"))
		cfgPath := filepath.Join(userHome, ".config", "scoop", "config.json")
		if data, err := os.ReadFile(cfgPath); err == nil {
			var cfg struct {
				RootPath   string `json:"root_path"`
				GlobalPath string `json:"global_path"`
			}
			if json.Unmarshal(data, &cfg) == nil {
				if cfg.RootPath != "" {
					candidates = append(candidates, cfg.RootPath)
				}
				if cfg.GlobalPath != "" {
					candidates = append(candidates, cfg.GlobalPath)
				}
			}
		}
	}
	progData := strings.TrimSpace(os.Getenv("ProgramData"))
	if progData == "" {
		progData = `C:\ProgramData`
	}
	candidates = append(candidates, filepath.Join(progData, "scoop"))

	seen := make(map[string]bool)
	var out []string
	for _, c := range candidates {
		clean := filepath.Clean(c)
		key := strings.ToLower(clean)
		if seen[key] {
			continue
		}
		seen[key] = true
		if dirExists(filepath.Join(clean, "apps")) {
			out = append(out, clean)
		}
	}
	return out
}
