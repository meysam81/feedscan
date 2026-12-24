package scanner

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mmcdole/gofeed"

	"feedscan/internal/checkpoint"
)

func TestLooksLikeFeed(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		body        []byte
		contentType string
		want        bool
	}{
		{"rss content type", nil, "application/rss+xml", true},
		{"atom content type", nil, "application/atom+xml", true},
		{"xml content type", nil, "text/xml; charset=utf-8", true},
		{"html content type, rss body", []byte(`<?xml version="1.0"?><rss>...`), "text/html", true},
		{"html content type, atom body", []byte(`<feed xmlns="http://www.w3.org/2005/Atom">`), "text/html", true},
		{"plain html no markers", []byte(`<html><body><h1>Hi</h1>`), "text/html", false},
		{"empty body", nil, "text/plain", false},
		{"large body, marker in first 512", append(append([]byte("<?xml version=\"1.0\"?>"), make([]byte, 200)...), []byte("<rss>")...), "text/plain", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := looksLikeFeed(tt.body, tt.contentType); got != tt.want {
				t.Errorf("looksLikeFeed(%q, %q) = %v, want %v", tt.body, tt.contentType, got, tt.want)
			}
		})
	}
}

func TestFallbackPathsFor(t *testing.T) {
	t.Parallel()
	got := fallbackPathsFor("https://example.com/blog/post")
	if len(got) != len(fallbackFeedPaths) {
		t.Fatalf("got %d paths, want %d", len(got), len(fallbackFeedPaths))
	}
	for i, want := range fallbackFeedPaths {
		expected := "https://example.com" + want
		if got[i] != expected {
			t.Errorf("[%d] = %q, want %q", i, got[i], expected)
		}
	}
}

func TestFallbackPathsForInvalidURL(t *testing.T) {
	t.Parallel()
	if got := fallbackPathsFor("\x00"); got != nil {
		t.Errorf("expected nil for malformed URL, got %+v", got)
	}
}

func TestFeedLinksFromHTML(t *testing.T) {
	t.Parallel()
	body := []byte(`
		<html><head>
		  <link rel="alternate" type="application/rss+xml" href="/feed.xml">
		  <link rel="alternate" type="application/atom+xml" href="https://example.com/atom">
		  <link rel="alternate" type="text/html" href="/duplicate">
		  <link rel="icon" type="image/x-icon" href="/favicon.ico">
		  <link rel="alternate" type="application/rss+xml" href="http://insecure.com/rss">
		</head></html>`)
	got := feedLinksFromHTML("https://example.com/page", body)
	want := []string{"https://example.com/feed.xml", "https://example.com/atom"}
	if len(got) != len(want) {
		t.Fatalf("got %d links, want %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		if got[i] != w {
			t.Errorf("[%d] = %q, want %q", i, got[i], w)
		}
	}
}

func TestFeedLinksFromHTMLEmpty(t *testing.T) {
	t.Parallel()
	if got := feedLinksFromHTML("https://example.com", nil); got != nil {
		t.Errorf("expected nil for empty body, got %+v", got)
	}
}

func TestApplyFreshness(t *testing.T) {
	t.Parallel()
	now := time.Now()
	cutoff := now.Add(-7 * 24 * time.Hour)
	fresh := now.Add(-1 * time.Hour)
	stale := now.Add(-30 * 24 * time.Hour)

	tests := []struct {
		name string
		in   checkpoint.Result
		want checkpoint.Status
	}{
		{"active feed", checkpoint.Result{Status: checkpoint.StatusStale, LatestPost: &fresh}, checkpoint.StatusActive},
		{"stale feed", checkpoint.Result{Status: checkpoint.StatusStale, LatestPost: &stale}, checkpoint.StatusStale},
		{"no_feed passes through", checkpoint.Result{Status: checkpoint.StatusNoFeed}, checkpoint.StatusNoFeed},
		{"error passes through", checkpoint.Result{Status: checkpoint.StatusError}, checkpoint.StatusError},
		{"nil latest_post → stale", checkpoint.Result{Status: checkpoint.StatusStale, LatestPost: nil}, checkpoint.StatusStale},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := ApplyFreshness(tt.in, cutoff)
			if got.Status != tt.want {
				t.Errorf("status = %q, want %q", got.Status, tt.want)
			}
		})
	}
}

func TestLatestItemDate(t *testing.T) {
	t.Parallel()
	t1 := time.Date(2026, 5, 10, 0, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 5, 15, 0, 0, 0, 0, time.UTC)
	t3 := time.Date(2026, 5, 12, 0, 0, 0, 0, time.UTC)

	feed := &gofeed.Feed{Items: []*gofeed.Item{
		{PublishedParsed: &t1},
		{UpdatedParsed: &t2},
		{PublishedParsed: &t3},
	}}
	got := latestItemDate(feed)
	if !got.Equal(t2) {
		t.Errorf("got %v, want %v", got, t2)
	}
}

func TestLatestItemDateEmptyFeed(t *testing.T) {
	t.Parallel()
	got := latestItemDate(&gofeed.Feed{})
	if !got.IsZero() {
		t.Errorf("empty feed should produce zero time, got %v", got)
	}
}

func TestItemTime(t *testing.T) {
	t.Parallel()
	pub := time.Date(2026, 5, 10, 0, 0, 0, 0, time.UTC)
	upd := time.Date(2026, 5, 15, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name string
		item *gofeed.Item
		want time.Time
	}{
		{"updated wins", &gofeed.Item{PublishedParsed: &pub, UpdatedParsed: &upd}, upd},
		{"only published", &gofeed.Item{PublishedParsed: &pub}, pub},
		{"neither", &gofeed.Item{}, time.Time{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := itemTime(tt.item); !got.Equal(tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestTimePtr(t *testing.T) {
	t.Parallel()
	if got := timePtr(time.Time{}); got != nil {
		t.Errorf("zero time → expected nil, got %v", got)
	}
	now := time.Now()
	got := timePtr(now)
	if got == nil || !got.Equal(now) {
		t.Errorf("non-zero time → expected ptr to same, got %v", got)
	}
}

func TestPostsFrom(t *testing.T) {
	t.Parallel()
	day := func(d int) *time.Time {
		tm := time.Date(2026, 5, d, 0, 0, 0, 0, time.UTC)
		return &tm
	}
	feed := &gofeed.Feed{Items: []*gofeed.Item{
		{Title: "old", Link: "https://a.example/old", PublishedParsed: day(1)},
		// Published wins over a later update: an edit must not bump the post.
		{Title: "edited", Link: "https://a.example/edited", PublishedParsed: day(2), UpdatedParsed: day(20)},
		{Title: "updated only", Link: "/relative", UpdatedParsed: day(3)},
		{Title: " multi\n line\ttitle\x1b[31m ", Link: "https://a.example/messy", PublishedParsed: day(4)},
		{Title: "undated", Link: "https://a.example/undated"},
		{Title: "no link", Link: "  ", PublishedParsed: day(5)},
		{Title: "bad scheme", Link: "javascript:alert(1)", PublishedParsed: day(6)},
		// The site address written twice is cut to one, also when the first
		// copy has no scheme; with nothing after the second, there is no post.
		{Title: "glued", Link: "https://a.examplehttps://a.example/glued", PublishedParsed: day(7)},
		{Title: "glued to nothing", Link: "https://a.examplehttps://", PublishedParsed: day(8)},
		{Title: "glued, no scheme", Link: "//a.examplehttps://a.example/rel", PublishedParsed: day(9)},
		// One link to the author's own machine among real ones is left out.
		{Title: "stray dev link", Link: "http://localhost:4000/stray", PublishedParsed: day(10)},
	}}

	got := postsFrom(feed, "https://a.example/feed.xml", 50)
	want := []checkpoint.Post{
		{Title: "glued, no scheme", URL: "https://a.example/rel", Date: *day(9)},
		{Title: "glued", URL: "https://a.example/glued", Date: *day(7)},
		{Title: "multi line title[31m", URL: "https://a.example/messy", Date: *day(4)},
		{Title: "updated only", URL: "https://a.example/relative", Date: *day(3)},
		{Title: "edited", URL: "https://a.example/edited", Date: *day(2)},
		{Title: "old", URL: "https://a.example/old", Date: *day(1)},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d posts, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("post %d: got %+v, want %+v", i, got[i], want[i])
		}
	}

	if capped := postsFrom(feed, "https://a.example/feed.xml", 2); len(capped) != 2 || capped[0] != want[0] || capped[1] != want[1] {
		t.Errorf("cap must keep the newest 2, got %+v", capped)
	}
	if none := postsFrom(feed, "https://a.example/feed.xml", 0); none != nil {
		t.Errorf("limit 0 must keep nothing, got %+v", none)
	}
}

func TestRepairLink(t *testing.T) {
	t.Parallel()
	type linkCase struct{ link, want string }
	for _, tt := range []linkCase{
		// The site address written twice: the last copy is the link.
		{"https://a.examplehttps://a.example/post/", "https://a.example/post/"},
		{"http://a.examplehttp://a.example/post", "http://a.example/post"},
		{"HTTPS://A.EXAMPLEHTTPS://A.EXAMPLE/Post", "HTTPS://A.EXAMPLE/Post"},
		{"https://a.examplehttp://b.example/post?x=1#y", "http://b.example/post?x=1#y"},
		{"https://https://a.example/post", "https://a.example/post"},
		{"https://a.examplehttps://a.examplehttps://a.example/x", "https://a.example/x"},
		// The same after a URL library dropped the empty port's colon.
		{"https://a.examplehttps//a.example/post", "https://a.example/post"},
		{"https://https//a.example/post", "https://a.example/post"},
		{"https://a.examplehttp//b.example/post", "http://b.example/post"},
		{"https://a.examplehttps//a.examplehttps//a.example/x", "https://a.example/x"},
		{"https://a.examplehttps//a.examplehttps://a.example/x", "https://a.example/x"},
		{"https://a.examplehttps://a.examplehttps//a.example/x", "https://a.example/x"},
		// A URL nested where a URL may be, and other look-alikes: untouched.
		{"https://web.archive.org/web/2024/https://b.example/x", "https://web.archive.org/web/2024/https://b.example/x"},
		{"https://a.example/?u=https://b.example/", "https://a.example/?u=https://b.example/"},
		{"https://a.example#https://b.example/", "https://a.example#https://b.example/"},
		{"https://a.example//double/slash", "https://a.example//double/slash"},
		{"https://shttp.example//x", "https://shttp.example//x"},
		{"https://a.example/post", "https://a.example/post"},
		{"/relative", "/relative"},
		{"", ""},
	} {
		if got := RepairLink(tt.link); got != tt.want {
			t.Errorf("RepairLink(%q) = %q, want %q", tt.link, got, tt.want)
		}
	}

	// Feed content is untrusted: one pass, however often the scheme repeats.
	start := time.Now()
	if got := RepairLink(strings.Repeat("https://", 1<<15)); got != "https://" {
		t.Errorf("256 KiB of schemes: got %d bytes, want the last scheme", len(got))
	}
	// Well under a second when linear, even with the race detector on.
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("256 KiB of schemes took %v; the repair must stay linear", took)
	}
}

func TestPublicPosts(t *testing.T) {
	t.Parallel()
	const blog = "https://blog.example///feed.xml"
	type postsCase struct {
		name, feed string
		in, want   []string
	}
	for _, tt := range []postsCase{
		{
			"built on a dev server: every link moves onto the feed's host", blog,
			[]string{"http://localhost:4000/a/?q=1#f", "http://127.0.0.1:4000/b", "http://0.0.0.0:4000/c", "http://[::1]:4000/d", "http://app.localhost/e", "http://192.168.1.5:4000/f", "http://127.0.0.1.:4000/g", "http://LOCALHOST/h", "http://me:pw@localhost:4000/i", "http://[::ffff:127.0.0.1]:4000/j"},
			[]string{"https://blog.example/a/?q=1#f", "https://blog.example/b", "https://blog.example/c", "https://blog.example/d", "https://blog.example/e", "https://blog.example/f", "https://blog.example/g", "https://blog.example/h", "https://blog.example/i", "https://blog.example/j"},
		},
		{
			"the feed's port is kept", "https://blog.example:8443/feed",
			[]string{"http://localhost:4000/a"},
			[]string{"https://blog.example:8443/a"},
		},
		{
			"mostly dev links and one link out: moved, and the link out stays", blog,
			[]string{"http://localhost:4000/a", "https://other.example/x", "http://localhost:4000/b"},
			[]string{"https://blog.example/a", "https://other.example/x", "https://blog.example/b"},
		},
		{
			"a stray dev link among real ones is left out", blog,
			[]string{"https://blog.example/a", "http://localhost:4321/", "https://other.example/b", "http://10.0.0.1/z", "https://blog.example/c"},
			[]string{"https://blog.example/a", "https://other.example/b", "https://blog.example/c"},
		},
		{
			"half is not most", blog,
			[]string{"http://localhost/a", "https://blog.example/b"},
			[]string{"https://blog.example/b"},
		},
		{
			"a link with no site is left out, never moved, however many there are", blog,
			[]string{"http://sveltekit-prerender/a", "https://posts/hello/", "https://https/c.example/x", "https:opaque", "http://wiki./d", "http://not a host/e", "https://blog.example/real"},
			[]string{"https://blog.example/real"},
		},
		{
			"and does not count toward a dev build", blog,
			[]string{"http://sveltekit-prerender/a", "http://localhost:4000/b", "https://blog.example/c"},
			[]string{"https://blog.example/c"},
		},
		{
			"public addresses and look-alike names stay", blog,
			[]string{"https://192.0.2.7/x", "https://[2606:4700::1111]/y", "https://localhost.example/z", "https://blog.example./t", "https://例え。jp/u"},
			[]string{"https://192.0.2.7/x", "https://[2606:4700::1111]/y", "https://localhost.example/z", "https://blog.example./t", "https://例え。jp/u"},
		},
		{
			"a feed on the reader's own machine is not judged", "https://127.0.0.1:8443/feed",
			[]string{"https://127.0.0.1:8443/a", "http://localhost:4000/b", "https://wiki/c"},
			[]string{"https://127.0.0.1:8443/a", "http://localhost:4000/b", "https://wiki/c"},
		},
		{
			"nor is a feed on an intranet name", "https://wiki/feed",
			[]string{"https://wiki/a", "http://localhost:4000/b"},
			[]string{"https://wiki/a", "http://localhost:4000/b"},
		},
		{"no posts", blog, nil, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			in := make([]checkpoint.Post, len(tt.in))
			for i, u := range tt.in {
				in[i] = checkpoint.Post{Title: u, URL: u}
			}
			urls := func(posts []checkpoint.Post) []string {
				out := make([]string, len(posts))
				for i, p := range posts {
					out[i] = p.URL
				}
				return out
			}
			got := PublicPosts(tt.feed, in)
			if !slices.Equal(urls(got), tt.want) {
				t.Errorf("got %q\nwant %q", urls(got), tt.want)
			}
			// On the way in and again when listed: the second time changes nothing.
			if again := PublicPosts(tt.feed, got); !slices.Equal(urls(again), urls(got)) {
				t.Errorf("applied twice: %q, once: %q", urls(again), urls(got))
			}
			// The caller's slice may be the posts cache: it is never written to.
			if !slices.Equal(urls(in), tt.in) {
				t.Errorf("input changed to %q", urls(in))
			}
		})
	}
}

// A dev-built feed through the whole of postsFrom: moved, then ordered and capped.
func TestPostsFromDevBuiltFeed(t *testing.T) {
	t.Parallel()
	day := func(d int) *time.Time {
		tm := time.Date(2026, 5, d, 0, 0, 0, 0, time.UTC)
		return &tm
	}
	feed := &gofeed.Feed{Items: []*gofeed.Item{
		{Title: "one", Link: "http://localhost:4000/one/", PublishedParsed: day(1)},
		{Title: "two", Link: "http://localhost:4000/two/", PublishedParsed: day(2)},
	}}
	got := postsFrom(feed, "https://blog.example/feed.xml", 1)
	if len(got) != 1 || got[0].URL != "https://blog.example/two/" {
		t.Errorf("got %+v, want the newest post on blog.example", got)
	}
}
