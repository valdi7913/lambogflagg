// Package goodreads reads the library export that Goodreads members can
// download (My Books → Import and export → Export Library), and matches its
// books to books in the club.
package goodreads

import (
	"encoding/csv"
	"errors"
	"html"
	"io"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Entry is one book from a member's export that has a rating or a review.
type Entry struct {
	GoodreadsID int64
	Title       string
	Authors     string // main author, then any additional authors
	Rating      int    // 1–5, or 0 for no rating
	Review      string // plain text
	Spoiler     bool
	DateRead    *time.Time
}

// ErrNotExport means the file isn't a Goodreads library export.
var ErrNotExport = errors.New("not a Goodreads export")

// ParseExport reads a Goodreads library export. It returns only books that
// have a rating or a review; shelved but unrated books are skipped. Private
// notes in the export are never read.
func ParseExport(r io.Reader) ([]Entry, error) {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	cr.LazyQuotes = true
	header, err := cr.Read()
	if err != nil {
		return nil, ErrNotExport
	}
	col := map[string]int{}
	for i, h := range header {
		h = strings.TrimSpace(strings.TrimPrefix(h, "\ufeff"))
		col[h] = i
	}
	for _, need := range []string{"Book Id", "Title", "My Rating"} {
		if _, ok := col[need]; !ok {
			return nil, ErrNotExport
		}
	}
	get := func(rec []string, name string) string {
		if i, ok := col[name]; ok && i < len(rec) {
			return strings.TrimSpace(rec[i])
		}
		return ""
	}

	var out []Entry
	seen := map[int64]bool{}
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, ErrNotExport
		}
		id, err := strconv.ParseInt(get(rec, "Book Id"), 10, 64)
		if err != nil || id <= 0 || seen[id] {
			continue
		}
		rating := parseRating(get(rec, "My Rating"))
		review := CleanReview(get(rec, "My Review"))
		if rating == 0 && review == "" {
			continue
		}
		seen[id] = true
		e := Entry{
			GoodreadsID: id,
			Title:       get(rec, "Title"),
			Authors:     joinAuthors(get(rec, "Author"), get(rec, "Additional Authors")),
			Rating:      rating,
			Review:      review,
			Spoiler:     strings.EqualFold(get(rec, "Spoiler"), "true"),
		}
		if d := get(rec, "Date Read"); d != "" {
			for _, layout := range []string{"2006/01/02", "2006-01-02"} {
				if t, err := time.Parse(layout, d); err == nil {
					e.DateRead = &t
					break
				}
			}
		}
		out = append(out, e)
	}
	return out, nil
}

// parseRating reads "My Rating", which newer exports write as "4.0" and older
// ones as "4". It returns 1–5, or 0 for no rating.
func parseRating(s string) int {
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f < 0 || f > 5 {
		return 0
	}
	return int(math.Round(f))
}

func joinAuthors(main, more string) string {
	parts := []string{}
	for _, a := range append([]string{main}, strings.Split(more, ",")...) {
		if a = strings.TrimSpace(a); a != "" {
			parts = append(parts, a)
		}
	}
	return strings.Join(parts, ", ")
}

var (
	reBreak  = regexp.MustCompile(`(?i)<br\s*/?>|</p>`)
	reTag    = regexp.MustCompile(`<[^>]*>`)
	reBlanks = regexp.MustCompile(`\n{3,}`)
)

// CleanReview turns the HTML in an exported review into plain text.
func CleanReview(s string) string {
	s = reBreak.ReplaceAllString(s, "\n")
	s = reTag.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = reBlanks.ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s)
}

var reBookURL = regexp.MustCompile(`goodreads\.com/(?:[a-z]{2}/)?book/show/(\d+)`)

// BookID reads the Goodreads book ID from a book link such as
// https://www.goodreads.com/book/show/5907.The_Hobbit. It returns 0 if the
// link isn't a Goodreads book link.
func BookID(link string) int64 {
	m := reBookURL.FindStringSubmatch(link)
	if m == nil {
		return 0
	}
	id, _ := strconv.ParseInt(m[1], 10, 64)
	return id
}

var reSeries = regexp.MustCompile(`\s*\([^)]*#[^)]*\)\s*$`)

// TitleKey simplifies a title for matching: it drops a series note such as
// "(Discworld, #1)" and any subtitle, ignores case and punctuation.
func TitleKey(title string) string {
	title = reSeries.ReplaceAllString(title, "")
	if i := strings.IndexAny(title, ":"); i > 0 {
		title = title[:i]
	}
	return words(title)
}

// AuthorMatches reports whether the main Goodreads author's last name appears
// in a club book's author list.
func AuthorMatches(goodreadsAuthors, clubAuthors string) bool {
	main, _, _ := strings.Cut(goodreadsAuthors, ",")
	names := strings.Fields(words(main))
	if len(names) == 0 {
		return false
	}
	last := names[len(names)-1]
	for _, w := range strings.Fields(words(clubAuthors)) {
		if w == last {
			return true
		}
	}
	return false
}

// words lowercases s and keeps only letters and digits, separated by single
// spaces.
func words(s string) string {
	var b strings.Builder
	space := false
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			space = false
			b.WriteRune(r)
		} else {
			space = true
		}
	}
	return b.String()
}

// Book is a club book to match exports against.
type Book struct {
	ID      int64
	Link    string // the book's Goodreads link, if any
	Title   string
	Authors string
}

// Match finds the club book for each entry and returns Goodreads ID → club
// book ID. A book matches when its Goodreads link has the same book ID.
// Otherwise, since a member may have rated a different edition, it matches
// when exactly one club book has the same title and the author's last name.
func Match(entries []Entry, books []Book) map[int64]int64 {
	byID := map[int64]int64{}
	byTitle := map[string][]Book{}
	for _, b := range books {
		if id := BookID(b.Link); id > 0 {
			byID[id] = b.ID
		}
		if k := TitleKey(b.Title); k != "" {
			byTitle[k] = append(byTitle[k], b)
		}
	}
	out := map[int64]int64{}
	for _, e := range entries {
		if id, ok := byID[e.GoodreadsID]; ok {
			out[e.GoodreadsID] = id
			continue
		}
		var found []int64
		for _, b := range byTitle[TitleKey(e.Title)] {
			if AuthorMatches(e.Authors, b.Authors) {
				found = append(found, b.ID)
			}
		}
		if len(found) == 1 {
			out[e.GoodreadsID] = found[0]
		}
	}
	return out
}
