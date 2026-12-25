package posts

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	json "github.com/goccy/go-json"

	"feedscan/internal/hn"
	"feedscan/internal/postcache"
	"feedscan/internal/report"
)

// story is one Hacker News story in the fake search API.
type story struct {
	id               int
	url              string
	points, comments int
}

// fakeHN stands in for the Algolia search API. A search answers with the
// stories filed under the query (the hn.Key of the link searched for).
type fakeHN struct {
	mu      sync.Mutex
	stories map[string][]story
	nbHits  map[string]int // per query: claim more matches than are returned
	status  int            // when set, every search answers with it instead
	asked   []string
	onAsk   func() // called during each search, if set

	inFlight, peak atomic.Int32
}

// newFakeHN starts the fake and points the command's lookups at it.
func newFakeHN(t *testing.T) *fakeHN {
	t.Helper()
	f := &fakeHN{stories: map[string][]story{}, nbHits: map[string]int{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := f.inFlight.Add(1)
		defer f.inFlight.Add(-1)
		for old := f.peak.Load(); n > old && !f.peak.CompareAndSwap(old, n); old = f.peak.Load() {
		}
		query := r.URL.Query().Get("query")
		f.mu.Lock()
		f.asked = append(f.asked, query)
		status, found, nb, onAsk := f.status, f.stories[query], f.nbHits[query], f.onAsk
		f.mu.Unlock()
		if onAsk != nil {
			onAsk()
		}
		if status != 0 {
			http.Error(w, "no", status)
			return
		}
		hits := make([]string, len(found))
		for i, s := range found {
			hits[i] = fmt.Sprintf(`{"objectID":"%d","url":%q,"points":%d,"num_comments":%d,"created_at_i":1688169600}`, s.id, s.url, s.points, s.comments)
		}
		fmt.Fprintf(w, `{"nbHits":%d,"hits":[%s]}`, max(nb, len(hits)), strings.Join(hits, ","))
	}))
	t.Cleanup(srv.Close)
	prev := hnBaseURL
	hnBaseURL = srv.URL
	t.Cleanup(func() { hnBaseURL = prev })
	return f
}

// queries returns the searches made so far, sorted, and forgets them.
func (f *fakeHN) queries() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	got := slices.Clone(f.asked)
	f.asked = nil
	slices.Sort(got)
	return got
}

func (f *fakeHN) set(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

// blog scans one site whose feed holds a post per link, newest first, titled
// "post0", "post1", ... It returns the arguments that list them all and the
// count of requests for the feed.
func blog(t *testing.T, links ...string) (args []string, feedHits *atomic.Int32) {
	t.Helper()
	feedHits = new(atomic.Int32)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		feedHits.Add(1)
		fmt.Fprint(w, `<?xml version="1.0"?><rss version="2.0"><channel><title>t</title>`)
		for i, link := range links {
			fmt.Fprintf(w, `<item><title>post%d</title><link>%s</link><pubDate>%s</pubDate></item>`,
				i, link, time.Now().Add(-time.Duration(i+1)*time.Hour).UTC().Format(time.RFC1123Z))
		}
		fmt.Fprint(w, `</channel></rss>`)
	}))
	t.Cleanup(srv.Close)
	trustTestServers(t, srv)
	dir := t.TempDir()
	cp := filepath.Join(dir, "blog.checkpoint.json")
	writeSite(t, cp, "https://blog.example", srv.URL+"/feed")
	return []string{"--checkpoint", cp, "--cache-file", filepath.Join(dir, "posts.json"), "--per-site", "0"}, feedHits
}

// with returns args followed by more, leaving args itself alone.
func with(args []string, more ...string) []string {
	return append(slices.Clone(args), more...)
}

// listed runs the command for JSON and decodes the rows.
func listed(t *testing.T, args ...string) (rows []report.PostRow, stderr string) {
	t.Helper()
	out, stderr, err := runArgs(t, with(args, "--format", "json")...)
	if err != nil {
		t.Fatalf("run %v: %v\n%s", args, err, stderr)
	}
	if err := json.Unmarshal([]byte(out), &rows); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out)
	}
	return rows, stderr
}

// cells returns the HN column of a table printed with --hn alone.
func hnCells(t *testing.T, out string) []string {
	t.Helper()
	var got []string
	for _, row := range rows(t, out) {
		f := strings.Fields(row)
		i := slices.IndexFunc(f, func(s string) bool { return len(s) == len(time.DateOnly) && strings.Count(s, "-") == 2 })
		if i < 0 {
			t.Fatalf("no date in row %q", row)
		}
		got = append(got, strings.Join(f[i+1:], " "))
	}
	return got
}

func TestWithoutTheFlagsNothingIsAskedOrAdded(t *testing.T) {
	fake := newFakeHN(t)
	args, _ := blog(t, "https://a.example/one", "https://a.example/two")

	table, _, err := runArgs(t, args...)
	if err != nil {
		t.Fatal(err)
	}
	if f := strings.Fields(strings.SplitN(table, "\n", 2)[0]); strings.Join(f, " ") != "TITLE URL DATE" {
		t.Errorf("header changed: %q", f)
	}
	out, _, err := runArgs(t, with(args, "--format", "json")...)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "hn") || strings.Contains(out, "ycombinator") {
		t.Errorf("Hacker News fields in a plain listing:\n%s", out)
	}
	// Exactly the keys a post always had.
	var raw []map[string]any
	if err := json.Unmarshal([]byte(out), &raw); err != nil || len(raw) != 2 || len(raw[0]) != 3 {
		t.Errorf("want two rows of title, url and date, got %v (%v)", raw, err)
	}
	if got := fake.queries(); len(got) != 0 {
		t.Errorf("searched Hacker News without --hn: %v", got)
	}
	data, err := os.ReadFile(args[3])
	if err != nil || strings.Contains(string(data), `"hn"`) {
		t.Errorf("cache gained a Hacker News section without --hn (%v): %s", err, data)
	}
}

func TestHNShowsSubmittedNeverSubmittedAndUnknown(t *testing.T) {
	fake := newFakeHN(t)
	fake.stories["a.example/hit"] = []story{
		{id: 11, url: "http://www.a.example/hit/", points: 5, comments: 1},
		{id: 12, url: "https://a.example/hit", points: 1008, comments: 432},
		{id: 13, url: "https://a.example/hit-and-run", points: 9000, comments: 9}, // another post
	}
	fake.stories["a.example"] = []story{{id: 14, url: "https://a.example/other", points: 1, comments: 0}}
	fake.nbHits["a.example"] = 568
	args, _ := blog(t, "https://a.example/hit", "https://a.example/new", "https://a.example/")

	out, stderr, err := runArgs(t, with(args, "--hn")...)
	if err != nil {
		t.Fatal(err)
	}
	if f := strings.Fields(strings.SplitN(out, "\n", 2)[0]); strings.Join(f, " ") != "TITLE URL DATE HN" {
		t.Errorf("header: %q", f)
	}
	if got, want := hnCells(t, out), []string{"1008pts 432c x2", "-", "?"}; !slices.Equal(got, want) {
		t.Errorf("HN column: got %q, want %q", got, want)
	}
	for _, line := range strings.Split(out, "\n") {
		if strings.HasSuffix(line, " ") {
			t.Errorf("trailing space in %q", line)
		}
	}
	if !strings.Contains(stderr, "checking 3 posts on Hacker News...") || !strings.Contains(stderr, "1 of 3 posts could not be checked on Hacker News") {
		t.Errorf("stderr: %q", stderr)
	}
	if got, want := fake.queries(), []string{"a.example", "a.example/hit", "a.example/new"}; !slices.Equal(got, want) {
		t.Errorf("searched %q, want %q", got, want)
	}

	// The same from the cache, as JSON: three distinct states.
	fake.set(func() { fake.status = http.StatusInternalServerError })
	rows, _ := listed(t, with(args, "--hn")...)
	if len(rows) != 3 {
		t.Fatalf("got %d rows", len(rows))
	}
	if s := rows[0].HN; s == nil || s.Submissions != 2 || s.Points != 1008 || s.Comments != 432 ||
		s.URL != "https://news.ycombinator.com/item?id=12" || s.Date == nil || s.Date.Unix() != 1688169600 {
		t.Errorf("submitted: got %+v", s)
	}
	if s := rows[1].HN; s == nil || *s != (hn.Story{}) {
		t.Errorf("never submitted: want an answer of 0 submissions, got %+v", s)
	}
	if rows[2].HN != nil {
		t.Errorf("unknown: want no answer, got %+v", rows[2].HN)
	}
	if rows[0].HNSubmit != "" {
		t.Errorf("a submit link without --hn-submit: %q", rows[0].HNSubmit)
	}
}

// The feeds were fetched (and the cache saved) before any lookup ran, and on a
// later run no feed is due at all: the answers must be saved on their own.
func TestHNAnswersAreRememberedLikeFeeds(t *testing.T) {
	fake := newFakeHN(t)
	fake.stories["a.example/hit"] = []story{{id: 1, url: "https://a.example/hit", points: 7, comments: 2}}
	args, feedHits := blog(t, "https://a.example/hit", "https://a.example/new")

	if _, _, err := runArgs(t, args...); err != nil { // feeds fetched, Hacker News not asked
		t.Fatal(err)
	}
	if feedHits.Load() != 1 || len(fake.queries()) != 0 {
		t.Fatalf("setup: feed hits %d", feedHits.Load())
	}

	first, _, err := runArgs(t, with(args, "--hn")...) // no feed due: only the answers are new
	if err != nil {
		t.Fatal(err)
	}
	if got := fake.queries(); len(got) != 2 || feedHits.Load() != 1 {
		t.Fatalf("first --hn run: searched %q, feed hits %d", got, feedHits.Load())
	}

	second, stderr, err := runArgs(t, with(args, "--hn")...)
	if err != nil {
		t.Fatal(err)
	}
	if got := fake.queries(); len(got) != 0 {
		t.Errorf("answers were not remembered: searched %q again", got)
	}
	if second != first || !slices.Equal(hnCells(t, second), []string{"7pts 2c x1", "-"}) {
		t.Errorf("remembered listing differs:\n%s\nvs\n%s", second, first)
	}
	if strings.Contains(stderr, "Hacker News") {
		t.Errorf("nothing to check, nothing to say: %q", stderr)
	}

	// A "never submitted" answer is remembered as well as a story.
	c, _ := postcache.Load(args[3])
	if len(c.HN) != 2 || c.HN["a.example/hit"].Story.Points != 7 || c.HN["a.example/new"].CheckedAt.IsZero() {
		t.Errorf("cache: %+v", c.HN)
	}

	for _, more := range [][]string{{"--refresh"}, {"--max-age", "0"}} {
		if _, _, err := runArgs(t, with(args, append(more, "--hn")...)...); err != nil {
			t.Fatal(err)
		}
		if got := fake.queries(); len(got) != 2 {
			t.Errorf("%v: searched %q, want both posts asked again", more, got)
		}
	}
	if _, _, err := runArgs(t, with(args, "--hn", "--max-age", "1h")...); err != nil || len(fake.queries()) != 0 {
		t.Errorf("--max-age 1h right after a check must not ask (err %v)", err)
	}
}

// age rewrites when the cache says each answer was given.
func ageAnswers(t *testing.T, cacheFile string, at func(key string) time.Time) {
	t.Helper()
	c, warn := postcache.Load(cacheFile)
	if warn != "" || len(c.HN) == 0 {
		t.Fatalf("no answers to age in %s (%s)", cacheFile, warn)
	}
	for key, check := range c.HN {
		check.CheckedAt = at(key)
		c.HN[key] = check
	}
	if err := c.Save(cacheFile); err != nil {
		t.Fatal(err)
	}
}

func TestOnlyAnswersOlderThanMaxAgeAreAskedAgain(t *testing.T) {
	fake := newFakeHN(t)
	args, _ := blog(t, "https://a.example/old", "https://a.example/recent", "https://a.example/future")
	if _, _, err := runArgs(t, with(args, "--hn")...); err != nil {
		t.Fatal(err)
	}
	fake.queries()
	ageAnswers(t, args[3], func(key string) time.Time {
		switch key {
		case "a.example/old":
			return time.Now().Add(-25 * time.Hour)
		case "a.example/future": // the clock was set back since
			return time.Now().Add(72 * time.Hour)
		default:
			return time.Now().Add(-23 * time.Hour)
		}
	})

	// The old one has been submitted since.
	fake.set(func() {
		fake.stories["a.example/old"] = []story{{id: 5, url: "https://a.example/old", points: 3}}
	})
	out, _, err := runArgs(t, with(args, "--hn")...)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := fake.queries(), []string{"a.example/future", "a.example/old"}; !slices.Equal(got, want) {
		t.Errorf("asked again about %q, want %q", got, want)
	}
	if got, want := hnCells(t, out), []string{"3pts 0c x1", "-", "-"}; !slices.Equal(got, want) {
		t.Errorf("HN column: got %q, want %q", got, want)
	}
}

func TestPostsCutFromTheListAreNeverLookedUp(t *testing.T) {
	fake := newFakeHN(t)
	args, _ := blog(t, "https://a.example/newest", "https://a.example/second", "https://b.example/third", "https://a.example/old")

	if _, _, err := runArgs(t, with(args, "--hn", "-n", "2", "--exclude", "b.example")...); err != nil {
		t.Fatal(err)
	}
	if got, want := fake.queries(), []string{"a.example/newest", "a.example/second"}; !slices.Equal(got, want) {
		t.Errorf("-n 2: searched %q, want %q", got, want)
	}

	// Widening the list asks only about what is new in it.
	if _, _, err := runArgs(t, with(args, "--hn", "--exclude", "b.example")...); err != nil {
		t.Fatal(err)
	}
	if got, want := fake.queries(), []string{"a.example/old"}; !slices.Equal(got, want) {
		t.Errorf("wider list: searched %q, want %q", got, want)
	}
}

func TestFailedLookupsDoNotFailTheListing(t *testing.T) {
	for name, breakIt := range map[string]func(*fakeHN){
		"rate limited": func(f *fakeHN) { f.status = http.StatusTooManyRequests },
		"down":         func(f *fakeHN) { f.status = http.StatusBadGateway },
	} {
		fake := newFakeHN(t)
		fake.stories["a.example/hit"] = []story{{id: 1, url: "https://a.example/hit", points: 7, comments: 2}}
		args, _ := blog(t, "https://a.example/hit", "https://a.example/new")
		fake.set(func() { breakIt(fake) })

		out, stderr, err := runArgs(t, with(args, "--hn")...)
		if err != nil {
			t.Fatalf("%s: the listing failed: %v", name, err)
		}
		if got, want := hnCells(t, out), []string{"?", "?"}; !slices.Equal(got, want) {
			t.Errorf("%s: HN column %q, want %q", name, got, want)
		}
		if !strings.Contains(out, "post0") || !strings.Contains(stderr, "2 of 2 posts could not be checked on Hacker News") {
			t.Errorf("%s: out %q stderr %q", name, out, stderr)
		}
		if c, _ := postcache.Load(args[3]); len(c.HN) != 0 {
			t.Errorf("%s: a failure was remembered as an answer: %+v", name, c.HN)
		}

		// A failure is not an answer: the next run asks at once.
		fake.queries()
		fake.set(func() { fake.status = 0 })
		out, _, err = runArgs(t, with(args, "--hn")...)
		if err != nil || len(fake.queries()) != 2 {
			t.Fatalf("%s: next run: err %v", name, err)
		}
		if got, want := hnCells(t, out), []string{"7pts 2c x1", "-"}; !slices.Equal(got, want) {
			t.Errorf("%s: recovered HN column %q, want %q", name, got, want)
		}
	}
}

func TestUnreachableHNDoesNotFailTheListing(t *testing.T) {
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	prev := hnBaseURL
	hnBaseURL = gone.URL
	t.Cleanup(func() { hnBaseURL = prev })
	args, _ := blog(t, "https://a.example/one")

	out, stderr, err := runArgs(t, with(args, "--hn", "--hn-submit")...)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "post0") || !strings.Contains(out, "  ?  ") || !strings.Contains(out, "submitlink?") ||
		!strings.Contains(stderr, "1 of 1 posts could not be checked on Hacker News") {
		t.Errorf("out %q stderr %q", out, stderr)
	}
}

// When a lookup fails, the post keeps the last answer it had, as a failed
// feed keeps its posts; a link Hacker News matches too widely stays unknown.
func TestFailedLookupKeepsTheLastAnswer(t *testing.T) {
	fake := newFakeHN(t)
	fake.stories["a.example/hit"] = []story{{id: 1, url: "https://a.example/hit", points: 7, comments: 2}}
	args, _ := blog(t, "https://a.example/hit", "https://a.example/new")
	if _, _, err := runArgs(t, with(args, "--hn")...); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(args[3])
	if err != nil {
		t.Fatal(err)
	}

	fake.set(func() { fake.status = http.StatusServiceUnavailable })
	out, stderr, err := runArgs(t, with(args, "--hn", "--refresh")...)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := hnCells(t, out), []string{"7pts 2c x1", "-"}; !slices.Equal(got, want) {
		t.Errorf("HN column %q, want the last answers %q", got, want)
	}
	if !strings.Contains(stderr, "2 of 2 posts could not be checked") {
		t.Errorf("stderr: %q", stderr)
	}
	c, _ := postcache.Load(args[3])
	old, _ := postcache.Load(filepath.Join(t.TempDir(), "none"))
	if err := json.Unmarshal(before, old); err != nil {
		t.Fatal(err)
	}
	for key, check := range old.HN {
		if !c.HN[key].CheckedAt.Equal(check.CheckedAt) {
			t.Errorf("%s: a failed lookup moved the answer's time, so it would not be retried", key)
		}
	}
}

func TestCachedWithHNNeverAsks(t *testing.T) {
	fake := newFakeHN(t)
	fake.stories["a.example/hit"] = []story{{id: 1, url: "https://a.example/hit", points: 7, comments: 2}}
	args, feedHits := blog(t, "https://a.example/hit", "https://a.example/new", "https://a.example/later")
	if _, _, err := runArgs(t, with(args, "--hn", "-n", "2")...); err != nil {
		t.Fatal(err)
	}
	fake.queries()
	ageAnswers(t, args[3], func(string) time.Time { return time.Now().Add(-90 * 24 * time.Hour) })
	feedHits.Store(0)

	out, stderr, err := runArgs(t, with(args, "--hn", "--cached")...)
	if err != nil {
		t.Fatal(err)
	}
	if got := fake.queries(); len(got) != 0 || feedHits.Load() != 0 {
		t.Errorf("--cached touched the network: searched %q, feed hits %d", got, feedHits.Load())
	}
	// Answers are listed whatever their age; a post never asked about is unknown.
	if got, want := hnCells(t, out), []string{"7pts 2c x1", "-", "?"}; !slices.Equal(got, want) {
		t.Errorf("HN column %q, want %q", got, want)
	}
	if !strings.Contains(stderr, "1 posts never checked on Hacker News; run without --cached to check them") {
		t.Errorf("stderr: %q", stderr)
	}

	// --cached must not need a sane network configuration, with --hn either.
	t.Setenv("FEEDSCAN_CONCURRENCY", "0")
	if _, _, err := runArgs(t, with(args, "--hn", "--cached")...); err != nil {
		t.Errorf("--cached --hn with a bad FEEDSCAN_CONCURRENCY: %v", err)
	}
}

func TestHNSubmitAddsAReadyLinkAndAsksNothing(t *testing.T) {
	fake := newFakeHN(t)
	args, _ := blog(t, "https://a.example/one?x=1&amp;y=2", "http://www.a.example/two/")

	out, stderr, err := runArgs(t, with(args, "--hn-submit")...)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if f := strings.Fields(lines[0]); strings.Join(f, " ") != "TITLE URL DATE SUBMIT" {
		t.Errorf("header: %q", f)
	}
	// The link is whole, however long, and is the row's last cell.
	for i, want := range []string{
		"https://news.ycombinator.com/submitlink?u=https%3A%2F%2Fa.example%2Fone%3Fx%3D1%26y%3D2&t=post0",
		"https://news.ycombinator.com/submitlink?u=http%3A%2F%2Fwww.a.example%2Ftwo%2F&t=post1",
	} {
		if !strings.HasSuffix(lines[2+i], "  "+want) {
			t.Errorf("row %d: got %q, want it to end with %q", i, lines[2+i], want)
		}
	}
	if got := fake.queries(); len(got) != 0 || strings.Contains(stderr, "Hacker News") {
		t.Errorf("--hn-submit alone must not search: %q, stderr %q", got, stderr)
	}

	// JSON carries the same link; offline works too, since nothing is asked.
	rows, _ := listed(t, with(args, "--hn-submit", "--cached")...)
	if len(rows) != 2 || rows[0].HNSubmit != "https://news.ycombinator.com/submitlink?u=https%3A%2F%2Fa.example%2Fone%3Fx%3D1%26y%3D2&t=post0" || rows[0].HN != nil {
		t.Errorf("rows: %+v", rows)
	}
}

// Both flags are independent: every post gets its link, submitted or not,
// checked or not.
func TestHNAndHNSubmitTogether(t *testing.T) {
	fake := newFakeHN(t)
	fake.stories["a.example/hit"] = []story{{id: 1, url: "https://a.example/hit", points: 7, comments: 2}}
	fake.nbHits["a.example"] = 300
	args, _ := blog(t, "https://a.example/hit", "https://a.example/new", "https://a.example/")

	out, _, err := runArgs(t, with(args, "--hn", "--hn-submit")...)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if f := strings.Fields(lines[0]); strings.Join(f, " ") != "TITLE URL DATE HN SUBMIT" {
		t.Errorf("header: %q", f)
	}
	for i, want := range []string{
		"  7pts 2c x1          https://news.ycombinator.com/submitlink?u=https%3A%2F%2Fa.example%2Fhit&t=post0",
		"  -                   https://news.ycombinator.com/submitlink?u=https%3A%2F%2Fa.example%2Fnew&t=post1",
		"  ?                   https://news.ycombinator.com/submitlink?u=https%3A%2F%2Fa.example%2F&t=post2",
	} {
		if !strings.HasSuffix(lines[2+i], want) {
			t.Errorf("row %d: got %q, want it to end with %q", i, lines[2+i], want)
		}
	}
	// Columns line up under their headers.
	if strings.Index(lines[0], "HN") != strings.Index(lines[3], "-  ") || strings.Index(lines[0], "SUBMIT") != strings.Index(lines[3], "https://news") {
		t.Errorf("misaligned:\n%s", out)
	}

	rows, _ := listed(t, with(args, "--hn", "--hn-submit")...)
	for i, r := range rows {
		if !strings.HasPrefix(r.HNSubmit, "https://news.ycombinator.com/submitlink?u=") {
			t.Errorf("row %d has no submit link: %+v", i, r)
		}
	}
	if rows[0].HN == nil || rows[0].HN.Submissions != 1 || rows[1].HN == nil || rows[1].HN.Submissions != 0 || rows[2].HN != nil {
		t.Errorf("answers: %+v %+v %+v", rows[0].HN, rows[1].HN, rows[2].HN)
	}
}

func TestHNMaxCapsLookupsAndLaterRunsCatchUp(t *testing.T) {
	fake := newFakeHN(t)
	args, _ := blog(t, "https://a.example/p0", "https://a.example/p1", "https://a.example/p2", "https://a.example/p3", "https://a.example/p4")

	out, stderr, err := runArgs(t, with(args, "--hn", "--hn-max", "2")...)
	if err != nil {
		t.Fatal(err)
	}
	// Newest first, and the rest say they were not checked.
	if got, want := fake.queries(), []string{"a.example/p0", "a.example/p1"}; !slices.Equal(got, want) {
		t.Errorf("searched %q, want %q", got, want)
	}
	if got, want := hnCells(t, out), []string{"-", "-", "?", "?", "?"}; !slices.Equal(got, want) {
		t.Errorf("HN column %q, want %q", got, want)
	}
	if !strings.Contains(stderr, "3 posts left to check on Hacker News (--hn-max 2); run again for the next ones") {
		t.Errorf("stderr: %q", stderr)
	}

	// The answers given are now older than --max-age. A post never asked about
	// still goes first, or the same two would be asked forever.
	ageAnswers(t, args[3], func(string) time.Time { return time.Now().Add(-48 * time.Hour) })
	if _, stderr, err = runArgs(t, with(args, "--hn", "--hn-max", "2")...); err != nil {
		t.Fatal(err)
	}
	if got, want := fake.queries(), []string{"a.example/p2", "a.example/p3"}; !slices.Equal(got, want) {
		t.Errorf("second run searched %q, want %q", got, want)
	}
	if !strings.Contains(stderr, "3 posts left to check") { // p4, and p0 and p1 again
		t.Errorf("stderr: %q", stderr)
	}

	out, stderr, err = runArgs(t, with(args, "--hn", "--hn-max", "0")...)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := fake.queries(), []string{"a.example/p0", "a.example/p1", "a.example/p4"}; !slices.Equal(got, want) {
		t.Errorf("no cap: searched %q, want %q", got, want)
	}
	if strings.Contains(stderr, "left to check") || slices.Contains(hnCells(t, out), "?") {
		t.Errorf("no cap must check everything: %q\n%s", stderr, out)
	}

	t.Setenv("FEEDSCAN_HN_MAX", "1")
	if _, _, err = runArgs(t, with(args, "--hn", "--refresh")...); err != nil || len(fake.queries()) != 1 {
		t.Errorf("FEEDSCAN_HN_MAX=1: err %v", err)
	}
}

func TestHNMaxDefaultsTo200(t *testing.T) {
	fake := newFakeHN(t)
	fake.onAsk = func() { time.Sleep(3 * time.Millisecond) } // long enough for lookups to pile up
	links := make([]string, 203)
	for i := range links {
		links[i] = fmt.Sprintf("https://a.example/p%d", i)
	}
	args, _ := blog(t, links...)
	_, stderr, err := runArgs(t, with(args, "--hn", "-n", "0")...)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(fake.queries()); got != 200 {
		t.Errorf("searched %d times, want the default cap of 200", got)
	}
	if !strings.Contains(stderr, "3 posts left to check on Hacker News (--hn-max 200)") {
		t.Errorf("stderr: %q", stderr)
	}
	// All to one host: never more at once than hnConcurrency, though the
	// default --concurrency is four times that.
	if p := fake.peak.Load(); p > hnConcurrency || p < 2 {
		t.Errorf("peak lookups in flight: %d, want 2..%d", p, hnConcurrency)
	}
}

func TestHNHonorsALowerConcurrency(t *testing.T) {
	fake := newFakeHN(t)
	fake.onAsk = func() { time.Sleep(5 * time.Millisecond) }
	args, _ := blog(t, "https://a.example/p0", "https://a.example/p1", "https://a.example/p2", "https://a.example/p3")
	if _, _, err := runArgs(t, with(args, "--hn", "--concurrency", "1")...); err != nil {
		t.Fatal(err)
	}
	if p := fake.peak.Load(); p != 1 || len(fake.queries()) != 4 {
		t.Errorf("--concurrency 1: peak %d", p)
	}
}

// Two posts that are one link to Hacker News share one lookup and one answer.
func TestSameLinkTwiceIsLookedUpOnce(t *testing.T) {
	fake := newFakeHN(t)
	fake.stories["a.example/post"] = []story{{id: 1, url: "https://a.example/post", points: 7, comments: 2}}
	args, _ := blog(t, "https://a.example/post", "http://www.a.example/post/", "https://a.example/other")

	out, _, err := runArgs(t, with(args, "--hn")...)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := fake.queries(), []string{"a.example/other", "a.example/post"}; !slices.Equal(got, want) {
		t.Errorf("searched %q, want %q", got, want)
	}
	if got, want := hnCells(t, out), []string{"7pts 2c x1", "7pts 2c x1", "-"}; !slices.Equal(got, want) {
		t.Errorf("HN column %q, want %q", got, want)
	}
}

func TestInterruptedHNCheckIsAnErrorButKeepsItsAnswers(t *testing.T) {
	fake := newFakeHN(t)
	args, _ := blog(t, "https://a.example/p0", "https://a.example/p1", "https://a.example/p2")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// One at a time: the first lookup is answered in full, Ctrl-C arrives
	// during the second, the third never starts. The second gets no answer
	// until the test is over: sent right after the interrupt, an answer can
	// still reach the command before the interrupt does, and is then kept.
	var asked atomic.Int32
	over := make(chan struct{})
	defer close(over)
	fake.onAsk = func() {
		if asked.Add(1) == 2 {
			cancel()
			<-over
		}
	}

	var out, errOut bytes.Buffer
	cmd := Command()
	cmd.Writer, cmd.ErrWriter = &out, &errOut
	start := time.Now()
	err := cmd.Run(ctx, append([]string{"posts"}, with(args, "--hn", "--concurrency", "1")...))
	if !errors.Is(err, context.Canceled) || out.Len() != 0 {
		t.Errorf("want context.Canceled and no list, got err=%v out=%q", err, out.String())
	}
	if took := time.Since(start); took > 5*time.Second { // well under the 10s request timeout
		t.Errorf("took %v: the lookup in flight was waited for, not given up", took)
	}
	if got, want := fake.queries(), []string{"a.example/p0", "a.example/p1"}; !slices.Equal(got, want) {
		t.Errorf("searched %q, want %q and nothing after the interrupt", got, want)
	}
	// The answer that did arrive cost a request: it is kept.
	c, _ := postcache.Load(args[3])
	if _, kept := c.HN["a.example/p0"]; !kept || len(c.HN) != 1 {
		t.Errorf("cache after the interrupt: %+v, want the one answer given", c.HN)
	}
}

func TestHNFlagsFromTheEnvironmentAndValidation(t *testing.T) {
	fake := newFakeHN(t)
	args, _ := blog(t, "https://a.example/one")

	if _, _, err := runArgs(t, with(args, "--hn", "--hn-max", "-1")...); err == nil || !strings.Contains(err.Error(), "--hn-max") {
		t.Errorf("negative --hn-max: got %v", err)
	}
	if len(fake.queries()) != 0 {
		t.Error("a rejected run searched Hacker News")
	}

	t.Setenv("FEEDSCAN_HN", "true")
	t.Setenv("FEEDSCAN_HN_SUBMIT", "true")
	out, _, err := runArgs(t, args...)
	if err != nil {
		t.Fatal(err)
	}
	if f := strings.Fields(strings.SplitN(out, "\n", 2)[0]); strings.Join(f, " ") != "TITLE URL DATE HN SUBMIT" || len(fake.queries()) != 1 {
		t.Errorf("FEEDSCAN_HN and FEEDSCAN_HN_SUBMIT did not turn the columns on: %q", f)
	}
}

// With no posts to list there is nothing to ask and still a valid listing.
func TestHNWithAnEmptyList(t *testing.T) {
	fake := newFakeHN(t)
	args, _ := blog(t)
	out, stderr, err := runArgs(t, with(args, "--hn", "--hn-submit", "--format", "json")...)
	if err != nil || strings.TrimSpace(out) != "[]" || len(fake.queries()) != 0 || strings.Contains(stderr, "Hacker News") {
		t.Errorf("err %v out %q stderr %q", err, out, stderr)
	}
}

// The decoded link was always right; this is about the bytes on the screen.
func TestHNSubmitLinkIsWholeInJSON(t *testing.T) {
	args, _ := blog(t, "https://a.example/one?x=1&amp;y=2")
	out, _, err := runArgs(t, with(args, "--hn-submit", "--format", "json")...)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`"url": "https://a.example/one?x=1&y=2"`,
		`"hn_submit_url": "https://news.ycombinator.com/submitlink?u=https%3A%2F%2Fa.example%2Fone%3Fx%3D1%26y%3D2&t=post0"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("want %s in:\n%s", want, out)
		}
	}
}
