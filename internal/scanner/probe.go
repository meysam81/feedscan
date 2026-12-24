package scanner

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/mmcdole/gofeed"
	"golang.org/x/net/html"

	"feedscan/internal/checkpoint"
)

// fallbackFeedPaths is tried in order if no <link rel="alternate"> is found.
// Stop at first parseable feed.
var fallbackFeedPaths = []string{
	"/feed",
	"/rss",
	"/feed.xml",
	"/rss.xml",
	"/atom.xml",
	"/index.xml",
	"/feeds/posts/default", // Blogger
	"/?feed=rss2",          // WordPress
}

// ProbeAll runs feed probing across todo with bounded concurrency and per-host
// serialization. After each batch completes, onBatch is invoked with the
// batch's results so callers can persist incrementally (so Ctrl-C mid-run
// doesn't lose progress) without paying for a save per URL.
// onBatch may be nil for callers that only want the aggregate return value.
// Progress lines are written to stderr.
func ProbeAll(ctx context.Context, client *http.Client, cfg *Config, todo []string, onBatch func([]checkpoint.Result)) []checkpoint.Result {
	hg := newHostGate(cfg.HostDelay)
	parser := gofeed.NewParser()
	parser.UserAgent = cfg.UserAgent

	results := make([]checkpoint.Result, 0, len(todo))

	for start := 0; start < len(todo); start += cfg.BatchSize {
		end := min(start+cfg.BatchSize, len(todo))
		batch := todo[start:end]

		sem := make(chan struct{}, cfg.Concurrency)
		var wg sync.WaitGroup
		var batchMu sync.Mutex
		batchResults := make([]checkpoint.Result, 0, len(batch))
		canceled := false

		for _, u := range batch {
			select {
			case <-ctx.Done():
				canceled = true
			default:
			}
			if canceled {
				break
			}
			wg.Add(1)
			sem <- struct{}{}
			go func(target string) {
				defer wg.Done()
				defer func() { <-sem }()
				r := probeOne(ctx, client, parser, cfg, target, hg)
				batchMu.Lock()
				batchResults = append(batchResults, r)
				batchMu.Unlock()
			}(u)
		}
		wg.Wait()
		results = append(results, batchResults...)
		if onBatch != nil && len(batchResults) > 0 {
			onBatch(batchResults)
		}
		if canceled {
			fmt.Fprintf(os.Stderr, "batch %d-%d/%d canceled\n", start, end, len(todo))
			return results
		}
		fmt.Fprintf(os.Stderr, "batch %d-%d/%d done\n", start, end, len(todo))
	}
	return results
}

// probeOne discovers a feed for target and evaluates the latest post.
func probeOne(ctx context.Context, client *http.Client, parser *gofeed.Parser, cfg *Config, target string, hg *hostGate) checkpoint.Result {
	now := time.Now()
	r := checkpoint.Result{URL: target, CheckedAt: &now}

	feedURL, feedBody, err := discoverFeed(ctx, client, cfg, target, hg)
	if err != nil {
		r.Status = checkpoint.StatusError
		r.Error = err.Error()
		return r
	}
	if feedURL == "" {
		r.Status = checkpoint.StatusNoFeed
		return r
	}
	r.FeedURL = feedURL

	feed, err := parser.ParseString(string(feedBody))
	if err != nil {
		r.Status = checkpoint.StatusError
		r.Error = fmt.Sprintf("parse feed: %v", err)
		return r
	}

	r.ItemCount = len(feed.Items)
	r.LatestPost = timePtr(latestItemDate(feed))
	r.Posts = postsFrom(feed, feedURL, cfg.MaxPosts)
	// Status (active/stale) is set by ApplyFreshness after the cutoff is known.
	r.Status = checkpoint.StatusStale
	return r
}

// discoverFeed tries the page's <link rel="alternate"> first, then a fallback
// list of common paths. Returns the feed URL and raw bytes on success.
func discoverFeed(ctx context.Context, client *http.Client, cfg *Config, target string, hg *hostGate) (string, []byte, error) {
	if err := hg.wait(ctx, target); err != nil {
		return "", nil, err
	}
	res, err := fetch(ctx, client, cfg, target)
	if err != nil {
		return "", nil, fmt.Errorf("fetch homepage: %w", err)
	}
	var body []byte
	if res.StatusCode < 400 {
		body = res.Body
	}
	// Don't give up on >=400 — we can still try fallback paths.

	candidates := feedLinksFromHTML(target, body)
	candidates = append(candidates, fallbackPathsFor(target)...)

	for _, c := range candidates {
		if err := hg.wait(ctx, c); err != nil {
			return "", nil, err
		}
		fr, err := fetch(ctx, client, cfg, c)
		if err != nil {
			continue
		}
		if fr.StatusCode >= 400 || len(fr.Body) == 0 {
			continue
		}
		if looksLikeFeed(fr.Body, fr.ContentType) {
			return c, fr.Body, nil
		}
	}
	return "", nil, nil
}

func feedLinksFromHTML(base string, body []byte) []string {
	if len(body) == 0 {
		return nil
	}
	baseURL, err := url.Parse(base)
	if err != nil {
		return nil
	}
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return nil
	}

	var out []string
	var visit func(*html.Node)
	visit = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "link" {
			var rel, typ, href string
			for _, a := range n.Attr {
				switch strings.ToLower(a.Key) {
				case "rel":
					rel = strings.ToLower(a.Val)
				case "type":
					typ = strings.ToLower(a.Val)
				case "href":
					href = strings.TrimSpace(a.Val)
				}
			}
			if rel == "alternate" && href != "" &&
				(strings.Contains(typ, "rss") || strings.Contains(typ, "atom") || strings.Contains(typ, "xml")) {
				if ref, err := baseURL.Parse(href); err == nil && ref.Scheme == "https" {
					out = append(out, ref.String())
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			visit(c)
		}
	}
	visit(doc)
	return out
}

func fallbackPathsFor(target string) []string {
	u, err := url.Parse(target)
	if err != nil {
		return nil
	}
	root := u.Scheme + "://" + u.Host
	out := make([]string, 0, len(fallbackFeedPaths))
	for _, p := range fallbackFeedPaths {
		out = append(out, root+p)
	}
	return out
}

// looksLikeFeed is a fast sniff: content type or leading XML markers.
func looksLikeFeed(body []byte, contentType string) bool {
	ct := strings.ToLower(contentType)
	if strings.Contains(ct, "xml") || strings.Contains(ct, "rss") || strings.Contains(ct, "atom") {
		return true
	}
	head := body
	if len(head) > 512 {
		head = head[:512]
	}
	s := strings.ToLower(string(head))
	return strings.Contains(s, "<rss") || strings.Contains(s, "<feed") || strings.Contains(s, "<?xml")
}

func latestItemDate(feed *gofeed.Feed) time.Time {
	var latest time.Time
	for _, item := range feed.Items {
		t := itemTime(item)
		if t.After(latest) {
			latest = t
		}
	}
	return latest
}

func itemTime(item *gofeed.Item) time.Time {
	if item.UpdatedParsed != nil {
		return *item.UpdatedParsed
	}
	if item.PublishedParsed != nil {
		return *item.PublishedParsed
	}
	return time.Time{}
}

// gluedLink matches a link whose host runs straight into a second URL, as in
// "https://a.examplehttps://a.example/post": what a feed template makes of an
// absolute permalink it prefixes with the site's address once more. The colon
// of a later copy is optional: a URL library that read the glued link writes
// it back as "https://a.examplehttps//a.example/post". No public host ends in
// "http" or "https" with "//" after it; only a single-label one could
// ("http://nghttp//x"), and that is no site a feed links to. One match finds
// the last copy, however many there are: feed content must not decide how
// long this takes. The scheme is spelled out letter by letter because (?i)
// would also take the long s for "s".
var gluedLink = regexp.MustCompile(`^[Hh][Tt][Tt][Pp][Ss]?:(?://[^/?#]*?([Hh][Tt][Tt][Pp][Ss]?):?)+(//.*)$`)

// RepairLink returns the URL a feed meant by the absolute URL link: the last
// of the URLs glued together, or link itself when it is not glued. A URL
// nested after a slash or in a query is part of the link and stays.
func RepairLink(link string) string {
	if m := gluedLink.FindStringSubmatch(link); m != nil {
		return m[1] + ":" + m[2]
	}
	return link
}

// ownMachine reports whether host is the feed author's own machine or network:
// "localhost", a name under ".localhost", or an address that is not a public
// one (loopback, unspecified, private, link-local, multicast, broadcast).
func ownMachine(host string) bool {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if addr, err := netip.ParseAddr(host); err == nil {
		return !addr.IsGlobalUnicast() || addr.IsPrivate()
	}
	return host == "localhost" || strings.HasSuffix(host, ".localhost")
}

// noSite reports whether host names no site at all: it is empty, or a name
// without a dot ("sveltekit-prerender", or "https" left over from a mangled
// link). The dots a browser accepts in an internationalised name count.
func noSite(host string) bool {
	host = strings.TrimSuffix(host, ".")
	if _, err := netip.ParseAddr(host); err == nil {
		return false
	}
	return !strings.ContainsAny(host, ".。．｡")
}

// PublicPosts returns the posts of the feed at feedURL that a reader can open.
//
// A link to the author's own machine or private network
// ("http://localhost:4000/post") is what a site built on a dev server writes
// everywhere, so when most of the feed's links are such, they are moved onto
// the feed's own host, keeping their path and query. Otherwise such a link is
// a stray, and its post is left out. A link whose host is no site at all is
// always left out: there is no telling where it was meant to point.
//
// A feed that itself lives on such a host is returned as it is: whoever
// reached it is inside its network. posts is never written to, and the result
// of a second call on the result is the same list.
func PublicPosts(feedURL string, posts []checkpoint.Post) []checkpoint.Post {
	feed, err := url.Parse(feedURL)
	if err != nil || ownMachine(feed.Hostname()) || noSite(feed.Hostname()) {
		return posts
	}
	dev := make(map[int]*url.URL) // by index: links to the author's own machine
	dead := make(map[int]bool)    // by index: links that lead nowhere
	for i, p := range posts {
		link, err := url.Parse(p.URL)
		switch {
		case err != nil:
			dead[i] = true
		case ownMachine(link.Hostname()):
			dev[i] = link
		case noSite(link.Hostname()):
			dead[i] = true
		}
	}
	if len(dev) == 0 && len(dead) == 0 {
		return posts
	}
	move := 2*len(dev) > len(posts)
	out := make([]checkpoint.Post, 0, len(posts))
	for i, p := range posts {
		link, isDev := dev[i]
		switch {
		case dead[i], isDev && !move:
			continue
		case isDev:
			link.Scheme, link.Host, link.User = feed.Scheme, feed.Host, nil
			p.URL = link.String()
		}
		out = append(out, p)
	}
	return out
}

// postsFrom returns the feed's newest limit items as posts, newest first.
// Feed content is untrusted: items without a date (can't be ordered) or
// without an http(s) link are dropped, relative links are resolved against
// the feed URL, a site address written twice is cut to one, links nobody but
// the author can open are moved or dropped (see PublicPosts), and titles are
// flattened to one printable line.
func postsFrom(feed *gofeed.Feed, feedURL string, limit int) []checkpoint.Post {
	base, err := url.Parse(feedURL)
	if err != nil || limit <= 0 {
		return nil
	}
	var out []checkpoint.Post
	for _, item := range feed.Items {
		date := postTime(item)
		if date.IsZero() {
			continue
		}
		raw := strings.TrimSpace(item.Link)
		if raw == "" { // would otherwise resolve to the feed URL itself
			continue
		}
		link, err := base.Parse(raw)
		if err != nil {
			continue
		}
		// Repaired once absolute: a glued link may itself start as "//host".
		link, err = url.Parse(RepairLink(link.String()))
		if err != nil || link.Host == "" || (link.Scheme != "https" && link.Scheme != "http") {
			continue
		}
		out = append(out, checkpoint.Post{Title: cleanTitle(item.Title), URL: link.String(), Date: date})
	}
	out = PublicPosts(feedURL, out)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Date.After(out[j].Date) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

// postTime is when the post was published, falling back to its last update.
// The reverse of itemTime: an edited old post must not look new in the list.
func postTime(item *gofeed.Item) time.Time {
	if item.PublishedParsed != nil {
		return *item.PublishedParsed
	}
	if item.UpdatedParsed != nil {
		return *item.UpdatedParsed
	}
	return time.Time{}
}

// cleanTitle collapses whitespace runs and drops control characters so a
// title can't break a table row or smuggle terminal escapes.
func cleanTitle(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

// ApplyFreshness sets active/stale based on cutoff. Other statuses pass through.
func ApplyFreshness(r checkpoint.Result, cutoff time.Time) checkpoint.Result {
	if r.Status != checkpoint.StatusStale && r.Status != checkpoint.StatusActive {
		return r
	}
	if r.LatestPost != nil && r.LatestPost.After(cutoff) {
		r.Status = checkpoint.StatusActive
	} else {
		r.Status = checkpoint.StatusStale
	}
	return r
}

func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}
