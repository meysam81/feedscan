// Package hn answers two questions about a link and Hacker News: has it been
// submitted before, and what is the URL that submits it now.
//
// The first asks the Algolia HN Search API, which needs no account or key.
// Its search is by word, not by URL: it finds nothing for a link stored under
// another scheme or with a "www.", and it finds every longer URL that starts
// the same way. Key is what makes the answer exact on both counts.
package hn

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	json "github.com/goccy/go-json"
)

// DefaultBaseURL is the Algolia HN Search API.
const DefaultBaseURL = "https://hn.algolia.com/api/v1"

const (
	itemURL   = "https://news.ycombinator.com/item?id="
	submitURL = "https://news.ycombinator.com/submitlink"
	// pageSize is how many matches one lookup reads. A link's own submissions
	// are a handful; only a URL that many others start with (a site's front
	// page) has more matches than this, and then the answer is ErrTooManyMatches.
	pageSize = 100
	// maxBody caps a response; a full page of hits is well under 100 KiB.
	maxBody = 4 << 20
)

// ErrTooManyMatches means the search matched more stories than one lookup
// reads and none of those read was the link itself: it may or may not have
// been submitted.
var ErrTooManyMatches = errors.New("too many similar links on Hacker News to tell")

// Key is the form two URLs share when they are the same link to a reader:
// without scheme, "www.", fragment or trailing slash, the host in lower case.
// The query string stays, since it often names the page ("?v=", "?id=").
// It is "" for anything that is not an absolute URL.
//
// ponytail: nothing else is evened out, so a link submitted with tracking
// parameters (utm_*), an explicit default port (":443"), a trailing dot on the
// host, or the same escape written differently ("%2f", "%2F") counts as
// another link, and reads as "not submitted". Normalize those here if they
// show up.
func Key(rawURL string) string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Host == "" {
		return ""
	}
	key := strings.TrimPrefix(strings.ToLower(u.Host), "www.") + strings.TrimSuffix(u.EscapedPath(), "/")
	if u.RawQuery != "" {
		key += "?" + u.RawQuery
	}
	return key
}

// SubmitURL is the Hacker News page that submits rawURL, with the link and
// title filled in. Nothing is sent until the reader presses submit there.
func SubmitURL(rawURL, title string) string {
	// Spaces as %20, not "+": what Hacker News' own bookmarklet sends.
	escape := func(s string) string { return strings.ReplaceAll(url.QueryEscape(s), "+", "%20") }
	link := submitURL + "?u=" + escape(rawURL)
	if title = strings.TrimSpace(title); title != "" {
		link += "&t=" + escape(title)
	}
	return link
}

// Story is what Hacker News holds about one link. Submissions counts the
// stories that link to it, among the matches one lookup reads: for a link
// submitted more often than that it is a lower bound. The other fields
// describe the story with the most points and are empty when Submissions is 0.
type Story struct {
	Submissions int `json:"submissions"`
	// URL is the story's discussion page.
	URL      string     `json:"url,omitempty"`
	Points   int        `json:"points,omitempty"`
	Comments int        `json:"comments,omitempty"`
	Date     *time.Time `json:"date,omitempty"`
}

// Client looks links up. The zero value is not usable: HTTP is required.
type Client struct {
	HTTP      *http.Client
	UserAgent string
	// BaseURL replaces DefaultBaseURL when set.
	BaseURL string
}

// searchResponse is the part of an Algolia search answer a lookup reads.
type searchResponse struct {
	NbHits int `json:"nbHits"`
	Hits   []struct {
		ObjectID    string `json:"objectID"`
		URL         string `json:"url"`
		Points      int    `json:"points"`
		NumComments int    `json:"num_comments"`
		CreatedAtI  int64  `json:"created_at_i"`
	} `json:"hits"`
}

// Lookup reports the stories that link to rawURL, in any of the forms Key
// treats as one. A Story with Submissions 0 means the link was not found; an
// error means the question went unanswered, never "not found".
func (c *Client) Lookup(ctx context.Context, rawURL string) (story Story, err error) {
	key := Key(rawURL)
	if key == "" {
		return Story{}, fmt.Errorf("hn lookup %q: not an absolute URL", rawURL)
	}
	base := c.BaseURL
	if base == "" {
		base = DefaultBaseURL
	}
	q := url.Values{
		"query":                        {key},
		"restrictSearchableAttributes": {"url"},
		"tags":                         {"story"},
		"typoTolerance":                {"false"},
		"hitsPerPage":                  {strconv.Itoa(pageSize)},
		"attributesToRetrieve":         {"url,points,num_comments,created_at_i"},
		"attributesToHighlight":        {""},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/search?"+q.Encode(), nil)
	if err != nil {
		return Story{}, err
	}
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	req.Header.Set("Accept", "application/json")

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return Story{}, fmt.Errorf("hn lookup %s: %w", key, err)
	}
	defer func() {
		if cerr := resp.Body.Close(); cerr != nil {
			err = errors.Join(err, fmt.Errorf("hn lookup %s: close body: %w", key, cerr))
		}
	}()
	// Anything but 200 (rate limited, down) is no answer at all.
	if resp.StatusCode != http.StatusOK {
		return Story{}, fmt.Errorf("hn lookup %s: HTTP %d", key, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return Story{}, fmt.Errorf("hn lookup %s: %w", key, err)
	}
	var res searchResponse
	if err := json.Unmarshal(body, &res); err != nil {
		return Story{}, fmt.Errorf("hn lookup %s: %w", key, err)
	}

	for _, h := range res.Hits {
		if Key(h.URL) != key {
			continue // a longer URL that only starts like ours
		}
		story.Submissions++
		if story.Submissions > 1 && h.Points <= story.Points {
			continue
		}
		date := time.Unix(h.CreatedAtI, 0).UTC()
		story.URL, story.Points, story.Comments, story.Date = itemURL+h.ObjectID, h.Points, h.NumComments, &date
	}
	// More matches than were read: the link itself may be among the unread.
	if story.Submissions == 0 && res.NbHits > len(res.Hits) {
		return Story{}, fmt.Errorf("hn lookup %s: %w", key, ErrTooManyMatches)
	}
	return story, nil
}
