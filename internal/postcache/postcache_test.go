package postcache

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"feedscan/internal/checkpoint"
	"feedscan/internal/hn"
)

func TestSaveLoadRoundTrip(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "nested", "posts.json") // the directory does not exist yet
	at := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
	want := Feed{
		FetchedAt:    at,
		ETag:         `"v1"`,
		LastModified: "Sat, 28 Nov 2026 08:00:00 GMT",
		Posts:        []checkpoint.Post{{Title: "t", URL: "https://a.example/1", Date: at.Add(-time.Hour)}},
	}
	c, warn := Load(path)
	if warn != "" || len(c.Feeds) != 0 {
		t.Fatalf("a missing file must load as an empty cache without a warning, got %d feeds, warn %q", len(c.Feeds), warn)
	}
	c.Feeds["https://a.example/feed"] = want
	if err := c.Save(path); err != nil {
		t.Fatalf("save: %v", err)
	}

	loaded, warn := Load(path)
	got := loaded.Feeds["https://a.example/feed"]
	if warn != "" || !got.FetchedAt.Equal(want.FetchedAt) || got.ETag != want.ETag || got.LastModified != want.LastModified ||
		len(got.Posts) != 1 || got.Posts[0].URL != want.Posts[0].URL {
		t.Errorf("round trip lost data: %+v (warn %q)", got, warn)
	}
}

func TestLoadCorruptFileIsAnEmptyCacheWithAWarning(t *testing.T) {
	t.Parallel()
	for name, content := range map[string]string{"garbage": "{not json", "empty": "", "wrong shape": `{"feeds": null}`} {
		path := filepath.Join(t.TempDir(), "posts.json")
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		c, warn := Load(path)
		if c == nil || c.Feeds == nil || len(c.Feeds) != 0 {
			t.Errorf("%s: want a usable empty cache, got %+v", name, c)
		}
		if (warn != "") != (name == "garbage") {
			t.Errorf("%s: warn = %q", name, warn)
		}
	}
}

func TestHackerNewsAnswersRoundTrip(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "posts.json")
	at := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	posted := at.Add(-24 * time.Hour)
	c, _ := Load(path)
	if c.HN == nil {
		t.Fatal("a new cache must take Hacker News answers")
	}
	c.HN["a.example/found"] = HNCheck{CheckedAt: at, Story: hn.Story{Submissions: 3, URL: "https://news.ycombinator.com/item?id=1", Points: 42, Comments: 7, Date: &posted}}
	c.HN["a.example/unseen"] = HNCheck{CheckedAt: at}
	if err := c.Save(path); err != nil {
		t.Fatalf("save: %v", err)
	}

	loaded, warn := Load(path)
	if warn != "" || len(loaded.HN) != 2 || loaded.Feeds == nil {
		t.Fatalf("got %+v (warn %q)", loaded, warn)
	}
	found := loaded.HN["a.example/found"]
	if !found.CheckedAt.Equal(at) || found.Story.Submissions != 3 || found.Story.Points != 42 || found.Story.Comments != 7 ||
		found.Story.URL != "https://news.ycombinator.com/item?id=1" || found.Story.Date == nil || !found.Story.Date.Equal(posted) {
		t.Errorf("found story lost data: %+v", found)
	}
	// "Checked, not on Hacker News" is an answer too, and must survive as one.
	unseen, ok := loaded.HN["a.example/unseen"]
	if !ok || !unseen.CheckedAt.Equal(at) || unseen.Story != (hn.Story{}) {
		t.Errorf("unseen: got %+v, present %v", unseen, ok)
	}
}

// A cache nobody used --hn with must stay the file it was before the feature.
func TestCacheWithoutHackerNewsAnswersHasNoSuchKey(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "posts.json")
	c, _ := Load(path)
	c.Feeds["https://a.example/feed"] = Feed{FetchedAt: time.Now()}
	if err := c.Save(path); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), `"hn"`) {
		t.Errorf("unexpected hn key in %s", data)
	}
}

// Files written before the feature, or holding only one of the two maps, load
// into a cache where both can be written to.
func TestLoadFillsInWhicheverMapIsMissing(t *testing.T) {
	t.Parallel()
	for name, content := range map[string]string{
		"feeds only": `{"feeds":{"https://a.example/feed":{"fetched_at":"2026-11-28T09:00:00Z"}}}`,
		"hn only":    `{"hn":{"a.example/p":{"checked_at":"2026-11-28T09:00:00Z","story":{"submissions":0}}}}`,
		"neither":    `{}`,
	} {
		path := filepath.Join(t.TempDir(), "posts.json")
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		c, warn := Load(path)
		if warn != "" || c.Feeds == nil || c.HN == nil {
			t.Fatalf("%s: got %+v (warn %q)", name, c, warn)
		}
		c.Feeds["x"], c.HN["x"] = Feed{}, HNCheck{} // must not panic
		if want := map[string][2]int{"feeds only": {2, 1}, "hn only": {1, 2}, "neither": {1, 1}}[name]; len(c.Feeds) != want[0] || len(c.HN) != want[1] {
			t.Errorf("%s: %d feeds and %d answers, want %v", name, len(c.Feeds), len(c.HN), want)
		}
	}
}
