package provider

import (
	"context"
	"fmt"
	"net/http"
	"runtime"
	"sort"
	"strings"
	"time"

	"jdkm/internal/version"
)

// Release represents a downloadable JDK release from a remote provider.
type Release struct {
	Vendor      string
	Version     string
	Major       int
	LTS         bool
	OS          string
	Arch        string
	ArchiveType string // "zip" or "tar.gz"
	Filename    string
	DownloadURL string
	SHA256      string
	Size        int64
}

// Query specifies what remote JDK releases to search for.
type Query struct {
	Vendor  string
	Pattern string // "", "lts", "latest", "21", "21.0.5", "21.0.5+11"
	OS      string
	Arch    string
	LTSOnly bool
}

// Provider fetches available releases and download metadata for a JDK vendor.
type Provider interface {
	ListReleases(ctx context.Context, q Query) ([]Release, error)
	ResolveRelease(ctx context.Context, q Query) (Release, error)
}

// Manager routes queries to the appropriate provider based on vendor.
type Manager struct {
	client   *http.Client
	adoptium *AdoptiumProvider
	foojay   *FoojayProvider
}

// NewHTTPClient returns a configured HTTP client for downloads (longer timeout).
func NewHTTPClient() *http.Client {
	return &http.Client{Timeout: 20 * time.Minute}
}

// NewManager creates a provider Manager with default HTTP timeouts.
func NewManager() *Manager {
	client := &http.Client{Timeout: 30 * time.Second}
	return &Manager{
		client:   client,
		adoptium: NewAdoptiumProvider(client),
		foojay:   NewFoojayProvider(client),
	}
}

// DefaultOS maps runtime.GOOS to provider OS naming ("windows", "linux", "mac").
func DefaultOS() string {
	switch runtime.GOOS {
	case "darwin":
		return "mac"
	case "windows":
		return "windows"
	default:
		return "linux"
	}
}

// NormalizeOS normalizes user-supplied OS flags.
func NormalizeOS(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "auto":
		return DefaultOS()
	case "darwin", "macos", "osx", "mac":
		return "mac"
	case "win", "win32", "win64", "windows":
		return "windows"
	default:
		return strings.ToLower(strings.TrimSpace(raw))
	}
}

// DefaultArch maps runtime.GOARCH to provider architecture naming ("x64", "aarch64", etc.).
func DefaultArch() string {
	switch runtime.GOARCH {
	case "amd64":
		return "x64"
	case "arm64":
		return "aarch64"
	case "386":
		return "x32"
	default:
		return runtime.GOARCH
	}
}

// NormalizeArch normalizes user-supplied architecture flags.
func NormalizeArch(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "auto":
		return DefaultArch()
	case "amd64", "x86_64", "x64":
		return "x64"
	case "arm64", "aarch64":
		return "aarch64"
	case "386", "x86", "x32":
		return "x32"
	default:
		return strings.ToLower(strings.TrimSpace(raw))
	}
}

func (m *Manager) providerFor(vendor string) (version.VendorInfo, Provider, error) {
	if vendor == "" {
		vendor = "temurin"
	}
	info, ok := version.NormalizeVendor(vendor)
	if !ok {
		return version.VendorInfo{}, nil, fmt.Errorf("unsupported vendor %q (run 'jdkm vendors' to see supported distributions)", vendor)
	}
	if info.Provider == "adoptium" {
		return info, m.adoptium, nil
	}
	return info, m.foojay, nil
}

// ListReleases lists matching remote releases for the given query.
func (m *Manager) ListReleases(ctx context.Context, q Query) ([]Release, error) {
	info, p, err := m.providerFor(q.Vendor)
	if err != nil {
		return nil, err
	}
	q.Vendor = info.Canonical
	q.OS = NormalizeOS(q.OS)
	q.Arch = NormalizeArch(q.Arch)

	releases, err := p.ListReleases(ctx, q)
	if err != nil {
		return nil, err
	}
	sort.Slice(releases, func(i, j int) bool {
		return version.Compare(releases[i].Version, releases[j].Version) > 0
	})
	return releases, nil
}

// ResolveRelease picks the best matching downloadable release for installation.
func (m *Manager) ResolveRelease(ctx context.Context, q Query) (Release, error) {
	info, p, err := m.providerFor(q.Vendor)
	if err != nil {
		return Release{}, err
	}
	q.Vendor = info.Canonical
	q.OS = NormalizeOS(q.OS)
	q.Arch = NormalizeArch(q.Arch)
	return p.ResolveRelease(ctx, q)
}
