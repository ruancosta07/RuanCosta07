package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFormatInt(t *testing.T) {
	cases := []struct {
		in   int
		want string
	}{
		{0, "0"},
		{41, "41"},
		{999, "999"},
		{1000, "1,000"},
		{2711, "2,711"},
		{1234567, "1,234,567"},
	}
	for _, tc := range cases {
		if got := formatInt(tc.in); got != tc.want {
			t.Fatalf("formatInt(%d) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestUpdateSVGContentPreservesAlignment(t *testing.T) {
	svgPath := filepath.Join("..", "assets", "neofetch.svg")
	raw, err := os.ReadFile(svgPath)
	if err != nil {
		t.Fatalf("read %s: %v", svgPath, err)
	}

	updated, changed, err := updateSVGContent(string(raw), Stats{
		Repos:     42,
		Commits:   2850,
		PRs:       160,
		Followers: 15,
	})
	if err != nil {
		t.Fatalf("updateSVGContent error: %v", err)
	}
	if !changed {
		t.Fatal("expected SVG to change")
	}
	if !strings.Contains(updated, `<tspan class="val">2,850</tspan>`) {
		t.Fatal("expected formatted commits in updated SVG")
	}
	if !strings.Contains(updated, `<tspan class="val">160</tspan>`) {
		t.Fatal("expected updated PRs in updated SVG")
	}

	// Idempotent when stats match
	_, changedAgain, err := updateSVGContent(updated, Stats{
		Repos:     42,
		Commits:   2850,
		PRs:       160,
		Followers: 15,
	})
	if err != nil {
		t.Fatalf("second updateSVGContent error: %v", err)
	}
	if changedAgain {
		t.Fatal("expected no changes when stats match")
	}
}

func TestFetchStatsViewer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Query string `json:"query"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		w.Header().Set("Content-Type", "application/json")

		if strings.Contains(body.Query, "createdAt") {
			_, _ = w.Write([]byte(`{
				"data": {
					"viewer": {
						"login": "ruancosta07",
						"createdAt": "2025-01-10T00:00:00Z",
						"followers": { "totalCount": 13 },
						"repositories": { "totalCount": 41 },
						"pullRequests": { "totalCount": 157 }
					}
				}
			}`))
			return
		}

		if strings.Contains(body.Query, "2025-01-01") {
			_, _ = w.Write([]byte(`{
				"data": {
					"viewer": {
						"contributionsCollection": {
							"totalCommitContributions": 1000,
							"restrictedContributionsCount": 200
						}
					}
				}
			}`))
			return
		}

		_, _ = w.Write([]byte(`{
			"data": {
				"viewer": {
					"contributionsCollection": {
						"totalCommitContributions": 1200,
						"restrictedContributionsCount": 311
					}
				}
			}
		}`))
	}))
	defer srv.Close()

	c := &client{
		httpClient: srv.Client(),
		endpoint:   srv.URL,
		token:      "test-token",
	}
	now := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	stats, err := fetchStats(c, "ruancosta07", now)
	if err != nil {
		t.Fatalf("fetchStats error: %v", err)
	}
	if stats.Repos != 41 || stats.Commits != 2711 || stats.PRs != 157 || stats.Followers != 13 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
	if stats.Mode != "viewer (public + private)" {
		t.Fatalf("unexpected mode: %q", stats.Mode)
	}
}
