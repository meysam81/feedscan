package report

import (
	"fmt"
	"io"
	"net/url"
	"sort"
	"strings"
	"time"

	"feedscan/internal/checkpoint"
	"feedscan/internal/hn"
)

// futureSlack is how far ahead of now a post may be dated before it's treated
// as bogus (scheduled post, broken clock) and hidden. A day covers timezones.
const futureSlack = 24 * time.Hour

// ExcludeHosts drops the posts published on any of hosts or on a subdomain of
// one: "example.com" also covers "www.example.com", never "notexample.com".
// Matching ignores case; an entry pasted as a URL counts by its host.
func ExcludeHosts(posts []checkpoint.Post, hosts []string) []checkpoint.Post {
	var excluded []string
	for _, h := range hosts {
		h = strings.ToLower(strings.TrimSpace(h))
		if _, rest, ok := strings.Cut(h, "://"); ok {
			h = rest
		}
		if i := strings.IndexAny(h, "/:"); i >= 0 { // path or port
			h = h[:i]
		}
		if h != "" {
			excluded = append(excluded, h)
		}
	}
	if len(excluded) == 0 {
		return posts
	}

	out := make([]checkpoint.Post, 0, len(posts))
	for _, p := range posts {
		host := ""
		if u, err := url.Parse(p.URL); err == nil {
			host = strings.ToLower(u.Hostname())
		}
		skip := false
		for _, h := range excluded {
			if host == h || strings.HasSuffix(host, "."+h) {
				skip = true
				break
			}
		}
		if !skip {
			out = append(out, p)
		}
	}
	return out
}

// SelectPosts turns the merged posts of one or more checkpoints into the list
// to show: de-duplicated by URL, newest first, without future-dated posts.
// The input slice is left untouched.
// days > 0 keeps only posts from the last days days; limit > 0 caps the list.
func SelectPosts(posts []checkpoint.Post, now time.Time, days, limit int) []checkpoint.Post {
	latest := now.Add(futureSlack)
	var earliest time.Time
	if days > 0 {
		earliest = now.Add(-time.Duration(days) * 24 * time.Hour)
	}

	// Sort before de-duplicating: checkpoints arrive in map order, and two of
	// them may disagree on a URL's title or date. The newest copy wins, always.
	sorted := append([]checkpoint.Post(nil), posts...)
	sort.Slice(sorted, func(i, j int) bool {
		a, b := sorted[i], sorted[j]
		if !a.Date.Equal(b.Date) {
			return a.Date.After(b.Date)
		}
		if a.URL != b.URL {
			return a.URL < b.URL
		}
		return a.Title < b.Title
	})

	seen := make(map[string]struct{}, len(sorted))
	out := make([]checkpoint.Post, 0, len(sorted))
	for _, p := range sorted {
		if p.Date.After(latest) || p.Date.Before(earliest) {
			continue
		}
		if _, dup := seen[p.URL]; dup {
			continue
		}
		seen[p.URL] = struct{}{}
		out = append(out, p)
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

const (
	postTitleWidth = 50
	postURLWidth   = 40
)

// PostRow is one line of the posts listing: a post, and what the listing was
// asked to add about it. With nothing added it is written exactly as the post.
type PostRow struct {
	checkpoint.Post
	// HN is what Hacker News holds about the post; nil when that is not known
	// (not asked, or the lookup gave no answer).
	HN *hn.Story `json:"hn,omitempty"`
	// HNSubmit is the page that submits the post to Hacker News.
	HNSubmit string `json:"hn_submit_url,omitempty"`
}

// PostExtras names the optional table columns. JSON needs no such switch: a
// row's empty fields are left out.
type PostExtras struct {
	HN     bool // whether each post was submitted to Hacker News before
	Submit bool // each post's Hacker News submit link
}

// hnWidth fits "12345pts 1234c x12".
const hnWidth = 18

// ponytail: widths count runes, so double-width (CJK) titles misalign their
// row; switch to a display-width library if that ever matters.
var postColumns = []Column[PostRow]{
	{Name: "TITLE", Width: postTitleWidth, Get: func(p PostRow) string {
		if p.Title == "" {
			return "(untitled)"
		}
		return Truncate(p.Title, postTitleWidth)
	}},
	{Name: "URL", Width: postURLWidth, Get: func(p PostRow) string {
		u := strings.TrimPrefix(strings.TrimPrefix(p.URL, "https://"), "http://")
		return Truncate(u, postURLWidth)
	}},
	{Name: "DATE", Width: len(time.DateOnly), Get: func(p PostRow) string { return p.Date.UTC().Format(time.DateOnly) }},
}

// hnCell renders a post's Hacker News standing: "-" for never submitted, "?"
// for not known, else the best story's points and comments and how many times
// the link was submitted.
func hnCell(p PostRow) string {
	switch {
	case p.HN == nil:
		return "?"
	case p.HN.Submissions == 0:
		return "-"
	default:
		return fmt.Sprintf("%dpts %dc x%d", p.HN.Points, p.HN.Comments, p.HN.Submissions)
	}
}

// WritePosts writes the listing in the chosen format. The table shortens
// titles and URLs to fit and shows the extras asked for, the submit link in
// full; JSON carries everything in full.
func WritePosts(w io.Writer, format string, rows []PostRow, extras PostExtras) error {
	switch strings.ToLower(format) {
	case "table":
		cols := postColumns[:len(postColumns):len(postColumns)] // appending must copy
		if extras.HN {
			width := hnWidth
			if !extras.Submit {
				width = 0 // last column: no padding, so no trailing spaces
			}
			cols = append(cols, Column[PostRow]{Name: "HN", Width: width, Get: hnCell})
		}
		if extras.Submit {
			cols = append(cols, Column[PostRow]{Name: "SUBMIT", Get: func(p PostRow) string { return p.HNSubmit }})
		}
		return WriteTable(w, cols, rows)
	case "json", "":
		if rows == nil {
			rows = []PostRow{} // "[]", not "null"
		}
		return WriteJSON(w, rows)
	default:
		return fmt.Errorf("unknown format: %s", format)
	}
}
