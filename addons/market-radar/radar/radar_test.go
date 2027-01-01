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

package radar_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database/databasetest"
	radarv1alpha1 "github.com/railgrid/addon-samples/addons/market-radar/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/market-radar/migrations"
	"github.com/railgrid/addon-samples/addons/market-radar/radar"
)

var fixedNow = time.Date(2026, 12, 28, 15, 0, 0, 0, time.UTC)

func TestParseFeedRSS2(t *testing.T) {
	xmlData := `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0">
  <channel>
    <title>Example Changelog</title>
    <item>
      <title>Release &amp; Highlights &lt;b&gt;2.0&lt;/b&gt;</title>
      <link>https://example.com/blog/v2</link>
      <guid>post-v2</guid>
      <description><![CDATA[<p>Faster <strong>indexing</strong> and new webhooks.</p>]]></description>
      <pubDate>Mon, 28 Dec 2026 10:00:00 +0000</pubDate>
    </item>
    <item>
      <title>Minor Fix</title>
      <guid>https://example.com/blog/fix</guid>
      <description>Resolved timeout handling.</description>
    </item>
  </channel>
</rss>`

	items, err := radar.ParseFeed([]byte(xmlData), "uid-1", "https://example.com/rss", fixedNow)
	if err != nil {
		t.Fatalf("ParseFeed RSS error: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("got %d items, want 2", len(items))
	}
	if items[0].Title != "Release & Highlights 2.0" {
		t.Fatalf("unexpected title: %q", items[0].Title)
	}
	if items[0].URL != "https://example.com/blog/v2" {
		t.Fatalf("unexpected url: %q", items[0].URL)
	}
	if items[0].Summary != "Faster indexing and new webhooks." {
		t.Fatalf("unexpected summary: %q", items[0].Summary)
	}
	wantPub := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	if !items[0].PublishedAt.Equal(wantPub) {
		t.Fatalf("got pub %v, want %v", items[0].PublishedAt, wantPub)
	}
	if items[1].URL != "https://example.com/blog/fix" {
		t.Fatalf("expected GUID fallback url, got %q", items[1].URL)
	}
	if !items[1].PublishedAt.Equal(fixedNow) {
		t.Fatalf("expected fallback timestamp %v, got %v", fixedNow, items[1].PublishedAt)
	}

	// Parsing the same feed again yields identical fingerprints.
	again, err := radar.ParseFeed([]byte(xmlData), "uid-1", "https://example.com/rss", fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	if items[0].Fingerprint != again[0].Fingerprint || items[1].Fingerprint != again[1].Fingerprint {
		t.Fatalf("fingerprints are not deterministic")
	}
}

func TestParseFeedAtom(t *testing.T) {
	atomXML := `<?xml version="1.0" encoding="utf-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
  <title>Platform Releases</title>
  <entry>
    <id>tag:example.com,2026:release-3</id>
    <title>Platform 3.0 GA</title>
    <link rel="self" href="https://example.com/atom/3" />
    <link rel="alternate" href="https://example.com/releases/3" />
    <updated>2026-12-27T18:30:00Z</updated>
    <summary type="html">&lt;div&gt;Adds &lt;em&gt;cluster autoscaling&lt;/em&gt;.&lt;/div&gt;</summary>
  </entry>
  <entry>
    <id>tag:example.com,2026:release-2.9</id>
    <title>Platform 2.9</title>
    <link href="https://example.com/releases/2.9" />
    <published>2026-12-20T09:00:00Z</published>
    <content>Security patches.</content>
  </entry>
</feed>`

	items, err := radar.ParseFeed([]byte(atomXML), "uid-atom", "https://example.com/feed.atom", fixedNow)
	if err != nil {
		t.Fatalf("ParseFeed Atom error: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("got %d items, want 2", len(items))
	}
	if items[0].URL != "https://example.com/releases/3" {
		t.Fatalf("expected alternate link, got %q", items[0].URL)
	}
	if items[0].Summary != "Adds cluster autoscaling." {
		t.Fatalf("unexpected summary: %q", items[0].Summary)
	}
	if items[1].Summary != "Security patches." {
		t.Fatalf("expected content fallback, got %q", items[1].Summary)
	}
	if items[0].Fingerprint == items[1].Fingerprint {
		t.Fatalf("distinct entries must have distinct fingerprints")
	}
}

func TestParseFeedInvalid(t *testing.T) {
	if _, err := radar.ParseFeed([]byte(`<html><body>Not a feed</body></html>`), "u", "https://example.com", fixedNow); err == nil {
		t.Fatal("expected error for HTML document")
	}
	if _, err := radar.ParseFeed([]byte(`<broken`), "u", "https://example.com", fixedNow); err == nil {
		t.Fatal("expected error for invalid XML")
	}
}

func TestParseWebpageAndHashDiff(t *testing.T) {
	pageV1 := []byte(`<!doctype html>
<html>
  <head>
    <title>Acme Pricing &amp; Plans</title>
    <meta name="description" content="Transparent pricing for teams of every size." />
    <style>body { color: red; }</style>
  </head>
  <body><script>console.log('ignored')</script><h1>Enterprise</h1></body>
</html>`)

	res1 := radar.ParseWebpage(pageV1, "uid-web", "Acme Pricing", "https://acme.example/pricing", "", fixedNow)
	if len(res1.Items) != 1 {
		t.Fatalf("first poll got %d items, want 1", len(res1.Items))
	}
	if res1.ContentHash == "" {
		t.Fatal("expected non-empty content hash")
	}
	if res1.Items[0].Title != "Acme Pricing & Plans" {
		t.Fatalf("unexpected title: %q", res1.Items[0].Title)
	}
	if res1.Items[0].Summary != "Transparent pricing for teams of every size." {
		t.Fatalf("unexpected summary: %q", res1.Items[0].Summary)
	}

	// Same content hash emits no new item.
	resSame := radar.ParseWebpage(pageV1, "uid-web", "Acme Pricing", "https://acme.example/pricing", res1.ContentHash, fixedNow.Add(time.Hour))
	if len(resSame.Items) != 0 {
		t.Fatalf("unchanged page emitted %d items, want 0", len(resSame.Items))
	}
	if resSame.ContentHash != res1.ContentHash {
		t.Fatalf("hash mismatch: got %q want %q", resSame.ContentHash, res1.ContentHash)
	}

	// Changed page without meta description falls back to body text snippet.
	pageV2 := []byte(`<html><head><title>Acme Pricing</title></head><body><script>secret()</script><p>Now offering annual enterprise bundles.</p></body></html>`)
	res2 := radar.ParseWebpage(pageV2, "uid-web", "Acme Pricing", "https://acme.example/pricing", res1.ContentHash, fixedNow.Add(2*time.Hour))
	if len(res2.Items) != 1 {
		t.Fatalf("changed page got %d items, want 1", len(res2.Items))
	}
	if res2.ContentHash == res1.ContentHash {
		t.Fatal("expected content hash to change")
	}
	if !strings.HasPrefix(res2.Items[0].Title, "Updated: ") {
		t.Fatalf("expected Updated prefix, got %q", res2.Items[0].Title)
	}
	if !strings.Contains(res2.Items[0].Summary, "annual enterprise bundles") || strings.Contains(res2.Items[0].Summary, "secret") {
		t.Fatalf("unexpected fallback summary: %q", res2.Items[0].Summary)
	}
	if res2.Items[0].Fingerprint == res1.Items[0].Fingerprint {
		t.Fatal("changed snapshot must have a new fingerprint")
	}
}

func TestGenerateMockItems(t *testing.T) {
	categories := []string{
		radarv1alpha1.CategoryCompetitor,
		radarv1alpha1.CategoryEcosystem,
		radarv1alpha1.CategoryRelease,
		radarv1alpha1.CategoryIndustry,
	}
	for _, cat := range categories {
		src := &radarv1alpha1.WatchSource{
			ObjectMeta: metav1.ObjectMeta{Name: "demo-" + cat, UID: types.UID("uid-" + cat)},
			Spec: radarv1alpha1.WatchSourceSpec{
				DisplayName: "Demo " + cat,
				Category:    cat,
				SourceType:  radarv1alpha1.SourceTypeMock,
			},
		}
		first := radar.GenerateMockItems(src, string(src.UID), fixedNow)
		second := radar.GenerateMockItems(src, string(src.UID), fixedNow.Add(24*time.Hour))
		if len(first.Items) == 0 {
			t.Fatalf("category %s produced no mock items", cat)
		}
		if first.ContentHash != second.ContentHash {
			t.Fatalf("category %s mock content hash not deterministic", cat)
		}
		for i := range first.Items {
			if first.Items[i].Fingerprint != second.Items[i].Fingerprint {
				t.Fatalf("category %s item %d fingerprint not deterministic", cat, i)
			}
			if !strings.HasPrefix(first.Items[i].Summary, "[Demo "+cat+"]") {
				t.Fatalf("category %s summary missing displayName prefix: %q", cat, first.Items[i].Summary)
			}
		}
	}
}

func TestFingerprintDeduplication(t *testing.T) {
	t1 := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	fp1 := radar.Fingerprint("uid-a", "https://example.com/1", "Title A", t1)
	fp2 := radar.Fingerprint("uid-a", " https://example.com/1 ", "Title A", t1.In(time.FixedZone("EST", -5*3600)))
	fpDiffSource := radar.Fingerprint("uid-b", "https://example.com/1", "Title A", t1)
	fpDiffTitle := radar.Fingerprint("uid-a", "https://example.com/1", "Title B", t1)

	if fp1 != fp2 {
		t.Fatalf("equivalent inputs produced different fingerprints: %s vs %s", fp1, fp2)
	}
	if fp1 == fpDiffSource {
		t.Fatal("different source UIDs must produce different fingerprints")
	}
	if fp1 == fpDiffTitle {
		t.Fatal("different titles must produce different fingerprints")
	}
	if len(radar.ItemID(fp1)) != 32 {
		t.Fatalf("expected 32-char item ID, got %d", len(radar.ItemID(fp1)))
	}
}

func TestFetcherHTTPIntegration(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rss":
			w.Header().Set("Content-Type", "application/rss+xml")
			_, _ = w.Write([]byte(`<rss version="2.0"><channel><item><title>Hello RSS</title><link>https://example.com/1</link><description>Body</description></item></channel></rss>`))
		case "/big":
			_, _ = w.Write([]byte(strings.Repeat("a", 128)))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	fetcher := &radar.Fetcher{Client: srv.Client(), MaxBodyBytes: 64}
	src := &radarv1alpha1.WatchSource{
		ObjectMeta: metav1.ObjectMeta{Name: "test-big", UID: "uid-big"},
		Spec:       radarv1alpha1.WatchSourceSpec{Category: "release", SourceType: "rss", URL: srv.URL + "/big"},
	}
	if _, err := fetcher.Fetch(t.Context(), src, "", fixedNow); err == nil {
		t.Fatal("expected size-limit error for oversized response")
	}

	fetcher.MaxBodyBytes = radar.MaxBodyBytes
	src.Spec.URL = srv.URL + "/rss"
	res, err := fetcher.Fetch(t.Context(), src, "", fixedNow)
	if err != nil {
		t.Fatalf("unexpected fetch error: %v", err)
	}
	if len(res.Items) != 1 || res.Items[0].Title != "Hello RSS" {
		t.Fatalf("unexpected items: %+v", res.Items)
	}
}

func TestPollInterval(t *testing.T) {
	src := &radarv1alpha1.WatchSource{}
	if got := radar.PollInterval(src); got != 60*time.Minute {
		t.Fatalf("default interval got %v, want 60m", got)
	}
	src.Spec.PollIntervalMinutes = 5
	if got := radar.PollInterval(src); got != 15*time.Minute {
		t.Fatalf("clamped min interval got %v, want 15m", got)
	}
	src.Spec.PollIntervalMinutes = 120
	if got := radar.PollInterval(src); got != 120*time.Minute {
		t.Fatalf("custom interval got %v, want 120m", got)
	}
}

func TestRadarDatabase(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()
	team := db.Workspace("team-a")
	other := db.Workspace("team-b")

	src := &radarv1alpha1.WatchSource{
		ObjectMeta: metav1.ObjectMeta{Name: "rival-watch", UID: "uid-rival"},
		Spec: radarv1alpha1.WatchSourceSpec{
			DisplayName: "Rival Watch",
			Category:    radarv1alpha1.CategoryCompetitor,
			SourceType:  radarv1alpha1.SourceTypeMock,
		},
	}
	fetcher := radar.NewFetcher()
	now := time.Now().UTC()

	res1, err := radar.PollSource(ctx, team, fetcher, src, now)
	if err != nil {
		t.Fatal(err)
	}
	if res1.NewItems == 0 || res1.TotalItems != res1.NewItems {
		t.Fatalf("unexpected first poll result: %+v", res1)
	}

	// Re-polling inserts 0 duplicates.
	res2, err := radar.PollSource(ctx, team, fetcher, src, now)
	if err != nil {
		t.Fatal(err)
	}
	if res2.NewItems != 0 || res2.TotalItems != res1.TotalItems {
		t.Fatalf("expected 0 new items on duplicate poll, got %+v", res2)
	}

	// Workspace isolation.
	otherItems, err := radar.Search(ctx, other, radar.Filter{SinceDays: 7})
	if err != nil || len(otherItems) != 0 {
		t.Fatalf("other workspace saw %d items, err=%v", len(otherItems), err)
	}

	// Filtered search.
	found, err := radar.Search(ctx, team, radar.Filter{Category: "competitor", Query: "RBAC", SinceDays: 7})
	if err != nil || len(found) != 1 {
		t.Fatalf("expected 1 RBAC item, got %d, err=%v", len(found), err)
	}

	// Digest counts.
	digest, err := radar.BuildDigest(ctx, team, 7, 5)
	if err != nil {
		t.Fatal(err)
	}
	if digest.TotalItems != res1.TotalItems || len(digest.ByCategory) != 1 || digest.ByCategory[0].Category != "competitor" {
		t.Fatalf("unexpected digest: %+v", digest)
	}

	// Finalizer cleanup.
	if err := radar.DeleteBySource(ctx, team, "uid-rival"); err != nil {
		t.Fatal(err)
	}
	remaining, err := radar.CountBySource(ctx, team, "uid-rival")
	if err != nil || remaining != 0 {
		t.Fatalf("expected 0 items after delete, got %d, err=%v", remaining, err)
	}
}
