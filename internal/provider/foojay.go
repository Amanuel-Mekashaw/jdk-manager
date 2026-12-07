package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"

	"jdkm/internal/version"
)

const foojayBaseURL = "https://api.foojay.io/disco/v3.0"

// FoojayProvider queries multi-vendor JDK packages via the Foojay Disco API v3.
type FoojayProvider struct {
	client  *http.Client
	baseURL string
}

// NewFoojayProvider creates a FoojayProvider.
func NewFoojayProvider(client *http.Client) *FoojayProvider {
	base := strings.TrimRight(strings.TrimSpace(os.Getenv("JDKM_FOOJAY_API")), "/")
	if base == "" {
		base = foojayBaseURL
	}
	return &FoojayProvider{
		client:  client,
		baseURL: base,
	}
}

type foojayPackagesResponse struct {
	Result []foojayPackage `json:"result"`
}

type foojayPackage struct {
	ID            string `json:"id"`
	ArchiveType   string `json:"archive_type"`
	Distribution  string `json:"distribution"`
	MajorVersion  int    `json:"major_version"`
	JavaVersion   string `json:"java_version"`
	Filename      string `json:"filename"`
	TermOfSupport string `json:"term_of_support"`
	JavaFXBundled bool   `json:"javafx_bundled"`
	OS            string `json:"operating_system"`
	Arch          string `json:"architecture"`
	Links         struct {
		PkgInfoURI string `json:"pkg_info_uri"`
	} `json:"links"`
}

type foojayPkgInfoResponse struct {
	Result []struct {
		Filename          string `json:"filename"`
		DirectDownloadURI string `json:"direct_download_uri"`
		Checksum          string `json:"checksum"`
		ChecksumType      string `json:"checksum_type"`
		Size              int64  `json:"size"`
	} `json:"result"`
}

func (f *FoojayProvider) queryPackages(ctx context.Context, info version.VendorInfo, q Query, latestMode string) ([]foojayPackage, error) {
	params := url.Values{}
	params.Set("distribution", info.FoojayName)
	params.Set("architecture", q.Arch)
	params.Set("operating_system", foojayOS(q.OS))
	params.Set("package_type", "jdk")
	params.Set("release_status", "ga")
	params.Set("directly_downloadable", "true")
	params.Set("javafx_bundled", "false")
	if latestMode != "" {
		params.Set("latest", latestMode)
	}
	if q.OS == "windows" {
		params.Set("archive_type", "zip")
	} else {
		params.Set("archive_type", "tar.gz")
	}
	if q.OS == "linux" {
		libc := q.LibC
		if libc == "" {
			libc = "glibc"
		}
		params.Set("lib_c_type", libc)
	}

	if q.Pattern != "" && !strings.EqualFold(q.Pattern, "lts") && !strings.EqualFold(q.Pattern, "latest") {
		p := version.Parse(q.Pattern)
		if p.Valid && p.Major > 0 {
			params.Set("version", strconv.Itoa(p.Major))
		}
	}
	if q.LTSOnly || strings.EqualFold(q.Pattern, "lts") {
		params.Set("term_of_support", "lts")
	}

	endpoint := f.baseURL + "/packages?" + params.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := f.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("foojay packages request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("foojay API returned HTTP %d", resp.StatusCode)
	}

	var out foojayPackagesResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return out.Result, nil
}

func foojayOS(osName string) string {
	switch osName {
	case "mac":
		return "macos"
	default:
		return osName
	}
}

func (f *FoojayProvider) fetchPkgInfo(ctx context.Context, pkgInfoURI string) (directURL, sha256 string, size int64, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pkgInfoURI, nil)
	if err != nil {
		return "", "", 0, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := f.client.Do(req)
	if err != nil {
		return "", "", 0, fmt.Errorf("foojay pkg_info request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", 0, fmt.Errorf("foojay pkg_info API returned HTTP %d", resp.StatusCode)
	}
	var out foojayPkgInfoResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", "", 0, err
	}
	if len(out.Result) == 0 || out.Result[0].DirectDownloadURI == "" {
		return "", "", 0, fmt.Errorf("foojay pkg_info returned no download URI")
	}
	r := out.Result[0]
	var sum string
	if strings.EqualFold(r.ChecksumType, "sha256") {
		sum = strings.ToLower(r.Checksum)
	}
	return r.DirectDownloadURI, sum, r.Size, nil
}

func (f *FoojayProvider) ListReleases(ctx context.Context, q Query) ([]Release, error) {
	info, ok := version.NormalizeVendor(q.Vendor)
	if !ok {
		return nil, fmt.Errorf("unknown vendor %q", q.Vendor)
	}

	latestMode := "available"
	if q.Pattern != "" && !strings.EqualFold(q.Pattern, "lts") && !strings.EqualFold(q.Pattern, "latest") {
		latestMode = "all_of_version"
	}

	pkgs, err := f.queryPackages(ctx, info, q, latestMode)
	if err != nil {
		return nil, err
	}

	seen := make(map[string]bool)
	var releases []Release
	for _, pkg := range pkgs {
		ver := strings.TrimSpace(pkg.JavaVersion)
		if ver == "" {
			continue
		}
		if q.Pattern != "" && !strings.EqualFold(q.Pattern, "lts") && !strings.EqualFold(q.Pattern, "latest") {
			if !version.Matches(ver, q.Pattern) {
				continue
			}
		}
		if seen[ver] {
			continue
		}
		seen[ver] = true
		releases = append(releases, Release{
			Vendor:      info.Canonical,
			Version:     ver,
			Major:       pkg.MajorVersion,
			LTS:         strings.EqualFold(pkg.TermOfSupport, "lts"),
			OS:          q.OS,
			Arch:        q.Arch,
			ArchiveType: pkg.ArchiveType,
			Filename:    pkg.Filename,
			DownloadURL: pkg.Links.PkgInfoURI,
		})
	}
	return releases, nil
}

func (f *FoojayProvider) ResolveRelease(ctx context.Context, q Query) (Release, error) {
	info, ok := version.NormalizeVendor(q.Vendor)
	if !ok {
		return Release{}, fmt.Errorf("unknown vendor %q", q.Vendor)
	}

	latestMode := "all_of_version"
	if q.Pattern == "" || strings.EqualFold(q.Pattern, "lts") || strings.EqualFold(q.Pattern, "latest") {
		latestMode = "available"
	}

	pkgs, err := f.queryPackages(ctx, info, q, latestMode)
	if err != nil {
		return Release{}, err
	}

	var matched []foojayPackage
	for _, pkg := range pkgs {
		ver := strings.TrimSpace(pkg.JavaVersion)
		if ver == "" || pkg.Links.PkgInfoURI == "" {
			continue
		}
		if q.Pattern != "" && !strings.EqualFold(q.Pattern, "lts") && !strings.EqualFold(q.Pattern, "latest") {
			if !version.Matches(ver, q.Pattern) {
				continue
			}
		}
		matched = append(matched, pkg)
	}

	if len(matched) == 0 {
		return Release{}, fmt.Errorf("no %s JDK release found matching %q for %s/%s", info.Canonical, q.Pattern, q.OS, q.Arch)
	}

	best := matched[0]
	for _, p := range matched[1:] {
		if version.Compare(p.JavaVersion, best.JavaVersion) > 0 {
			best = p
		}
	}

	dlURL, sha256, size, err := f.fetchPkgInfo(ctx, best.Links.PkgInfoURI)
	if err != nil {
		return Release{}, err
	}

	return Release{
		Vendor:      info.Canonical,
		Version:     strings.TrimSpace(best.JavaVersion),
		Major:       best.MajorVersion,
		LTS:         strings.EqualFold(best.TermOfSupport, "lts"),
		OS:          q.OS,
		Arch:        q.Arch,
		ArchiveType: best.ArchiveType,
		Filename:    best.Filename,
		DownloadURL: dlURL,
		SHA256:      sha256,
		Size:        size,
	}, nil
}
