<h1 align="center">feedscan</h1>

<p align="center">
  <strong>Turns a blogroll, directory or webring into a reading list: it finds the RSS/Atom feed of every site the page links to and lists their newest posts in one place.</strong>
</p>

<p align="center">
  <a href="https://github.com/meysam81/feedscan/actions/workflows/ci.yml"><img alt="CI" src="https://img.shields.io/github/actions/workflow/status/meysam81/feedscan/ci.yml?branch=main&label=CI&logo=githubactions&logoColor=white&style=flat-square"></a>
  <a href="https://github.com/meysam81/feedscan/releases/latest"><img alt="Latest release" src="https://img.shields.io/github/v/release/meysam81/feedscan?label=release&logo=github&style=flat-square"></a>
  <a href="LICENSE"><img alt="License" src="https://img.shields.io/github/license/meysam81/feedscan?style=flat-square"></a>
  <a href="https://developer.mend.io/github/meysam81/feedscan"><img alt="Renovate" src="https://img.shields.io/badge/renovate-enabled-1f8b4c?logo=renovatebot&logoColor=white&style=flat-square"></a>
  <br>
  <a href="go.mod"><img alt="Go version" src="https://img.shields.io/github/go-mod/go-version/meysam81/feedscan?logo=go&logoColor=white&style=flat-square"></a>
  <a href="https://github.com/meysam81/homebrew-tap"><img alt="Homebrew" src="https://img.shields.io/badge/homebrew-meysam81%2Ftap-FBB040?logo=homebrew&logoColor=white&style=flat-square"></a>
  <a href="https://github.com/meysam81/feedscan/releases/latest"><img alt="Linux, macOS and Windows" src="https://img.shields.io/badge/platform-linux%20%7C%20macOS%20%7C%20windows-blue?style=flat-square"></a>
</p>

Sites like [512kb.club](https://512kb.club) list hundreds of small personal blogs, and nobody is
going to open each one to see who posted lately. feedscan reads such a page, finds the feed of
every site it links to, and prints the newest posts across all of them, newest first. There is no
account and no feed reader to set up: it is one binary and a few JSON files in your directory.

```text
$ feedscan -n 5        # shortened: a scan of 20 of the links on 512kb.club
TITLE                                               URL                                       DATE
--------------------------------------------------------------------------------------------------------
(untitled)                                          adam.sr/aws/                              2026-12-02
260327                                              0xff.nu/260327/                           2026-11-30
help-desktop                                        0xff.nu/help-desktop/                     2026-11-30
Finding a New Purpose                               0xff.nu/new-purpose/                      2026-11-30
abigail.sh                                          250kb.club/abigail-sh/                    2026-11-29
```

## Install

```sh
brew install --cask meysam81/tap/feedscan
```

The `--cask` matters: the tap still holds an old v0.0.1 formula, which plain `brew install` picks
first.

Or with Go, or by downloading an archive:

```sh
go install github.com/meysam81/feedscan@latest

# Linux x86_64. Archives are named feedscan_<version>_<os>_<arch>.tar.gz (.zip on Windows).
curl -fsSL https://github.com/meysam81/feedscan/releases/download/v<version>/feedscan_<version>_linux_amd64.tar.gz \
  | tar xz feedscan
```

Each [release](https://github.com/meysam81/feedscan/releases/latest) has archives for Linux and
macOS on `amd64` and `arm64`, Windows on `amd64` only, and a `checksums.txt` (SHA-256) to check
them with `sha256sum -c checksums.txt`. Releases are not signed.

This page describes the `main` branch. The release after v0.0.5 adds the Hacker News flags
(`--hn`, `--hn-max` and `--hn-submit` on `feedscan`). To get everything below now:
`go install github.com/meysam81/feedscan@main`.

## Quick start

Two steps. `scan` finds the sites on a page and their feeds, once. `feedscan` then lists their
posts whenever you ask.

```sh
feedscan scan --url https://512kb.club --max-urls 20   # drop --max-urls to scan every link
feedscan
```

`scan` writes `512kb.club.checkpoint.json` in the current directory; `feedscan` reads every
`*.checkpoint.json` there. The cap keeps the first run to about ten seconds. Bare hosts work too
(`--url example.com` becomes `https://example.com`).

## Listing posts

`feedscan` is short for `feedscan posts`. It prints the newest posts first and lists a post that
several scans found once. Posts are dated by when they were published, so editing an old post does
not move it up. Posts without a date, and posts dated more than a day ahead, are left out.

A link to the author's own machine or private network, such as `http://localhost:4000/post` from a
site built on a dev server, is listed under the feed's own host when most of the feed is like that,
and left out otherwise. A link with no real host is left out.

Fetching takes a moment (under a minute for a thousand sites), so each feed's posts are remembered
for a day:

- `feedscan` fetches only the feeds whose copy is older than `--max-age`. Within a day of the last
  fetch that is none, and one line on stderr says how old the list is.
- `feedscan --refresh` fetches every feed now.
- `feedscan --cached` never touches the network. For a site that was never fetched, it lists the
  posts saved by its scan.
- A feed that has not changed answers with "not modified". A feed that cannot be reached keeps the
  posts of its last good fetch and is counted on stderr.

| Flag            | Env var                | Default        | Meaning                                                                      |
| --------------- | ---------------------- | -------------- | ---------------------------------------------------------------------------- |
| `--checkpoint`  | `FEEDSCAN_CHECKPOINT`  | all in `.`     | Checkpoint file to read (repeatable).                                        |
| `--limit`, `-n` | `FEEDSCAN_LIMIT`       | `50`           | Most posts to print, `0` for all.                                            |
| `--days`        | `FEEDSCAN_POSTS_DAYS`  | `0`            | Only posts from the last N days, `0` for any age.                            |
| `--per-site`    | `FEEDSCAN_PER_SITE`    | `3`            | Most posts per site, so one busy site cannot fill the list; `0` for all.     |
| `--exclude`     | `FEEDSCAN_EXCLUDE`     |                | Hide a host and its subdomains (repeatable; the env var is comma-separated). |
| `--max-age`     | `FEEDSCAN_MAX_AGE`     | `24h`          | Fetch a feed again once its copy is older than this; `0` always fetches.     |
| `--refresh`     | `FEEDSCAN_REFRESH`     | `false`        | Fetch every feed now.                                                        |
| `--cached`      | `FEEDSCAN_CACHED`      | `false`        | Never fetch, list what is remembered.                                        |
| `--cache-file`  | `FEEDSCAN_POSTS_CACHE` | user cache dir | Where fetched posts are kept (`feedscan/posts.json`).                        |
| `--concurrency` | `FEEDSCAN_CONCURRENCY` | `32`           | Feeds fetched at once.                                                       |
| `--timeout`     | `FEEDSCAN_TIMEOUT`     | `10s`          | Per-request HTTP timeout.                                                    |
| `--hn`          | `FEEDSCAN_HN`          | `false`        | Show whether each post was submitted to Hacker News before.                  |
| `--hn-max`      | `FEEDSCAN_HN_MAX`      | `200`          | Most Hacker News lookups in one run, `0` for no cap.                         |
| `--hn-submit`   | `FEEDSCAN_HN_SUBMIT`   | `false`        | Add each post's Hacker News submit link, URL and title filled in.            |
| `--format`      | `FEEDSCAN_FORMAT`      | `table`        | `table` or `json`. The table shortens titles and URLs; `json` does not.      |

```sh
feedscan --days 7 -n 0                             # everything from the last week
feedscan --checkpoint 512kb.club.checkpoint.json   # one source only
feedscan --exclude example.com                     # also hides blog.example.com
feedscan --format json | jq -r '.[0].url'          # the newest post's full URL
```

The remembered posts live in one file under your user cache directory. Deleting it is safe: the
next `feedscan` fetches everything again. Listing never changes a checkpoint file.

### Hacker News

Two flags, both off by default, for when you want to share what you found.

```text
$ feedscan -n 3 --hn        # an illustration, not real sites
TITLE                                               URL                                       DATE        HN
----------------------------------------------------------------------------------------------------------
Why I Left the Big City                             alice.example/big-city/                   2026-12-10  2pts 0c x1
Notes on a Small Web                                bob.example/small-web                     2026-12-09  -
Home                                                carol.example/                            2026-12-08  ?
```

`--hn` asks Hacker News' public search (`hn.algolia.com`) about each listed post, and only about
those: a post cut by `--limit` or `--exclude` is never looked up. The `HN` column reads:

- `-`: never submitted.
- `2pts 0c x1`: submitted once; the submission with the most points has 2 points and 0 comments.
- `?`: not known. The lookup failed, the run reached `--hn-max` before the post's first lookup, or
  the link is one that too many others start with to tell (a site's front page).

A link counts as the same link with `http` or `https`, with or without `www.`, a trailing slash or
a `#fragment`. The query string is part of the link, so `?v=1` and `?v=2` are two.

The answers are remembered like the posts are: for `--max-age`, until `--refresh`, and `--cached`
lists them without asking. The search allows 10,000 requests an hour from one address, so one run
makes at most `--hn-max` lookups, eight at a time, newest posts first; run again and the posts never
asked about go first. A lookup that fails never fails the listing.

`--hn-submit` adds a `SUBMIT` column with a link that opens Hacker News' submit form with the
post's URL and title filled in. It makes no request, and nothing is submitted until you press the
button there.

```sh
feedscan --hn --hn-submit -n 10                                   # both columns
feedscan --hn-submit --format json | jq -r '.[0].hn_submit_url'   # the newest post's submit link

# this week's posts that Hacker News has not seen
feedscan --hn --days 7 --format json | jq -r '.[] | select(.hn.submissions == 0) | .url'
```

In JSON a post gains `hn_submit_url` and an `hn` object: `submissions`, plus the `url`, `points`,
`comments` and `date` of the best submission. A never-submitted post has `"hn": {"submissions": 0}`;
a post that is not known has no `hn` at all.

## Scanning

`scan` fetches the page, takes every link to a different registrable domain (eTLD+1) than the
page's own, probes each for a feed, saves the feed URL and newest posts, and prints a summary. It
looks for `<link rel="alternate">` in the site's HTML first, then tries common paths such as
`/feed`, `/rss`, `/feed.xml` and `/atom.xml`. Only `https://` links are followed, with TLS 1.2 or
newer.

Each site ends up with one status: `active` (a feed with a post inside the `--days` window),
`stale` (a feed, no recent post), `no_feed` or `error`.

| Flag             | Env var                 | Default                      | Meaning                                                                                    |
| ---------------- | ----------------------- | ---------------------------- | ------------------------------------------------------------------------------------------ |
| `--url`          | `FEEDSCAN_URL`          |                              | Page to scan. Required.                                                                    |
| `--days`         | `FEEDSCAN_DAYS`         | `7`                          | Freshness window for `active`.                                                             |
| `--checkpoint`   | `FEEDSCAN_CHECKPOINT`   | `./<domain>.checkpoint.json` | Where to save results.                                                                     |
| `--max-urls`     | `FEEDSCAN_MAX_URLS`     | `0`                          | Cap on links to process, `0` for no cap.                                                   |
| `--max-posts`    | `FEEDSCAN_MAX_POSTS`    | `50`                         | Newest posts to save per site, `0` for none.                                               |
| `--dry-run`      | `FEEDSCAN_DRY_RUN`      | `false`                      | List the external links, skip feed probing.                                                |
| `--no-cache`     | `FEEDSCAN_NO_CACHE`     | `false`                      | Ignore earlier results in the checkpoint.                                                  |
| `--cache-ttl`    | `FEEDSCAN_CACHE_TTL`    | `24h`                        | How long a checkpointed result is reused.                                                  |
| `--verbose`      | `FEEDSCAN_VERBOSE`      | `false`                      | Print every site, not the summary and top 3.                                               |
| `--sort-by`      | `FEEDSCAN_SORT_BY`      | `latest_post`                | `url`, `status`, `latest_post`, `item_count` or `checked_at`.                              |
| `--sort-order`   | `FEEDSCAN_SORT_ORDER`   | `desc`                       | `asc` or `desc`.                                                                           |
| `--format`       | `FEEDSCAN_FORMAT`       | `json`                       | `json` or `table`.                                                                         |
| `--concurrency`  | `FEEDSCAN_CONCURRENCY`  | `8`                          | Sites probed at once.                                                                      |
| `--batch`        | `FEEDSCAN_BATCH`        | `32`                         | Links per batch. The checkpoint is saved after each batch, so an interrupted scan resumes. |
| `--timeout`      | `FEEDSCAN_TIMEOUT`      | `10s`                        | Per-request HTTP timeout.                                                                  |
| `--host-delay`   | `FEEDSCAN_HOST_DELAY`   | `500ms`                      | Minimum delay between requests to one host.                                                |
| `--max-body`     | `FEEDSCAN_MAX_BODY`     | `10485760`                   | Largest response body read, in bytes.                                                      |
| `--user-agent`   | `FEEDSCAN_USER_AGENT`   | `feedscan/1.0`               | HTTP User-Agent.                                                                           |
| `--header`, `-H` | `FEEDSCAN_HEADER`       |                              | Extra request header, `Name: value` (repeatable).                                          |
| `--headers-file` | `FEEDSCAN_HEADERS_FILE` |                              | File of `Name: value` lines, one header per line.                                          |

`FEEDSCAN_CONCURRENCY` and `FEEDSCAN_TIMEOUT` are read by both commands, so setting either changes
both.

```sh
feedscan scan --url example.com --dry-run                          # what would be probed
feedscan scan --url example.com --days 30 --verbose --format table
feedscan scan --url example.com --no-cache                         # probe everything again
```

A checkpoint holds, per site, its probe result and `visited_at`, plus a `posts` list with the
site's newest posts as of the scan. Scanning a page again updates the sites and keeps `visited_at`.

## Reading cursor

Keep track of which scanned sites you have already read. Each site in a checkpoint has a
`visited_at` timestamp, and `cursor` reads and changes it:

```sh
feedscan cursor --checkpoint 512kb.club.checkpoint.json unread -n 5   # not yet visited, newest post first
feedscan cursor --checkpoint 512kb.club.checkpoint.json mark https://adam.sr
feedscan cursor --checkpoint 512kb.club.checkpoint.json unmark https://adam.sr
feedscan cursor --checkpoint 512kb.club.checkpoint.json history       # visited, most recent first
feedscan cursor --checkpoint 512kb.club.checkpoint.json stats         # totals and a by-status breakdown
```

`--format json|table` (default `table`) and `FEEDSCAN_CHECKPOINT` work here too. `mark` and
`unmark` take an advisory lock on `<checkpoint>.lock`, so two terminals cannot overwrite each
other.

## Security

Please report vulnerabilities privately, as [SECURITY.md](SECURITY.md) describes.

## License

[Apache-2.0](LICENSE).

---

If feedscan helped you find something worth reading, a [star](https://github.com/meysam81/feedscan)
helps other people find it.
