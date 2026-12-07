package version

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// VendorInfo describes a supported JDK distribution.
type VendorInfo struct {
	Canonical   string
	DisplayName string
	Provider    string // "adoptium" or "foojay"
	FoojayName  string
	Aliases     []string
}

var SupportedVendors = []VendorInfo{
	{
		Canonical:   "temurin",
		DisplayName: "Eclipse Temurin (Adoptium)",
		Provider:    "adoptium",
		FoojayName:  "temurin",
		Aliases:     []string{"temurin", "adoptium", "eclipse"},
	},
	{
		Canonical:   "corretto",
		DisplayName: "Amazon Corretto",
		Provider:    "foojay",
		FoojayName:  "corretto",
		Aliases:     []string{"corretto", "amazon"},
	},
	{
		Canonical:   "zulu",
		DisplayName: "Azul Zulu",
		Provider:    "foojay",
		FoojayName:  "zulu",
		Aliases:     []string{"zulu", "azul"},
	},
	{
		Canonical:   "graalvm",
		DisplayName: "GraalVM Community",
		Provider:    "foojay",
		FoojayName:  "graalvm_community",
		Aliases:     []string{"graalvm", "graal", "graalvm_community"},
	},
	{
		Canonical:   "microsoft",
		DisplayName: "Microsoft Build of OpenJDK",
		Provider:    "foojay",
		FoojayName:  "microsoft",
		Aliases:     []string{"microsoft", "ms"},
	},
	{
		Canonical:   "liberica",
		DisplayName: "BellSoft Liberica",
		Provider:    "foojay",
		FoojayName:  "liberica",
		Aliases:     []string{"liberica", "bellsoft"},
	},
	{
		Canonical:   "sapmachine",
		DisplayName: "SAP SapMachine",
		Provider:    "foojay",
		FoojayName:  "sapmachine",
		Aliases:     []string{"sapmachine", "sap"},
	},
	{
		Canonical:   "semeru",
		DisplayName: "IBM Semeru (OpenJ9)",
		Provider:    "foojay",
		FoojayName:  "semeru",
		Aliases:     []string{"semeru", "ibm"},
	},
	{
		Canonical:   "oracle",
		DisplayName: "Oracle OpenJDK",
		Provider:    "foojay",
		FoojayName:  "oracle_open_jdk",
		Aliases:     []string{"oracle", "oracle_open_jdk", "openjdk"},
	},
	{
		Canonical:   "dragonwell",
		DisplayName: "Alibaba Dragonwell",
		Provider:    "foojay",
		FoojayName:  "dragonwell",
		Aliases:     []string{"dragonwell", "alibaba"},
	},
}

// NormalizeVendor resolves a vendor alias to its canonical name and info.
func NormalizeVendor(raw string) (VendorInfo, bool) {
	key := strings.ToLower(strings.TrimSpace(raw))
	for _, v := range SupportedVendors {
		if v.Canonical == key || v.FoojayName == key {
			return v, true
		}
		for _, a := range v.Aliases {
			if a == key {
				return v, true
			}
		}
	}
	return VendorInfo{}, false
}

// Spec represents a parsed user version/vendor query.
type Spec struct {
	Raw            string
	Vendor         string
	ExplicitVendor bool
	Query          string
	IsSystem       bool
	IsLTS          bool
	IsLatest       bool
}

var sdkmanSuffixVendors = map[string]string{
	"tem":     "temurin",
	"amzn":    "corretto",
	"zulu":    "zulu",
	"graal":   "graalvm",
	"graalce": "graalvm",
	"ms":      "microsoft",
	"librca":  "liberica",
	"sapmchn": "sapmachine",
	"sem":     "semeru",
	"open":    "oracle",
}

// ParseSpec parses expressions like "21", "temurin@21.0.5", "corretto@17", "temurin-21",
// "21.0.5-tem" (SDKMAN), "lts", "system".
func ParseSpec(raw string, defaultVendor string) Spec {
	trimmed := strings.TrimSpace(raw)
	if defaultVendor == "" {
		defaultVendor = "temurin"
	}
	spec := Spec{
		Raw:    trimmed,
		Vendor: defaultVendor,
	}

	lower := strings.ToLower(trimmed)
	if lower == "system" {
		spec.IsSystem = true
		spec.Query = "system"
		return spec
	}

	verPart := trimmed
	if idx := strings.IndexAny(trimmed, "@:"); idx != -1 {
		vRaw := strings.TrimSpace(trimmed[:idx])
		verPart = strings.TrimSpace(trimmed[idx+1:])
		if info, ok := NormalizeVendor(vRaw); ok {
			spec.Vendor = info.Canonical
			spec.ExplicitVendor = true
		} else if vRaw != "" {
			spec.Vendor = strings.ToLower(vRaw)
			spec.ExplicitVendor = true
		}
	} else if dashIdx := strings.IndexByte(trimmed, '-'); dashIdx != -1 {
		// Support "<vendor>-<version>" (e.g., "temurin-21.0.5") or SDKMAN "<version>-<suffix>" (e.g., "21.0.5-tem").
		left := strings.TrimSpace(trimmed[:dashIdx])
		right := strings.TrimSpace(trimmed[dashIdx+1:])
		if info, ok := NormalizeVendor(left); ok && right != "" {
			spec.Vendor = info.Canonical
			spec.ExplicitVendor = true
			verPart = right
		} else if lastDash := strings.LastIndexByte(trimmed, '-'); lastDash != -1 {
			suffix := strings.ToLower(strings.TrimSpace(trimmed[lastDash+1:]))
			if mapped, ok := sdkmanSuffixVendors[suffix]; ok {
				spec.Vendor = mapped
				spec.ExplicitVendor = true
				verPart = strings.TrimSpace(trimmed[:lastDash])
			} else if info, ok := NormalizeVendor(suffix); ok {
				spec.Vendor = info.Canonical
				spec.ExplicitVendor = true
				verPart = strings.TrimSpace(trimmed[:lastDash])
			}
		}
	}

	verLower := strings.ToLower(verPart)
	switch verLower {
	case "", "latest":
		spec.IsLatest = true
		spec.Query = "latest"
	case "lts":
		spec.IsLTS = true
		spec.Query = "lts"
	default:
		spec.Query = verPart
	}
	return spec
}

// Parsed represents numeric components of a JDK version string for sorting & matching.
type Parsed struct {
	Major int
	Minor int
	Patch int
	Extra int
	Build int
	Valid bool
}

// Parse parses JDK version strings such as "21.0.5+11", "17.0.13", "8u432-b06", "1.8.0_432".
func Parse(s string) Parsed {
	s = strings.TrimSpace(s)
	if s == "" {
		return Parsed{}
	}

	// Separate build number after '+' or '-b'
	var build int
	core := s
	if plusIdx := strings.IndexByte(core, '+'); plusIdx != -1 {
		bStr := core[plusIdx+1:]
		core = core[:plusIdx]
		build = parseLeadingInt(bStr)
	} else if bIdx := strings.Index(strings.ToLower(core), "-b"); bIdx != -1 {
		bStr := core[bIdx+2:]
		core = core[:bIdx]
		build = parseLeadingInt(bStr)
	}

	// Handle 1.8.0_432 or 1.8.0
	if strings.HasPrefix(core, "1.") {
		core = core[2:]
	}

	// Handle 8u432
	if uIdx := strings.IndexByte(strings.ToLower(core), 'u'); uIdx != -1 {
		majStr := core[:uIdx]
		updStr := core[uIdx+1:]
		if maj, err := strconv.Atoi(majStr); err == nil {
			upd := parseLeadingInt(updStr)
			return Parsed{Major: maj, Minor: 0, Patch: upd, Build: build, Valid: true}
		}
	}

	// Handle underscore update like 8.0_432
	core = strings.ReplaceAll(core, "_", ".")
	// Strip suffixes like -LTS, -ea, etc.
	if dashIdx := strings.IndexByte(core, '-'); dashIdx != -1 {
		core = core[:dashIdx]
	}

	parts := strings.Split(core, ".")
	if len(parts) == 0 {
		return Parsed{}
	}
	nums := make([]int, 0, 4)
	for _, p := range parts {
		if p == "" {
			continue
		}
		n, err := strconv.Atoi(p)
		if err != nil {
			break
		}
		nums = append(nums, n)
	}
	if len(nums) == 0 {
		return Parsed{}
	}

	res := Parsed{Major: nums[0], Build: build, Valid: true}
	if len(nums) > 1 {
		res.Minor = nums[1]
	}
	if len(nums) > 2 {
		res.Patch = nums[2]
	}
	if len(nums) > 3 {
		res.Extra = nums[3]
	}
	return res
}

func parseLeadingInt(s string) int {
	end := 0
	for end < len(s) && s[end] >= '0' && s[end] <= '9' {
		end++
	}
	if end == 0 {
		return 0
	}
	n, _ := strconv.Atoi(s[:end])
	return n
}

// Compare compares two JDK version strings semantically (returns -1, 0, 1).
func Compare(a, b string) int {
	pa := Parse(a)
	pb := Parse(b)
	if !pa.Valid || !pb.Valid {
		return strings.Compare(a, b)
	}
	pairs := [][2]int{
		{pa.Major, pb.Major},
		{pa.Minor, pb.Minor},
		{pa.Patch, pb.Patch},
		{pa.Extra, pb.Extra},
		{pa.Build, pb.Build},
	}
	for _, pair := range pairs {
		if pair[0] < pair[1] {
			return -1
		}
		if pair[0] > pair[1] {
			return 1
		}
	}
	return strings.Compare(a, b)
}

// Matches checks whether an actual version string satisfies a user query ("21", "21.0.5", "21.0.5+11").
func Matches(actual, query string) bool {
	actual = strings.TrimSpace(actual)
	query = strings.TrimSpace(query)
	if query == "" {
		return false
	}
	if strings.EqualFold(actual, query) {
		return true
	}

	// If query is purely a major integer (e.g., "21", "8"), compare parsed major.
	if maj, err := strconv.Atoi(query); err == nil {
		pa := Parse(actual)
		return pa.Valid && pa.Major == maj
	}

	// Prefix match on version boundary ('.', '+', '-', 'u', '_').
	if strings.HasPrefix(actual, query) {
		if len(actual) == len(query) {
			return true
		}
		next := actual[len(query)]
		if next == '.' || next == '+' || next == '-' || next == 'u' || next == '_' {
			return true
		}
	}

	// Compare parsed numeric fields if query has major.minor(.patch)
	pq := Parse(query)
	pa := Parse(actual)
	if pq.Valid && pa.Valid && !strings.ContainsAny(query, "+bu_") {
		dots := strings.Count(query, ".")
		switch dots {
		case 1:
			return pa.Major == pq.Major && pa.Minor == pq.Minor
		case 2:
			return pa.Major == pq.Major && pa.Minor == pq.Minor && pa.Patch == pq.Patch
		}
	}
	return false
}

// FindProjectVersionFile walks up from startDir looking for .java-version, .jdkrc, or .sdkmanrc.
func FindProjectVersionFile(startDir string) (filePath string, spec string, found bool) {
	dir := filepath.Clean(startDir)
	for {
		for _, name := range []string{".java-version", ".jdkrc", ".sdkmanrc"} {
			candidate := filepath.Join(dir, name)
			data, err := os.ReadFile(candidate)
			if err != nil {
				continue
			}
			var parsed string
			if name == ".sdkmanrc" {
				parsed = parseSDKManRC(string(data))
			} else {
				parsed = parseVersionFileContent(string(data))
			}
			if parsed != "" {
				return candidate, parsed, true
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return "", "", false
}

func parseSDKManRC(content string) string {
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if idx := strings.IndexByte(line, '#'); idx != -1 {
			line = strings.TrimSpace(line[:idx])
		}
		key, val, ok := strings.Cut(line, "=")
		if ok && strings.EqualFold(strings.TrimSpace(key), "java") {
			return strings.TrimSpace(val)
		}
	}
	return ""
}

func parseVersionFileContent(content string) string {
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if idx := strings.IndexByte(line, '#'); idx != -1 {
			line = strings.TrimSpace(line[:idx])
		}
		if line != "" {
			return line
		}
	}
	return ""
}
