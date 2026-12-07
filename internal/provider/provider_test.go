package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAdoptiumProvider(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/info/available_releases":
			w.Write([]byte(`{
				"available_lts_releases": [8, 11, 17, 21],
				"available_releases": [8, 11, 17, 21, 23],
				"most_recent_lts": 21,
				"most_recent_feature_release": 23
			}`))
		case "/assets/feature_releases/21/ga":
			w.Write([]byte(`[
				{
					"release_name": "jdk-21.0.5+11",
					"version_data": {"major": 21, "semver": "21.0.5+11.0.LTS"},
					"binaries": [{
						"architecture": "x64",
						"os": "windows",
						"image_type": "jdk",
						"package": {
							"name": "OpenJDK21U-jdk_x64_windows_hotspot_21.0.5_11.zip",
							"link": "https://example.invalid/jdk21.zip",
							"checksum": "abcd1234",
							"size": 100
						}
					}]
				}
			]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p := &AdoptiumProvider{client: srv.Client(), baseURL: srv.URL}
	rel, err := p.ResolveRelease(context.Background(), Query{
		Vendor:  "temurin",
		Pattern: "lts",
		OS:      "windows",
		Arch:    "x64",
	})
	if err != nil {
		t.Fatalf("ResolveRelease failed: %v", err)
	}
	if rel.Version != "21.0.5+11" || !rel.LTS || rel.SHA256 != "abcd1234" || rel.ArchiveType != "zip" {
		t.Fatalf("unexpected release: %+v", rel)
	}
}

func TestFoojayProvider(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/packages":
			w.Write([]byte(`{
				"result": [{
					"id": "pkg1",
					"archive_type": "zip",
					"distribution": "corretto",
					"major_version": 17,
					"java_version": "17.0.13",
					"filename": "amazon-corretto-17.0.13-windows-x64-jdk.zip",
					"term_of_support": "lts",
					"javafx_bundled": false,
					"links": {"pkg_info_uri": "` + srv.URL + `/pkg/pkg1"}
				}]
			}`))
		case "/pkg/pkg1":
			w.Write([]byte(`{
				"result": [{
					"filename": "amazon-corretto-17.0.13-windows-x64-jdk.zip",
					"direct_download_uri": "https://example.invalid/corretto17.zip",
					"checksum": "deadbeef",
					"checksum_type": "sha256",
					"size": 200
				}]
			}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p := &FoojayProvider{client: srv.Client(), baseURL: srv.URL}
	rel, err := p.ResolveRelease(context.Background(), Query{
		Vendor:  "corretto",
		Pattern: "17",
		OS:      "windows",
		Arch:    "x64",
	})
	if err != nil {
		t.Fatalf("ResolveRelease failed: %v", err)
	}
	if rel.Vendor != "corretto" || rel.Version != "17.0.13" || rel.SHA256 != "deadbeef" {
		t.Fatalf("unexpected release: %+v", rel)
	}
}
