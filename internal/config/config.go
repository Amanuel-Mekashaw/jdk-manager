package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

const (
	DefaultVendor = "temurin"
)

// Config holds user preferences persisted in config.json.
type Config struct {
	DefaultVendor string `json:"default_vendor"`
}

// InstalledJDK represents a JDK installed under jdkm's versions directory.
type InstalledJDK struct {
	Vendor  string
	Version string
	Path    string
	Linked  bool
}

// ID returns the canonical "vendor@version" identifier.
func (j InstalledJDK) ID() string {
	return j.Vendor + "@" + j.Version
}

// JavaExe returns the full path to the java binary inside this JDK.
func (j InstalledJDK) JavaExe() string {
	return JavaExecutablePath(j.Path)
}

// JavaExecutablePath returns the expected path to java(.exe) inside a JDK home.
func JavaExecutablePath(jdkHome string) string {
	name := "java"
	if runtime.GOOS == "windows" {
		name = "java.exe"
	}
	return filepath.Join(jdkHome, "bin", name)
}

// Store manages jdkm's on-disk directories, config, and aliases.
type Store struct {
	HomeDir     string
	VersionsDir string
	CurrentLink string
	CacheDir    string
	AliasesPath string
	ConfigPath  string
}

// NewStore resolves jdkm's home directory and constructs a Store.
func NewStore(homeOverride string) (*Store, error) {
	home := strings.TrimSpace(homeOverride)
	if home == "" {
		home = strings.TrimSpace(os.Getenv("JDKM_HOME"))
	}
	if home == "" {
		resolved, err := defaultHomeDir()
		if err != nil {
			return nil, err
		}
		home = resolved
	}
	home = filepath.Clean(home)
	return &Store{
		HomeDir:     home,
		VersionsDir: filepath.Join(home, "versions"),
		CurrentLink: filepath.Join(home, "current"),
		CacheDir:    filepath.Join(home, "cache"),
		AliasesPath: filepath.Join(home, "aliases.json"),
		ConfigPath:  filepath.Join(home, "config.json"),
	}, nil
}

func defaultHomeDir() (string, error) {
	if runtime.GOOS == "windows" {
		if localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localAppData != "" {
			return filepath.Join(localAppData, "jdkm"), nil
		}
	} else {
		if xdg := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); xdg != "" {
			return filepath.Join(xdg, "jdkm"), nil
		}
	}
	userHome, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(userHome, ".jdkm"), nil
}

// EnsureDirs creates jdkm's required directories if missing.
func (s *Store) EnsureDirs() error {
	for _, dir := range []string{s.HomeDir, s.VersionsDir, s.CacheDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	return nil
}

// VersionDir returns the installation directory for a vendor and version.
func (s *Store) VersionDir(vendor, version string) string {
	return filepath.Join(s.VersionsDir, vendor, version)
}

// LoadConfig loads config.json or returns defaults when absent.
func (s *Store) LoadConfig() (Config, error) {
	cfg := Config{DefaultVendor: DefaultVendor}
	data, err := os.ReadFile(s.ConfigPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return cfg, nil
		}
		return cfg, err
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return cfg, nil
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return cfg, err
	}
	if cfg.DefaultVendor == "" {
		cfg.DefaultVendor = DefaultVendor
	}
	return cfg, nil
}

// SaveConfig writes config.json.
func (s *Store) SaveConfig(cfg Config) error {
	if err := s.EnsureDirs(); err != nil {
		return err
	}
	if cfg.DefaultVendor == "" {
		cfg.DefaultVendor = DefaultVendor
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.ConfigPath, append(data, '\n'), 0o644)
}

// LoadAliases reads aliases.json. Missing file returns an empty map.
func (s *Store) LoadAliases() (map[string]string, error) {
	aliases := make(map[string]string)
	data, err := os.ReadFile(s.AliasesPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return aliases, nil
		}
		return nil, err
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return aliases, nil
	}
	if err := json.Unmarshal(data, &aliases); err != nil {
		return nil, err
	}
	return aliases, nil
}

// SaveAliases persists aliases.json.
func (s *Store) SaveAliases(aliases map[string]string) error {
	if err := s.EnsureDirs(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(aliases, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.AliasesPath, append(data, '\n'), 0o644)
}

// SetAlias creates or updates an alias.
func (s *Store) SetAlias(name, target string) error {
	aliases, err := s.LoadAliases()
	if err != nil {
		return err
	}
	aliases[name] = target
	return s.SaveAliases(aliases)
}

// RemoveAlias deletes an alias if present. Returns true if it existed.
func (s *Store) RemoveAlias(name string) (bool, error) {
	aliases, err := s.LoadAliases()
	if err != nil {
		return false, err
	}
	if _, ok := aliases[name]; !ok {
		return false, nil
	}
	delete(aliases, name)
	if err := s.SaveAliases(aliases); err != nil {
		return false, err
	}
	return true, nil
}

// ListInstalled enumerates all valid JDK installations managed by jdkm.
func (s *Store) ListInstalled() ([]InstalledJDK, error) {
	vendorEntries, err := os.ReadDir(s.VersionsDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}

	var result []InstalledJDK
	for _, vEntry := range vendorEntries {
		if !vEntry.IsDir() {
			continue
		}
		vendor := vEntry.Name()
		vendorDir := filepath.Join(s.VersionsDir, vendor)
		verEntries, err := os.ReadDir(vendorDir)
		if err != nil {
			continue
		}
		for _, verEntry := range verEntries {
			verPath := filepath.Join(vendorDir, verEntry.Name())
			info, err := os.Stat(verPath)
			if err != nil || !info.IsDir() {
				continue
			}
			if _, err := os.Stat(JavaExecutablePath(verPath)); err == nil {
				_, readlinkErr := os.Readlink(verPath)
				result = append(result, InstalledJDK{
					Vendor:  vendor,
					Version: verEntry.Name(),
					Path:    verPath,
					Linked:  readlinkErr == nil,
				})
			}
		}
	}

	sort.Slice(result, func(i, j int) bool {
		if result[i].Vendor != result[j].Vendor {
			return result[i].Vendor < result[j].Vendor
		}
		return result[i].Version < result[j].Version
	})
	return result, nil
}
