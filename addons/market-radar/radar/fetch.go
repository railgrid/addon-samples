/*
Copyright 2026 The Railgrid Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package radar

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	radarv1alpha1 "github.com/railgrid/addon-samples/addons/market-radar/apis/v1alpha1"
)

const (
	defaultHTTPTimeout = 15 * time.Second
	// MaxBodyBytes caps each fetched feed or webpage response body.
	MaxBodyBytes = 2 << 20 // 2 MiB
	maxSummary   = 500
	userAgent    = "railgrid-market-radar/1.0"
)

var (
	reScriptOrStyle = regexp.MustCompile(`(?is)<(script|style|noscript|svg)[^>]*>.*?</(script|style|noscript|svg)>`)
	reHTMLComment   = regexp.MustCompile(`(?s)<!--.*?-->`)
	reHTMLTag       = regexp.MustCompile(`<[^>]+>`)
	reTitle         = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	reMetaTag       = regexp.MustCompile(`(?is)<meta\s+([^>]+)>`)
	reMetaAttr      = regexp.MustCompile(`(?is)(name|property|content)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'>]+))`)
	reWhitespace    = regexp.MustCompile(`\s+`)
	reSpaceBeforeP  = regexp.MustCompile(`\s+([.,;:!?])`)
)

// Fetcher retrieves updates for a WatchSource over HTTP or via deterministic mocks.
type Fetcher struct {
	Client       *http.Client
	MaxBodyBytes int64
}

// NewFetcher returns a Fetcher with sensible HTTP timeout and body size defaults.
func NewFetcher() *Fetcher {
	return &Fetcher{
		Client: &http.Client{
			Timeout: defaultHTTPTimeout,
		},
		MaxBodyBytes: MaxBodyBytes,
	}
}

// Fetch retrieves items for source. prevContentHash is used by webpage sources
// to emit an item only when the fetched page content has changed.
func (f *Fetcher) Fetch(ctx context.Context, src *radarv1alpha1.WatchSource, prevContentHash string, now time.Time) (FetchResult, error) {
	if f == nil {
		f = NewFetcher()
	}
	sourceUID := string(src.UID)
	if sourceUID == "" {
		sourceUID = src.Name
	}

	switch src.Spec.SourceType {
	case radarv1alpha1.SourceTypeMock:
		return GenerateMockItems(src, sourceUID, now), nil
	case radarv1alpha1.SourceTypeRSS:
		body, err := f.get(ctx, src.Spec.URL)
		if err != nil {
			return FetchResult{}, err
		}
		items, err := ParseFeed(body, sourceUID, src.Spec.URL, now)
		if err != nil {
			return FetchResult{}, err
		}
		return FetchResult{Items: items, ContentHash: HashBytes(body)}, nil
	case radarv1alpha1.SourceTypeWebpage:
		body, err := f.get(ctx, src.Spec.URL)
		if err != nil {
			return FetchResult{}, err
		}
		return ParseWebpage(body, sourceUID, src.Spec.DisplayName, src.Spec.URL, prevContentHash, now), nil
	default:
		return FetchResult{}, fmt.Errorf("unsupported sourceType %q", src.Spec.SourceType)
	}
}

func (f *Fetcher) get(ctx context.Context, rawURL string) ([]byte, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return nil, errors.New("spec.url is required for rss and webpage sources")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, fmt.Errorf("spec.url must be a valid http or https URL: %q", trimmed)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/rss+xml, application/atom+xml, application/xml, text/xml, text/html;q=0.9, */*;q=0.5")

	client := f.Client
	if client == nil {
		client = &http.Client{Timeout: defaultHTTPTimeout}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetching %s: %w", parsed.Host, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("fetching %s returned HTTP %d", parsed.Host, resp.StatusCode)
	}

	limit := f.MaxBodyBytes
	if limit <= 0 {
		limit = MaxBodyBytes
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("reading response from %s: %w", parsed.Host, err)
	}
	if int64(len(body)) > limit {
		return nil, fmt.Errorf("response from %s exceeds %d bytes limit", parsed.Host, limit)
	}
	return body, nil
}

type rssDocument struct {
	Channel struct {
		Items []rssItem `xml:"item"`
	} `xml:"channel"`
}

type rssItem struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	Description string `xml:"description"`
	Content     string `xml:"encoded"`
	GUID        string `xml:"guid"`
	PubDate     string `xml:"pubDate"`
}

type atomDocument struct {
	Entries []atomEntry `xml:"entry"`
}

type atomEntry struct {
	ID        string     `xml:"id"`
	Title     string     `xml:"title"`
	Links     []atomLink `xml:"link"`
	Summary   string     `xml:"summary"`
	Content   string     `xml:"content"`
	Published string     `xml:"published"`
	Updated   string     `xml:"updated"`
}

type atomLink struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr"`
}

// ParseFeed parses either an RSS 2.0 (<rss><channel><item>) or Atom
// (<feed><entry>) XML document into FetchedItems with deterministic fingerprints.
func ParseFeed(data []byte, sourceUID, fallbackURL string, now time.Time) ([]FetchedItem, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	root := ""
	for {
		tok, err := dec.Token()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil, errors.New("feed XML has no root element")
			}
			return nil, fmt.Errorf("invalid feed XML: %w", err)
		}
		if start, ok := tok.(xml.StartElement); ok {
			root = strings.ToLower(start.Name.Local)
			break
		}
	}

	switch root {
	case "rss", "rdf":
		var doc rssDocument
		if err := xml.Unmarshal(data, &doc); err != nil {
			return nil, fmt.Errorf("parsing RSS feed: %w", err)
		}
		items := make([]FetchedItem, 0, len(doc.Channel.Items))
		for _, it := range doc.Channel.Items {
			title := cleanText(it.Title)
			link := strings.TrimSpace(it.Link)
			if link == "" && strings.HasPrefix(strings.TrimSpace(it.GUID), "http") {
				link = strings.TrimSpace(it.GUID)
			}
			if link == "" {
				link = fallbackURL
			}
			if title == "" && link == "" {
				continue
			}
			if title == "" {
				title = link
			}
			rawSummary := it.Description
			if strings.TrimSpace(rawSummary) == "" {
				rawSummary = it.Content
			}
			pub := parseFeedTime(it.PubDate, now)
			fpKey := link
			if strings.TrimSpace(it.GUID) != "" {
				fpKey = strings.TrimSpace(it.GUID)
			}
			items = append(items, FetchedItem{
				Title:       title,
				URL:         link,
				Summary:     truncate(cleanText(rawSummary), maxSummary),
				PublishedAt: pub,
				Fingerprint: Fingerprint(sourceUID, fpKey, title, pub),
			})
		}
		return items, nil

	case "feed":
		var doc atomDocument
		if err := xml.Unmarshal(data, &doc); err != nil {
			return nil, fmt.Errorf("parsing Atom feed: %w", err)
		}
		items := make([]FetchedItem, 0, len(doc.Entries))
		for _, entry := range doc.Entries {
			title := cleanText(entry.Title)
			link := pickAtomLink(entry.Links)
			if link == "" {
				link = fallbackURL
			}
			if title == "" && link == "" {
				continue
			}
			if title == "" {
				title = link
			}
			rawSummary := entry.Summary
			if strings.TrimSpace(rawSummary) == "" {
				rawSummary = entry.Content
			}
			pubRaw := entry.Published
			if strings.TrimSpace(pubRaw) == "" {
				pubRaw = entry.Updated
			}
			pub := parseFeedTime(pubRaw, now)
			fpKey := link
			if strings.TrimSpace(entry.ID) != "" {
				fpKey = strings.TrimSpace(entry.ID)
			}
			items = append(items, FetchedItem{
				Title:       title,
				URL:         link,
				Summary:     truncate(cleanText(rawSummary), maxSummary),
				PublishedAt: pub,
				Fingerprint: Fingerprint(sourceUID, fpKey, title, pub),
			})
		}
		return items, nil

	default:
		return nil, fmt.Errorf("unrecognized feed root element <%s>; expected <rss> or <feed>", root)
	}
}

func pickAtomLink(links []atomLink) string {
	first := ""
	for _, l := range links {
		href := strings.TrimSpace(l.Href)
		if href == "" {
			continue
		}
		if first == "" {
			first = href
		}
		if l.Rel == "" || strings.EqualFold(l.Rel, "alternate") {
			return href
		}
	}
	return first
}

func parseFeedTime(raw string, fallback time.Time) time.Time {
	s := strings.TrimSpace(raw)
	if s == "" {
		return fallback.UTC().Truncate(time.Second)
	}
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		time.RFC1123Z,
		time.RFC1123,
		time.RFC822Z,
		time.RFC822,
		"Mon, 2 Jan 2006 15:04:05 -0700",
		"Mon, 2 Jan 2006 15:04:05 MST",
		"2006-01-02 15:04:05",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC()
		}
	}
	return fallback.UTC().Truncate(time.Second)
}

// ParseWebpage extracts title, meta description (or body text snippet), and
// SHA-256 content hash. When prevContentHash matches the computed hash, no item
// is emitted so unchanged pages do not generate noise.
func ParseWebpage(body []byte, sourceUID, displayName, pageURL, prevContentHash string, now time.Time) FetchResult {
	hash := HashBytes(body)
	if prevContentHash != "" && prevContentHash == hash {
		return FetchResult{ContentHash: hash}
	}

	raw := string(body)
	title := extractTitle(raw)
	if title == "" {
		title = strings.TrimSpace(displayName)
	}
	if title == "" {
		title = pageURL
	}

	summary := extractMetaDescription(raw)
	if summary == "" {
		summary = cleanText(raw)
	}
	if summary == "" {
		summary = "Page content changed."
	}
	summary = truncate(summary, maxSummary)

	if prevContentHash != "" {
		title = fmt.Sprintf("Updated: %s", title)
	}

	published := now.UTC().Truncate(time.Second)
	// Include the content hash in the fingerprint key so every distinct page
	// snapshot produces a unique item while re-polling the same hash deduplicates.
	fp := Fingerprint(sourceUID, pageURL+"#"+hash[:12], title, time.Time{})
	return FetchResult{
		ContentHash: hash,
		Items: []FetchedItem{{
			Title:       title,
			URL:         pageURL,
			Summary:     summary,
			PublishedAt: published,
			Fingerprint: fp,
		}},
	}
}

func extractTitle(doc string) string {
	m := reTitle.FindStringSubmatch(doc)
	if len(m) < 2 {
		return ""
	}
	return cleanText(m[1])
}

func extractMetaDescription(doc string) string {
	matches := reMetaTag.FindAllStringSubmatch(doc, -1)
	ogDesc := ""
	for _, m := range matches {
		attrs := map[string]string{}
		for _, am := range reMetaAttr.FindAllStringSubmatch(m[1], -1) {
			key := strings.ToLower(am[1])
			val := am[2]
			if val == "" {
				val = am[3]
			}
			if val == "" {
				val = am[4]
			}
			attrs[key] = strings.TrimSpace(val)
		}
		name := strings.ToLower(attrs["name"])
		prop := strings.ToLower(attrs["property"])
		content := attrs["content"]
		if content == "" {
			continue
		}
		if name == "description" {
			return cleanText(content)
		}
		if prop == "og:description" && ogDesc == "" {
			ogDesc = cleanText(content)
		}
	}
	return ogDesc
}

func cleanText(raw string) string {
	s := reHTMLComment.ReplaceAllString(raw, " ")
	s = reScriptOrStyle.ReplaceAllString(s, " ")
	s = reHTMLTag.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	s = reWhitespace.ReplaceAllString(s, " ")
	s = reSpaceBeforeP.ReplaceAllString(s, "$1")
	return strings.TrimSpace(s)
}

func truncate(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return strings.TrimSpace(string(runes[:max-1])) + "…"
}

type mockEntry struct {
	slug    string
	title   string
	summary string
	hoursAgo int
}

var mockCatalog = map[string][]mockEntry{
	radarv1alpha1.CategoryCompetitor: {
		{
			slug:     "enterprise-rbac-launch",
			title:    "Rival platform launches workspace-scoped RBAC audit exports",
			summary:  "Announced automated CSV and OTLP audit log streaming targeting regulated enterprise security teams.",
			hoursAgo: 6,
		},
		{
			slug:     "usage-pricing-update",
			title:    "Pricing page updated with tiered compute credit bundles",
			summary:  "Introduced committed annual bundles with 18% discount over pay-as-you-go burst rates for control-plane workloads.",
			hoursAgo: 28,
		},
		{
			slug:     "mcp-gateway-preview",
			title:    "Public preview of hosted MCP tool gateway with SSO",
			summary:  "Competitor previewed centralized MCP server registration with per-user OAuth token exchange and rate limits.",
			hoursAgo: 74,
		},
	},
	radarv1alpha1.CategoryEcosystem: {
		{
			slug:     "kcp-multicluster-0-25",
			title:    "Multicluster runtime adds faster shard lease failover",
			summary:  "Reduced controller handoff latency across logical clusters using batched watch bookmark checkpoints.",
			hoursAgo: 10,
		},
		{
			slug:     "otel-semantic-conventions",
			title:    "OpenTelemetry stabilizes GenAI tool invocation attributes",
			summary:  "Finalized gen_ai.tool.name and token accounting conventions enabling cross-vendor agent observability dashboards.",
			hoursAgo: 42,
		},
		{
			slug:     "envoy-gateway-wasm",
			title:    "Gateway API extension improves streaming SSE timeout controls",
			summary:  "New route policy clarifies idle keepalive behavior for long-lived server-sent event connections.",
			hoursAgo: 96,
		},
	},
	radarv1alpha1.CategoryRelease: {
		{
			slug:     "v1-14-release-notes",
			title:    "v1.14.0 released with incremental schema migrations",
			summary:  "Highlights include advisory lock timeouts during startup, smaller distroless container images, and Go 1.26 support.",
			hoursAgo: 4,
		},
		{
			slug:     "v1-13-4-patch",
			title:    "v1.13.4 patch addresses HTTP/2 connection pool exhaustion",
			summary:  "Fixed a rare goroutine leak when upstream webhook endpoints reset streams mid-response.",
			hoursAgo: 52,
		},
		{
			slug:     "sdk-alpha-3",
			title:    "SDK alpha.3 introduces deterministic test harness helpers",
			summary:  "Added fixture loaders and snapshot assertions for CI pipelines running without external database services.",
			hoursAgo: 118,
		},
	},
	radarv1alpha1.CategoryIndustry: {
		{
			slug:     "enterprise-agent-governance",
			title:    "Survey: 64% of platform teams require per-tool authorization for agents",
			summary:  "Industry benchmark highlights growing adoption of least-privilege RBAC checks ahead of autonomous workflow execution.",
			hoursAgo: 14,
		},
		{
			slug:     "internal-dev-platforms",
			title:    "Internal developer platforms converge on Kubernetes-style resource APIs",
			summary:  "Analysts note renewed investment in declarative control planes with status conditions and GitOps compatibility.",
			hoursAgo: 64,
		},
		{
			slug:     "postgres-rls-patterns",
			title:    "Multi-tenant Postgres RLS gains traction in SaaS control planes",
			summary:  "Engineering leaders report lower isolation bugs when pairing connection-scoped tenant GUCs with row-level security.",
			hoursAgo: 120,
		},
	},
}

// GenerateMockItems returns deterministic demo items for a mock WatchSource so
// users can explore Market Radar immediately with zero external feeds.
func GenerateMockItems(src *radarv1alpha1.WatchSource, sourceUID string, now time.Time) FetchResult {
	entries, ok := mockCatalog[src.Spec.Category]
	if !ok {
		entries = mockCatalog[radarv1alpha1.CategoryIndustry]
	}

	baseURL := strings.TrimRight(strings.TrimSpace(src.Spec.URL), "/")
	if baseURL == "" {
		baseURL = fmt.Sprintf("https://demo.radar.samples.railgrid.ai/%s/%s", src.Spec.Category, src.Name)
	}
	label := strings.TrimSpace(src.Spec.DisplayName)
	if label == "" {
		label = src.Name
	}

	// Anchor timestamps to UTC midnight of the current day so repeated polls
	// within the same day produce identical fingerprints and deduplicate cleanly.
	anchor := now.UTC().Truncate(24 * time.Hour).Add(12 * time.Hour)
	if anchor.After(now.UTC()) {
		anchor = now.UTC().Truncate(time.Hour)
	}

	items := make([]FetchedItem, 0, len(entries))
	hashBuilder := strings.Builder{}
	for _, entry := range entries {
		itemURL := fmt.Sprintf("%s/%s", baseURL, entry.slug)
		pub := anchor.Add(-time.Duration(entry.hoursAgo) * time.Hour)
		title := entry.title
		summary := fmt.Sprintf("[%s] %s", label, entry.summary)
		// Key mock fingerprint on sourceUID + itemURL + title (without shifting time)
		// so mock items stay idempotent across days as well.
		fp := Fingerprint(sourceUID, itemURL, title, time.Time{})
		items = append(items, FetchedItem{
			Title:       title,
			URL:         itemURL,
			Summary:     summary,
			PublishedAt: pub,
			Fingerprint: fp,
		})
		hashBuilder.WriteString(fp)
		hashBuilder.WriteByte('\n')
	}

	return FetchResult{
		Items:       items,
		ContentHash: HashBytes([]byte(hashBuilder.String())),
	}
}
