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

const adoptiumBaseURL = "https://api.adoptium.net/v3"

// AdoptiumProvider queries Eclipse Temurin releases from Adoptium API v3.
type AdoptiumProvider struct {
	client  *http.Client
	baseURL string
}

// NewAdoptiumProvider creates an AdoptiumProvider.
func NewAdoptiumProvider(client *http.Client) *AdoptiumProvider {
	base := strings.TrimRight(strings.TrimSpace(os.Getenv("JDKM_ADOPTIUM_API")), "/")
	if base == "" {
		base = adoptiumBaseURL
	}
	return &AdoptiumProvider{
		client:  client,
		baseURL: base,
	}
}

type adoptiumAvailableReleases struct {
	AvailableLTSReleases     []int `json:"available_lts_releases"`
	AvailableReleases        []int `json:"available_releases"`
	MostRecentLTS            int   `json:"most_recent_lts"`
	MostRecentFeatureRelease int   `json:"most_recent_feature_release"`
}

type adoptiumRelease struct {
	ReleaseName string `json:"release_name"`
	VersionData struct {
		Major  int    `json:"major"`
		Semver string `json:"semver"`
	} `json:"version_data"`
	Binaries []struct {
		Architecture string `json:"architecture"`
		OS           string `json:"os"`
		ImageType    string `json:"image_type"`
		Package      struct {
			Name     string `json:"name"`
			Link     string `json:"link"`
			Checksum string `json:"checksum"`
			Size     int64  `json:"size"`
		} `json:"package"`
	} `json:"binaries"`
}

func (a *AdoptiumProvider) availableReleases(ctx context.Context) (adoptiumAvailableReleases, error) {
	var out adoptiumAvailableReleases
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.baseURL+"/info/available_releases", nil)
	if err != nil {
		return out, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := a.client.Do(req)
	if err != nil {
		return out, fmt.Errorf("adoptium available_releases request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return out, fmt.Errorf("adoptium API returned HTTP %d", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return out, err
	}
	return out, nil
}

func adoptiumOS(q Query) string {
	if q.OS == "linux" && q.LibC == "musl" {
		return "alpine-linux"
	}
	return q.OS
}

func (a *AdoptiumProvider) featureReleases(ctx context.Context, major int, osName, arch string, pageSize int) ([]adoptiumRelease, error) {
	params := url.Values{}
	params.Set("architecture", arch)
	params.Set("heap_size", "normal")
	params.Set("image_type", "jdk")
	params.Set("os", osName)
	params.Set("page", "0")
	params.Set("page_size", strconv.Itoa(pageSize))
	params.Set("sort_method", "DEFAULT")
	params.Set("sort_order", "DESC")
	params.Set("vendor", "eclipse")

	endpoint := fmt.Sprintf("%s/assets/feature_releases/%d/ga?%s", a.baseURL, major, params.Encode())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := a.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("adoptium feature_releases request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("adoptium API returned HTTP %d", resp.StatusCode)
	}
	var out []adoptiumRelease
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

func (a *AdoptiumProvider) ListReleases(ctx context.Context, q Query) ([]Release, error) {
	avail, err := a.availableReleases(ctx)
	if err != nil {
		return nil, err
	}

	ltsSet := make(map[int]bool, len(avail.AvailableLTSReleases))
	for _, m := range avail.AvailableLTSReleases {
		ltsSet[m] = true
	}

	majors, err := selectMajors(q, avail)
	if err != nil {
		return nil, err
	}

	var releases []Release
	pageSize := 10
	if len(majors) > 3 {
		pageSize = 3
	}
	for _, maj := range majors {
		apiOS := adoptiumOS(q)
		items, err := a.featureReleases(ctx, maj, apiOS, q.Arch, pageSize)
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			rel, ok := toAdoptiumRelease(item, apiOS, q.Arch, ltsSet[maj])
			if !ok {
				continue
			}
			if q.Pattern != "" && q.Pattern != "lts" && q.Pattern != "latest" {
				if !version.Matches(rel.Version, q.Pattern) {
					continue
				}
			}
			releases = append(releases, rel)
		}
	}
	return releases, nil
}

func (a *AdoptiumProvider) ResolveRelease(ctx context.Context, q Query) (Release, error) {
	avail, err := a.availableReleases(ctx)
	if err != nil {
		return Release{}, err
	}
	ltsSet := make(map[int]bool, len(avail.AvailableLTSReleases))
	for _, m := range avail.AvailableLTSReleases {
		ltsSet[m] = true
	}

	var major int
	switch {
	case q.LTSOnly || strings.EqualFold(q.Pattern, "lts"):
		major = avail.MostRecentLTS
	case q.Pattern == "" || strings.EqualFold(q.Pattern, "latest"):
		major = avail.MostRecentFeatureRelease
	default:
		parsed := version.Parse(q.Pattern)
		if !parsed.Valid || parsed.Major <= 0 {
			return Release{}, fmt.Errorf("invalid JDK version %q", q.Pattern)
		}
		major = parsed.Major
	}

	apiOS := adoptiumOS(q)
	items, err := a.featureReleases(ctx, major, apiOS, q.Arch, 20)
	if err != nil {
		return Release{}, err
	}
	var candidates []Release
	for _, item := range items {
		rel, ok := toAdoptiumRelease(item, apiOS, q.Arch, ltsSet[major])
		if !ok {
			continue
		}
		if q.Pattern != "" && !strings.EqualFold(q.Pattern, "lts") && !strings.EqualFold(q.Pattern, "latest") {
			if !version.Matches(rel.Version, q.Pattern) {
				continue
			}
		}
		candidates = append(candidates, rel)
	}
	if len(candidates) == 0 {
		return Release{}, fmt.Errorf("no %s JDK release found matching %q for %s/%s", q.Vendor, q.Pattern, q.OS, q.Arch)
	}
	best := candidates[0]
	for _, c := range candidates[1:] {
		if version.Compare(c.Version, best.Version) > 0 {
			best = c
		}
	}
	return best, nil
}

func selectMajors(q Query, avail adoptiumAvailableReleases) ([]int, error) {
	if q.Pattern != "" && !strings.EqualFold(q.Pattern, "lts") && !strings.EqualFold(q.Pattern, "latest") {
		p := version.Parse(q.Pattern)
		if p.Valid && p.Major > 0 {
			return []int{p.Major}, nil
		}
		return nil, fmt.Errorf("invalid version pattern %q", q.Pattern)
	}
	if q.LTSOnly || strings.EqualFold(q.Pattern, "lts") {
		out := append([]int(nil), avail.AvailableLTSReleases...)
		return reverseInts(out), nil
	}
	if strings.EqualFold(q.Pattern, "latest") {
		return []int{avail.MostRecentFeatureRelease}, nil
	}
	// Default ls-remote: show LTS + recent feature releases without hammering the API.
	seen := make(map[int]bool)
	var majors []int
	for _, m := range avail.AvailableLTSReleases {
		if !seen[m] {
			seen[m] = true
			majors = append(majors, m)
		}
	}
	if len(avail.AvailableReleases) > 0 {
		start := len(avail.AvailableReleases) - 3
		if start < 0 {
			start = 0
		}
		for _, m := range avail.AvailableReleases[start:] {
			if !seen[m] {
				seen[m] = true
				majors = append(majors, m)
			}
		}
	}
	return reverseInts(majors), nil
}

func reverseInts(in []int) []int {
	for i, j := 0, len(in)-1; i < j; i, j = i+1, j-1 {
		in[i], in[j] = in[j], in[i]
	}
	return in
}

func toAdoptiumRelease(item adoptiumRelease, osName, arch string, isLTS bool) (Release, bool) {
	for _, b := range item.Binaries {
		if b.ImageType != "jdk" || b.Package.Link == "" {
			continue
		}
		archiveType := detectArchiveType(b.Package.Name, b.Package.Link)
		ver := normalizeAdoptiumVersion(item.ReleaseName, item.VersionData.Semver)
		return Release{
			Vendor:      "temurin",
			Version:     ver,
			Major:       item.VersionData.Major,
			LTS:         isLTS,
			OS:          osName,
			Arch:        arch,
			ArchiveType: archiveType,
			Filename:    b.Package.Name,
			DownloadURL: b.Package.Link,
			SHA256:      strings.ToLower(b.Package.Checksum),
			Size:        b.Package.Size,
		}, true
	}
	return Release{}, false
}

func normalizeAdoptiumVersion(releaseName, semver string) string {
	name := strings.TrimSpace(releaseName)
	name = strings.TrimPrefix(name, "jdk-")
	name = strings.TrimPrefix(name, "jdk")
	if name != "" {
		return name
	}
	return strings.TrimSpace(semver)
}

func detectArchiveType(filename, link string) string {
	lower := strings.ToLower(filename + " " + link)
	if strings.Contains(lower, ".zip") {
		return "zip"
	}
	return "tar.gz"
}
