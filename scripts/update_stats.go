package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const defaultGraphQLURL = "https://api.github.com/graphql"

type Stats struct {
	Repos     int    `json:"repos"`
	Commits   int    `json:"commits"`
	PRs       int    `json:"prs"`
	Followers int    `json:"followers"`
	Mode      string `json:"mode"`
}

type profileNode struct {
	Login        string `json:"login"`
	CreatedAt    string `json:"createdAt"`
	Followers    struct{ TotalCount int `json:"totalCount"` } `json:"followers"`
	Repositories struct{ TotalCount int `json:"totalCount"` } `json:"repositories"`
	PullRequests struct{ TotalCount int `json:"totalCount"` } `json:"pullRequests"`
}

type contributionsNode struct {
	ContributionsCollection struct {
		TotalCommitContributions     int `json:"totalCommitContributions"`
		RestrictedContributionsCount int `json:"restrictedContributionsCount"`
	} `json:"contributionsCollection"`
}

type gqlResponse[T any] struct {
	Data   T `json:"data"`
	Errors []struct {
		Message string `json:"message"`
	} `json:"errors"`
}

type client struct {
	httpClient *http.Client
	endpoint   string
	token      string
}

func gqlPost[T any](c *client, query string) (T, error) {
	var zero T
	if c.token == "" {
		return zero, errors.New("missing GH_STATS_TOKEN or GITHUB_TOKEN")
	}

	payload, err := json.Marshal(map[string]string{"query": query})
	if err != nil {
		return zero, err
	}

	req, err := http.NewRequest(http.MethodPost, c.endpoint, bytes.NewReader(payload))
	if err != nil {
		return zero, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "ruancosta07-profile-updater")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return zero, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return zero, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return zero, fmt.Errorf("github graphql HTTP %d: %s", resp.StatusCode, string(body))
	}

	var parsed gqlResponse[T]
	if err := json.Unmarshal(body, &parsed); err != nil {
		return zero, err
	}
	if len(parsed.Errors) > 0 {
		return zero, fmt.Errorf("graphql errors: %v", parsed.Errors)
	}
	return parsed.Data, nil
}

func fetchStats(c *client, username string, now time.Time) (Stats, error) {
	var base profileNode
	useViewer := false

	viewerData, err := gqlPost[struct {
		Viewer profileNode `json:"viewer"`
	}](c, `{
		viewer {
			login
			createdAt
			followers { totalCount }
			repositories(ownerAffiliations: OWNER) { totalCount }
			pullRequests { totalCount }
		}
	}`)
	if err == nil && strings.EqualFold(viewerData.Viewer.Login, username) {
		base = viewerData.Viewer
		useViewer = true
	} else {
		userData, err := gqlPost[struct {
			User profileNode `json:"user"`
		}](c, fmt.Sprintf(`{
			user(login: %q) {
				login
				createdAt
				followers { totalCount }
				repositories(ownerAffiliations: OWNER) { totalCount }
				pullRequests { totalCount }
			}
		}`, username))
		if err != nil {
			return Stats{}, err
		}
		base = userData.User
	}

	if len(base.CreatedAt) < 4 {
		return Stats{}, fmt.Errorf("invalid createdAt: %q", base.CreatedAt)
	}
	startYear, err := strconv.Atoi(base.CreatedAt[:4])
	if err != nil {
		return Stats{}, fmt.Errorf("parse createdAt year: %w", err)
	}
	endYear := now.UTC().Year()

	root := fmt.Sprintf("user(login: %q)", username)
	if useViewer {
		root = "viewer"
	}

	totalCommits := 0
	for year := startYear; year <= endYear; year++ {
		query := fmt.Sprintf(`{
			%s {
				contributionsCollection(from: "%d-01-01T00:00:00Z", to: "%d-12-31T23:59:59Z") {
					totalCommitContributions
					restrictedContributionsCount
				}
			}
		}`, root, year, year)

		if useViewer {
			data, err := gqlPost[struct {
				Viewer contributionsNode `json:"viewer"`
			}](c, query)
			if err != nil {
				return Stats{}, err
			}
			cc := data.Viewer.ContributionsCollection
			totalCommits += cc.TotalCommitContributions + cc.RestrictedContributionsCount
		} else {
			data, err := gqlPost[struct {
				User contributionsNode `json:"user"`
			}](c, query)
			if err != nil {
				return Stats{}, err
			}
			cc := data.User.ContributionsCollection
			totalCommits += cc.TotalCommitContributions + cc.RestrictedContributionsCount
		}
	}

	mode := "public-only"
	if useViewer {
		mode = "viewer (public + private)"
	}

	return Stats{
		Repos:     base.Repositories.TotalCount,
		Commits:   totalCommits,
		PRs:       base.PullRequests.TotalCount,
		Followers: base.Followers.TotalCount,
		Mode:      mode,
	}, nil
}

func formatInt(n int) string {
	neg := n < 0
	if neg {
		n = -n
	}
	s := strconv.Itoa(n)
	if len(s) <= 3 {
		if neg {
			return "-" + s
		}
		return s
	}

	var b strings.Builder
	rem := len(s) % 3
	if rem > 0 {
		b.WriteString(s[:rem])
	}
	for i := rem; i < len(s); i += 3 {
		if b.Len() > 0 {
			b.WriteByte(',')
		}
		b.WriteString(s[i : i+3])
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

func kvPair(y int, k1, v1, k2, v2 string, w1, w2 int) string {
	d1 := max(2, w1-len(k1)-len(v1)-4)
	d2 := max(2, w2-len(k2)-len(v2)-4)
	return fmt.Sprintf(
		`    <text y="%d"><tspan class="cc">. </tspan><tspan class="key">%s</tspan><tspan class="cc">: %s </tspan><tspan class="val">%s</tspan><tspan class="cc"> | </tspan><tspan class="key">%s</tspan><tspan class="cc">: %s </tspan><tspan class="val">%s</tspan></text>`,
		y,
		html.EscapeString(k1),
		strings.Repeat(".", d1),
		html.EscapeString(v1),
		html.EscapeString(k2),
		strings.Repeat(".", d2),
		html.EscapeString(v2),
	)
}

var (
	reLine358 = regexp.MustCompile(`    <text y="358">.*?</text>`)
	reLine378 = regexp.MustCompile(`    <text y="378">.*?</text>`)
)

func updateSVGContent(svg string, stats Stats) (string, bool, error) {
	if !reLine358.MatchString(svg) || !reLine378.MatchString(svg) {
		return "", false, errors.New("could not find stats <text y=\"358\"> / <text y=\"378\"> in SVG")
	}
	l1 := kvPair(358, "Repos", formatInt(stats.Repos), "Commits", formatInt(stats.Commits), 23, 30)
	l2 := kvPair(378, "Pull Requests", formatInt(stats.PRs), "Followers", formatInt(stats.Followers), 23, 30)

	updated := reLine358.ReplaceAllString(svg, l1)
	updated = reLine378.ReplaceAllString(updated, l2)
	return updated, updated != svg, nil
}

func run() error {
	username := os.Getenv("GH_USERNAME")
	if username == "" {
		username = "ruancosta07"
	}
	token := os.Getenv("GH_STATS_TOKEN")
	if token == "" {
		token = os.Getenv("GITHUB_TOKEN")
	}

	c := &client{
		httpClient: &http.Client{Timeout: 20 * time.Second},
		endpoint:   defaultGraphQLURL,
		token:      token,
	}

	stats, err := fetchStats(c, username, time.Now())
	if err != nil {
		return err
	}

	encoded, _ := json.Marshal(stats)
	fmt.Printf("Fetched stats: %s\n", string(encoded))

	if stats.Mode == "public-only" && os.Getenv("ALLOW_PUBLIC_FALLBACK") != "1" {
		fmt.Println("Skipping SVG overwrite because GH_STATS_TOKEN is not configured (would hide private commits/PRs).")
		return nil
	}

	svgPath := filepath.Join("assets", "neofetch.svg")
	raw, err := os.ReadFile(svgPath)
	if err != nil {
		return err
	}

	updated, changed, err := updateSVGContent(string(raw), stats)
	if err != nil {
		return err
	}
	if !changed {
		fmt.Println("No changes needed")
		return nil
	}

	if err := os.WriteFile(svgPath, []byte(updated), 0o644); err != nil {
		return err
	}
	fmt.Println("Updated assets/neofetch.svg")
	return nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}
