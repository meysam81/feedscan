package posts

import (
	"context"
	"fmt"
	"io"
	"time"

	"feedscan/internal/hn"
	"feedscan/internal/postcache"
	"feedscan/internal/report"
	"feedscan/internal/scanner"
)

// hnBaseURL is where Hacker News lookups go. A variable only so tests can
// stand in for the search API.
var hnBaseURL = hn.DefaultBaseURL

// hnConcurrency caps the lookups in flight whatever --concurrency says: that
// flag is sized for hundreds of hosts, and these all go to one.
const hnConcurrency = 8

// hnOptions is what the listing's flags say about Hacker News lookups.
type hnOptions struct {
	cached      bool          // never ask: remembered answers only
	refresh     bool          // ask again whatever the age of an answer
	maxAge      time.Duration // ask again once an answer is this old
	max         int           // most lookups in one run; 0 = no cap
	concurrency int
	timeout     time.Duration
	cacheFile   string
}

// checkHN sets each row's HN to what Hacker News holds about the post. It asks
// only about posts the cache has no recent answer for, never more than o.max
// of them, and saves the cache when it learned something. A lookup that fails
// keeps the post's last answer, if it ever had one; a row left nil is a post
// nothing is known about. Problems are reported on stderr: only an interrupted
// run is an error.
func checkHN(ctx context.Context, stderr io.Writer, cache *postcache.Cache, rows []report.PostRow, now time.Time, o hnOptions) error {
	// Two rows may be one link to Hacker News (http and https, say): one lookup.
	type link struct {
		key, url string
		rows     []int
	}
	var links []*link
	byKey := make(map[string]*link, len(rows))
	for i, r := range rows {
		key := hn.Key(r.URL)
		if key == "" {
			continue // not a URL: nothing to ask about
		}
		l, seen := byKey[key]
		if !seen {
			l = &link{key: key, url: r.URL}
			byKey[key] = l
			links = append(links, l)
		}
		l.rows = append(l.rows, i)
	}
	set := func(l *link, s hn.Story) {
		for _, i := range l.rows {
			rows[i].HN = &s
		}
	}

	// Never answered comes before answered long ago, so that under the cap
	// every post gets its first answer before any gets a second.
	//
	// ponytail: a lookup that fails is not an answer, so a post that fails
	// every time (a site's front page) is asked about on every run. Remember
	// "cannot tell" for a while if such posts ever crowd out the rest.
	var due, again []*link
	for _, l := range links {
		c, known := cache.HN[l.key]
		if known {
			set(l, c.Story)
		}
		switch {
		case o.cached:
		case !known:
			due = append(due, l)
		case stale(c.CheckedAt, now, o.maxAge, o.refresh):
			again = append(again, l)
		}
	}
	due = append(due, again...)
	left := 0
	if o.max > 0 && len(due) > o.max {
		left = len(due) - o.max
		due = due[:o.max]
	}

	if len(due) > 0 {
		client := &hn.Client{
			HTTP:      newHTTPClient(&scanner.Config{Timeout: o.timeout}),
			UserAgent: scanner.DefaultUserAgent,
			BaseURL:   hnBaseURL,
		}
		type answer struct {
			story hn.Story
			err   error
		}
		tick, done := progress(stderr, "checking", "posts on Hacker News", len(due), isTerminal(stderr))
		answers := scanner.Parallel(min(o.concurrency, hnConcurrency), due, func(l *link) answer {
			if err := ctx.Err(); err != nil {
				return answer{err: err}
			}
			story, err := client.Lookup(ctx, l.url)
			if tick != nil {
				tick()
			}
			return answer{story, err}
		})
		done()

		failed := 0
		for i, a := range answers {
			if a.err != nil {
				failed++
				continue
			}
			cache.HN[due[i].key] = postcache.HNCheck{CheckedAt: now, Story: a.story}
			set(due[i], a.story)
		}
		// Answers cost requests against an hourly limit: keep those an
		// interrupted run did get.
		if failed < len(due) {
			if err := cache.Save(o.cacheFile); err != nil {
				fmt.Fprintf(stderr, "warning: posts cache not saved: %v\n", err)
			}
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if failed > 0 {
			fmt.Fprintf(stderr, "%d of %d posts could not be checked on Hacker News\n", failed, len(due))
		}
	}

	if left > 0 {
		fmt.Fprintf(stderr, "%d posts left to check on Hacker News (--hn-max %d); run again for the next ones\n", left, o.max)
	}
	if o.cached {
		unknown := 0
		for _, r := range rows {
			if r.HN == nil {
				unknown++
			}
		}
		if unknown > 0 {
			fmt.Fprintf(stderr, "%d posts never checked on Hacker News; run without --cached to check them\n", unknown)
		}
	}
	return nil
}
