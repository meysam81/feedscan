package hn

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestKey(t *testing.T) {
	const want = "example.com/some/post"
	same := []string{
		"https://example.com/some/post",
		"http://example.com/some/post",
		"https://www.example.com/some/post",
		"http://WWW.Example.COM/some/post",
		"https://example.com/some/post/",
		"https://example.com/some/post#comments",
		"https://example.com/some/post/#top",
		"  https://example.com/some/post\n",
	}
	for _, in := range same {
		if got := Key(in); got != want {
			t.Errorf("Key(%q) = %q, want %q", in, got, want)
		}
	}

	cases := []struct{ in, want string }{
		{"https://example.com", "example.com"},
		{"https://example.com/", "example.com"},
		{"https://www.example.com/#x", "example.com"},
		// The query string names the page; the slash before it is still noise.
		{"https://www.youtube.com/watch?v=dQw4w9WgXcQ", "youtube.com/watch?v=dQw4w9WgXcQ"},
		{"https://example.com/p/?id=7#frag", "example.com/p?id=7"},
		{"https://example.com/?p=42", "example.com?p=42"},
		// A path is case-sensitive, a subdomain is its own site, a port too.
		{"https://example.com/Some/Post", "example.com/Some/Post"},
		{"https://blog.example.com/post", "blog.example.com/post"},
		{"https://example.com:8443/post", "example.com:8443/post"},
		// Only a leading "www." is dropped.
		{"https://wwwexample.com/a", "wwwexample.com/a"},
		{"https://my.www.example.com/a", "my.www.example.com/a"},
		// Escapes are kept as written, never decoded into another URL.
		{"https://example.com/a%20b/caf%C3%A9", "example.com/a%20b/caf%C3%A9"},
		// Not absolute URLs.
		{"", ""},
		{"   ", ""},
		{"example.com/some/post", ""},
		{"/some/post", ""},
		{"mailto:someone@example.com", ""},
		{"https://", ""},
		{"://nope", ""},
		{"https://exa mple.com/%zz", ""},
	}
	for _, c := range cases {
		if got := Key(c.in); got != c.want {
			t.Errorf("Key(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestSubmitURL(t *testing.T) {
	const post = "https://example.com/a b/?x=1&y=2#frag"
	got := SubmitURL(post, "Tom & Jerry: 100% «fun»?")
	u, err := url.Parse(got)
	if err != nil {
		t.Fatalf("not a URL: %v", err)
	}
	if u.Scheme != "https" || u.Host != "news.ycombinator.com" || u.Path != "/submitlink" {
		t.Errorf("wrong page: %s", got)
	}
	// What HN reads back must be exactly what went in.
	if q := u.Query(); q.Get("u") != post || q.Get("t") != "Tom & Jerry: 100% «fun»?" || len(q) != 2 {
		t.Errorf("query does not round-trip: %v", q)
	}
	if strings.ContainsAny(u.RawQuery, " #") {
		t.Errorf("unescaped characters in %q", u.RawQuery)
	}
	// Spaces go as %20, as Hacker News' own bookmarklet sends them; a real
	// plus sign stays a plus sign.
	if got := SubmitURL("https://example.com/c++ faq", "C++ in 5 minutes"); got != "https://news.ycombinator.com/submitlink?u=https%3A%2F%2Fexample.com%2Fc%2B%2B%20faq&t=C%2B%2B%20in%205%20minutes" {
		t.Errorf("got %s", got)
	}

	// The post's own URL is submitted, not its Key.
	if got := SubmitURL("http://www.example.com/p/", "T"); got != "https://news.ycombinator.com/submitlink?u=http%3A%2F%2Fwww.example.com%2Fp%2F&t=T" {
		t.Errorf("got %s", got)
	}
	// An untitled post leaves the title for HN to fill in.
	for _, title := range []string{"", "  \t"} {
		if got := SubmitURL("https://example.com/p", title); got != "https://news.ycombinator.com/submitlink?u=https%3A%2F%2Fexample.com%2Fp" {
			t.Errorf("title %q: got %s", title, got)
		}
	}
}

// hit renders one Algolia hit.
func hit(id int, link string, points, comments int, created int64) string {
	return fmt.Sprintf(`{"objectID":"%d","url":%q,"points":%d,"num_comments":%d,"created_at_i":%d}`, id, link, points, comments, created)
}

// algolia serves body for every search and records the last request.
func algolia(t *testing.T, status int, body string) (c *Client, last *atomic.Pointer[http.Request]) {
	t.Helper()
	last = new(atomic.Pointer[http.Request])
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		last.Store(r)
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)
	return &Client{HTTP: srv.Client(), UserAgent: "feedscan-test", BaseURL: srv.URL}, last
}

func TestLookupCountsEveryFormOfTheLinkAndNothingElse(t *testing.T) {
	c, last := algolia(t, http.StatusOK, `{"nbHits":8,"hits":[`+strings.Join([]string{
		hit(1, "http://www.example.com/great", 5, 1, 1500000000),
		hit(2, "https://example.com/great", 1008, 432, 1688169600),
		hit(3, "https://example.com/great/", 94, 69, 1700000000),
		hit(4, "https://EXAMPLE.com/great#top", 3, 0, 1710000000),
		// What a search by word also returns: longer URLs, other pages.
		hit(5, "https://example.com/greatwork.html", 9999, 9, 1600000000),
		hit(6, "https://example.com/great/part-2", 9999, 9, 1600000000),
		hit(7, "https://example.com/great?page=2", 9999, 9, 1600000000),
		hit(8, "", 9999, 9, 1600000000), // an Ask HN: no link at all
	}, ",")+`]}`)

	got, err := c.Lookup(context.Background(), "https://www.example.com/great/")
	if err != nil {
		t.Fatalf("lookup: %v", err)
	}
	if got.Submissions != 4 {
		t.Errorf("submissions: got %d, want 4 (the nbHits of 8 counts near-misses)", got.Submissions)
	}
	if got.URL != "https://news.ycombinator.com/item?id=2" || got.Points != 1008 || got.Comments != 432 {
		t.Errorf("want the story with the most points, got %+v", got)
	}
	if want := time.Unix(1688169600, 0).UTC(); got.Date == nil || !got.Date.Equal(want) {
		t.Errorf("date: got %v, want %v", got.Date, want)
	}

	// The request searches by Key, in URLs only, among stories only.
	r := last.Load()
	q := r.URL.Query()
	if r.URL.Path != "/search" || q.Get("query") != "example.com/great" {
		t.Errorf("searched %s for %q, want /search for the Key", r.URL.Path, q.Get("query"))
	}
	for name, want := range map[string]string{
		"restrictSearchableAttributes": "url",
		"tags":                         "story",
		"typoTolerance":                "false",
		"hitsPerPage":                  "100",
	} {
		if q.Get(name) != want {
			t.Errorf("%s: got %q, want %q", name, q.Get(name), want)
		}
	}
	if ua := r.Header.Get("User-Agent"); ua != "feedscan-test" {
		t.Errorf("User-Agent: got %q", ua)
	}
}

func TestLookupNotSubmitted(t *testing.T) {
	for name, body := range map[string]string{
		"no hits":          `{"nbHits":0,"hits":[]}`,
		"only near-misses": `{"nbHits":2,"hits":[` + hit(1, "https://example.com/post-2", 50, 3, 1600000000) + `,` + hit(2, "https://example.com/post/more", 7, 0, 1600000000) + `]}`,
	} {
		c, _ := algolia(t, http.StatusOK, body)
		got, err := c.Lookup(context.Background(), "https://example.com/post")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got != (Story{}) {
			t.Errorf("%s: want the zero Story, got %+v", name, got)
		}
	}
}

func TestLookupASingleStoryWithNoPointsIsStillFound(t *testing.T) {
	c, _ := algolia(t, http.StatusOK, `{"nbHits":1,"hits":[`+hit(77, "https://example.com/post", 0, 0, 1600000000)+`]}`)
	got, err := c.Lookup(context.Background(), "https://example.com/post")
	if err != nil {
		t.Fatal(err)
	}
	if got.Submissions != 1 || got.URL != "https://news.ycombinator.com/item?id=77" || got.Date == nil {
		t.Errorf("got %+v", got)
	}
}

// A site's front page matches every story of the site. When the page read
// does not hold the link, the rest might: that is not "never submitted".
func TestLookupMoreMatchesThanReadIsUnknown(t *testing.T) {
	c, _ := algolia(t, http.StatusOK, `{"nbHits":568,"hits":[`+hit(1, "https://example.com/a", 9, 9, 1600000000)+`,`+hit(2, "https://example.com/b", 9, 9, 1600000000)+`]}`)
	if got, err := c.Lookup(context.Background(), "https://example.com/"); !errors.Is(err, ErrTooManyMatches) {
		t.Errorf("want ErrTooManyMatches, got %+v, %v", got, err)
	}

	// Found on the page read: an answer, whatever was left unread.
	c, _ = algolia(t, http.StatusOK, `{"nbHits":568,"hits":[`+hit(1, "https://example.com/a", 9, 9, 1600000000)+`,`+hit(2, "http://example.com", 40, 9, 1600000000)+`]}`)
	got, err := c.Lookup(context.Background(), "https://example.com/")
	if err != nil || got.Submissions != 1 || got.Points != 40 {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestLookupFailuresAreErrorsNeverNotFound(t *testing.T) {
	for name, tc := range map[string]struct {
		status int
		body   string
	}{
		"rate limited": {http.StatusTooManyRequests, `{"message":"slow down"}`},
		"forbidden":    {http.StatusForbidden, ``},
		"server error": {http.StatusInternalServerError, `{"nbHits":0,"hits":[]}`},
		"not json":     {http.StatusOK, `<html>maintenance</html>`},
		"cut short":    {http.StatusOK, `{"nbHits":1,"hits":[{"objectID":"1","url":"https://exa`},
		"empty":        {http.StatusOK, ``},
	} {
		c, _ := algolia(t, tc.status, tc.body)
		if got, err := c.Lookup(context.Background(), "https://example.com/post"); err == nil {
			t.Errorf("%s: want an error, got %+v", name, got)
		}
	}
}

func TestLookupUnreachableOrCanceled(t *testing.T) {
	c, last := algolia(t, http.StatusOK, `{"nbHits":0,"hits":[]}`)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.Lookup(ctx, "https://example.com/post"); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled: got %v", err)
	}
	if last.Load() != nil {
		t.Error("a canceled lookup must not reach the server")
	}

	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	c = &Client{HTTP: http.DefaultClient, BaseURL: gone.URL}
	if _, err := c.Lookup(context.Background(), "https://example.com/post"); err == nil {
		t.Error("unreachable server: want an error")
	}
}

func TestLookupRefusesWhatIsNotAURL(t *testing.T) {
	c, last := algolia(t, http.StatusOK, `{"nbHits":0,"hits":[]}`)
	for _, in := range []string{"", "not a url", "/relative/path"} {
		if _, err := c.Lookup(context.Background(), in); err == nil {
			t.Errorf("Lookup(%q): want an error", in)
		}
	}
	if last.Load() != nil {
		t.Error("nothing to search for must mean no request")
	}
}

func TestLookupDefaultsToAlgolia(t *testing.T) {
	var asked string
	c := &Client{HTTP: &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		asked = r.URL.Scheme + "://" + r.URL.Host + r.URL.Path
		return nil, errors.New("stop here")
	})}}
	if _, err := c.Lookup(context.Background(), "https://example.com/post"); err == nil {
		t.Fatal("want the transport's error")
	}
	if asked != "https://hn.algolia.com/api/v1/search" {
		t.Errorf("asked %s", asked)
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
