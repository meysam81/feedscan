package report

import (
	"bytes"
	"strings"
	"testing"
	"time"

	json "github.com/goccy/go-json"

	"feedscan/internal/checkpoint"
	"feedscan/internal/hn"
)

func TestSelectPosts(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	const day = 24 * time.Hour

	posts := []checkpoint.Post{
		{Title: "week old", URL: "https://a.example/week", Date: ago(7 * day)},
		{Title: "today, as an older scan saw it", URL: "https://a.example/today", Date: ago(3 * time.Hour)},
		{Title: "today", URL: "https://a.example/today", Date: ago(time.Hour)},
		{Title: "tie b", URL: "https://b.example/tie", Date: ago(2 * day)},
		{Title: "tie a", URL: "https://a.example/tie", Date: ago(2 * day)},
		{Title: "few hours ahead (timezone slack)", URL: "https://a.example/soon", Date: now.Add(3 * time.Hour)},
		{Title: "year 2099", URL: "https://a.example/bogus", Date: now.Add(365 * day)},
	}
	urls := func(ps []checkpoint.Post) string {
		out := make([]string, len(ps))
		for i, p := range ps {
			out[i] = strings.TrimPrefix(p.URL, "https://")
		}
		return strings.Join(out, " ")
	}

	tests := []struct {
		name        string
		days, limit int
		want        string
	}{
		{"all: newest first, deduped, bogus future dropped", 0, 0, "a.example/soon a.example/today a.example/tie b.example/tie a.example/week"},
		{"limit", 0, 2, "a.example/soon a.example/today"},
		{"days", 3, 0, "a.example/soon a.example/today a.example/tie b.example/tie"},
		{"days and limit", 3, 3, "a.example/soon a.example/today a.example/tie"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := urls(SelectPosts(posts, now, tt.days, tt.limit)); got != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
		})
	}

	if kept := SelectPosts(posts, now, 0, 0)[1]; kept.Title != "today" {
		t.Errorf("of two copies of a URL the newest must win whatever the input order, got %q", kept.Title)
	}
}

// rowsOf lists posts with nothing added to them.
func rowsOf(posts []checkpoint.Post) []PostRow {
	rows := make([]PostRow, len(posts))
	for i, p := range posts {
		rows[i].Post = p
	}
	return rows
}

func TestWritePostsTable(t *testing.T) {
	t.Parallel()
	posts := []checkpoint.Post{
		{Title: "Short title", URL: "https://a.example/short", Date: time.Date(2026, 11, 21, 23, 59, 0, 0, time.UTC)},
		{Title: strings.Repeat("long ", 20), URL: "http://b.example/" + strings.Repeat("x", 60), Date: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)},
		// 01:00 on Jan 1 in UTC+9 is still Dec 31 in UTC, which is what's shown.
		{URL: "https://c.example/untitled", Date: time.Date(2026, 1, 1, 1, 0, 0, 0, time.FixedZone("JST", 9*3600))},
	}
	var buf bytes.Buffer
	if err := WritePosts(&buf, "table", rowsOf(posts), PostExtras{}); err != nil {
		t.Fatalf("WritePosts: %v", err)
	}
	lines := strings.Split(strings.TrimRight(buf.String(), "\n"), "\n")
	if len(lines) != 5 { // header, separator, 3 rows
		t.Fatalf("got %d lines, want 5:\n%s", len(lines), buf.String())
	}
	if f := strings.Fields(lines[0]); strings.Join(f, " ") != "TITLE URL DATE" {
		t.Errorf("header: %q", lines[0])
	}
	if want := "Short title" + strings.Repeat(" ", 41) + "a.example/short" + strings.Repeat(" ", 27) + "2026-11-21"; lines[2] != want {
		t.Errorf("row 1:\ngot  %q\nwant %q", lines[2], want)
	}
	if !strings.Contains(lines[3], "long long…  b.example/") || !strings.HasSuffix(lines[3], "xxx…  2026-01-02") {
		t.Errorf("row 2 not truncated as expected: %q", lines[3])
	}
	if got := len([]rune(lines[3])); got != 50+2+40+2+10 {
		t.Errorf("row 2 width: got %d runes, want 104", got)
	}
	if !strings.HasPrefix(lines[4], "(untitled)") || !strings.HasSuffix(lines[4], "2025-12-31") {
		t.Errorf("row 3 should fall back to (untitled): %q", lines[4])
	}
}

func TestWritePostsJSON(t *testing.T) {
	t.Parallel()
	long := "https://a.example/" + strings.Repeat("x", 80)
	posts := []checkpoint.Post{{Title: strings.Repeat("t", 80), URL: long, Date: time.Date(2026, 11, 21, 8, 30, 0, 0, time.UTC)}}

	var buf bytes.Buffer
	if err := WritePosts(&buf, "json", rowsOf(posts), PostExtras{}); err != nil {
		t.Fatalf("WritePosts: %v", err)
	}
	var got []checkpoint.Post
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal: %v\n%s", err, buf.String())
	}
	if len(got) != 1 || got[0] != posts[0] {
		t.Errorf("JSON must carry posts untruncated: %+v", got)
	}

	buf.Reset()
	if err := WritePosts(&buf, "json", nil, PostExtras{}); err != nil {
		t.Fatalf("WritePosts: %v", err)
	}
	if got := strings.TrimSpace(buf.String()); got != "[]" {
		t.Errorf("empty list: got %q, want []", got)
	}

	if err := WritePosts(&buf, "xml", nil, PostExtras{}); err == nil {
		t.Error("expected an error for an unknown format")
	}
}

func TestExcludeHosts(t *testing.T) {
	t.Parallel()
	var posts []checkpoint.Post
	for _, u := range []string{
		"https://example.com/a",
		"https://www.example.com/b",
		"https://Blog.Example.com:8443/c",
		"https://notexample.com/d",
		"https://example.com.evil.test/e",
		"https://other.test/f",
	} {
		posts = append(posts, checkpoint.Post{URL: u})
	}
	hosts := func(ps []checkpoint.Post) string {
		out := make([]string, len(ps))
		for i, p := range ps {
			out[i] = strings.TrimPrefix(p.URL[:strings.LastIndex(p.URL, "/")], "https://")
		}
		return strings.Join(out, " ")
	}
	const all = "example.com www.example.com Blog.Example.com:8443 notexample.com example.com.evil.test other.test"

	tests := []struct {
		name    string
		exclude []string
		want    string
	}{
		{"nothing excluded", nil, all},
		{"blank entries ignored", []string{"", "  "}, all},
		{"domain covers its subdomains only", []string{"example.com"}, "notexample.com example.com.evil.test other.test"},
		{"a subdomain alone", []string{"www.example.com"}, "example.com Blog.Example.com:8443 notexample.com example.com.evil.test other.test"},
		{"case and pasted URL", []string{" HTTPS://Example.COM/some/path ", "other.test:443"}, "notexample.com example.com.evil.test"},
		{"unknown host", []string{"nowhere.test"}, all},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := hosts(ExcludeHosts(posts, tt.exclude)); got != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
}

// A listing nothing was added to must be written exactly as its posts always
// were: the row type may not leak into the output.
func TestWritePostsWithoutExtrasIsThePlainPosts(t *testing.T) {
	t.Parallel()
	posts := []checkpoint.Post{
		{Title: "One <&> \"quoted\"", URL: "https://a.example/one?x=1&y=2", Date: time.Date(2026, 11, 21, 8, 30, 0, 0, time.UTC)},
		{URL: "https://b.example/untitled", Date: time.Date(2026, 1, 1, 1, 0, 0, 0, time.FixedZone("JST", 9*3600))},
	}
	var want, got bytes.Buffer
	if err := WriteJSON(&want, posts); err != nil {
		t.Fatal(err)
	}
	if err := WritePosts(&got, "json", rowsOf(posts), PostExtras{}); err != nil {
		t.Fatal(err)
	}
	if got.String() != want.String() {
		t.Errorf("JSON changed:\ngot  %s\nwant %s", got.String(), want.String())
	}

	// The table too: as if the columns did not exist.
	got.Reset()
	want.Reset()
	if err := WritePosts(&got, "table", rowsOf(posts), PostExtras{}); err != nil {
		t.Fatal(err)
	}
	plain := []Column[checkpoint.Post]{
		{Name: "TITLE", Width: 50, Get: func(p checkpoint.Post) string {
			if p.Title == "" {
				return "(untitled)"
			}
			return p.Title
		}},
		{Name: "URL", Width: 40, Get: func(p checkpoint.Post) string { return strings.TrimPrefix(p.URL, "https://") }},
		{Name: "DATE", Width: 10, Get: func(p checkpoint.Post) string { return p.Date.UTC().Format(time.DateOnly) }},
	}
	if err := WriteTable(&want, plain, posts); err != nil {
		t.Fatal(err)
	}
	if got.String() != want.String() {
		t.Errorf("table changed:\ngot\n%s\nwant\n%s", got.String(), want.String())
	}
}

func hnRows() []PostRow {
	posted := time.Date(2023, 7, 1, 0, 0, 0, 0, time.UTC)
	at := time.Date(2026, 11, 21, 8, 30, 0, 0, time.UTC)
	return []PostRow{
		{Post: checkpoint.Post{Title: "Submitted", URL: "https://a.example/hit", Date: at},
			HN:       &hn.Story{Submissions: 11, URL: "https://news.ycombinator.com/item?id=36550615", Points: 1008, Comments: 432, Date: &posted},
			HNSubmit: "https://news.ycombinator.com/submitlink?u=https%3A%2F%2Fa.example%2Fhit&t=Submitted"},
		{Post: checkpoint.Post{Title: "Never", URL: "https://a.example/new", Date: at},
			HN:       &hn.Story{},
			HNSubmit: "https://news.ycombinator.com/submitlink?u=https%3A%2F%2Fa.example%2Fnew&t=Never"},
		{Post: checkpoint.Post{Title: "Unknown", URL: "https://a.example/unknown", Date: at},
			HNSubmit: "https://news.ycombinator.com/submitlink?u=https%3A%2F%2Fa.example%2Funknown&t=Unknown" + strings.Repeat("y", 200)},
	}
}

func TestWritePostsTableExtras(t *testing.T) {
	t.Parallel()
	base := func(title, link string) string {
		return title + strings.Repeat(" ", 52-len(title)) + link + strings.Repeat(" ", 42-len(link)) + "2026-11-21"
	}
	rows := hnRows()
	for name, tc := range map[string]struct {
		extras PostExtras
		header string
		want   []string
	}{
		"hn only": {PostExtras{HN: true}, "TITLE URL DATE HN", []string{
			base("Submitted", "a.example/hit") + "  1008pts 432c x11",
			base("Never", "a.example/new") + "  -",
			base("Unknown", "a.example/unknown") + "  ?",
		}},
		"submit only": {PostExtras{Submit: true}, "TITLE URL DATE SUBMIT", []string{
			base("Submitted", "a.example/hit") + "  " + rows[0].HNSubmit,
			base("Never", "a.example/new") + "  " + rows[1].HNSubmit,
			base("Unknown", "a.example/unknown") + "  " + rows[2].HNSubmit, // never shortened
		}},
		"both": {PostExtras{HN: true, Submit: true}, "TITLE URL DATE HN SUBMIT", []string{
			base("Submitted", "a.example/hit") + "  1008pts 432c x11    " + rows[0].HNSubmit,
			base("Never", "a.example/new") + "  -                   " + rows[1].HNSubmit,
			base("Unknown", "a.example/unknown") + "  ?                   " + rows[2].HNSubmit,
		}},
	} {
		var buf bytes.Buffer
		if err := WritePosts(&buf, "table", rows, tc.extras); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		lines := strings.Split(strings.TrimRight(buf.String(), "\n"), "\n")
		if got := strings.Join(strings.Fields(lines[0]), " "); got != tc.header {
			t.Errorf("%s: header %q, want %q", name, got, tc.header)
		}
		if got := lines[2:]; len(got) != 3 || got[0] != tc.want[0] || got[1] != tc.want[1] || got[2] != tc.want[2] {
			t.Errorf("%s:\ngot  %q\nwant %q", name, got, tc.want)
		}
	}

	// Asking for one listing's columns must not leave them in the next.
	var buf bytes.Buffer
	if err := WritePosts(&buf, "table", rows, PostExtras{}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(strings.Fields(strings.SplitN(buf.String(), "\n", 2)[0]), " "); got != "TITLE URL DATE" {
		t.Errorf("columns leaked into a later listing: %q", got)
	}
}

// The largest numbers Hacker News has seen still fit the HN column.
func TestHNCellFitsItsColumn(t *testing.T) {
	t.Parallel()
	cell := hnCell(PostRow{HN: &hn.Story{Submissions: 99, Points: 12345, Comments: 9999}})
	if cell != "12345pts 9999c x99" || len(cell) > hnWidth {
		t.Errorf("got %q (%d wide, column is %d)", cell, len(cell), hnWidth)
	}
}

// JSON tells three states apart without a column switch: a story, an answer
// of no submissions, and no answer.
func TestWritePostsJSONExtras(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	if err := WritePosts(&buf, "json", hnRows(), PostExtras{}); err != nil {
		t.Fatal(err)
	}
	var got []map[string]any
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil || len(got) != 3 {
		t.Fatalf("unmarshal: %v\n%s", err, buf.String())
	}
	story, ok := got[0]["hn"].(map[string]any)
	if !ok || story["submissions"] != float64(11) || story["points"] != float64(1008) || story["comments"] != float64(432) ||
		story["url"] != "https://news.ycombinator.com/item?id=36550615" || story["date"] != "2023-07-01T00:00:00Z" {
		t.Errorf("submitted: %v", got[0]["hn"])
	}
	if never, ok := got[1]["hn"].(map[string]any); !ok || len(never) != 1 || never["submissions"] != float64(0) {
		t.Errorf("never submitted must be exactly {submissions: 0}, got %v", got[1]["hn"])
	}
	if _, present := got[2]["hn"]; present {
		t.Errorf("unknown must have no hn key, got %v", got[2]["hn"])
	}
	for i, row := range got {
		if link, _ := row["hn_submit_url"].(string); !strings.HasPrefix(link, "https://news.ycombinator.com/submitlink?u=") {
			t.Errorf("row %d: submit link %q", i, link)
		}
		if row["title"] == nil || row["url"] == nil || row["date"] == nil {
			t.Errorf("row %d lost the post's own fields: %v", i, row)
		}
	}
	// & in a link must arrive as &, whatever the encoder escapes it to.
	var back []PostRow
	if err := json.Unmarshal(buf.Bytes(), &back); err != nil || back[0].HNSubmit != hnRows()[0].HNSubmit {
		t.Errorf("submit link does not round-trip: %v %q", err, back[0].HNSubmit)
	}
}
