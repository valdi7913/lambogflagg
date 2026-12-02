package goodreads

import (
	"errors"
	"strings"
	"testing"
)

// A trimmed export in the format Goodreads uses (with a byte order mark).
const export = "\ufeffBook Id,Title,Author,Author l-f,Additional Authors,ISBN,My Rating,Average Rating,Date Read,Date Added,Exclusive Shelf,My Review,Spoiler,Private Notes\n" +
	`5907,"The Hobbit, or There and Back Again",J.R.R. Tolkien,"Tolkien, J.R.R.",,"=""0618260307""",5,4.28,2023/05/14,2023/01/02,read,"Loved it.<br/><br/>Bilbo &amp; the dwarves <i>rule</i>.",true,secret note` + "\n" +
	`1,No rating,Someone,,,,0,3.9,,2024/01/01,to-read,,,` + "\n" +
	`2,Review only (Series #2),Other Person,,Co Writer,,0,3.9,,2024/01/01,read,Meh.,,` + "\n" +
	`5907,Duplicate row,J.R.R. Tolkien,,,,1,4.28,,,read,,,` + "\n"

func TestParseExport(t *testing.T) {
	got, err := ParseExport(strings.NewReader(export))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d entries, want 2: %+v", len(got), got)
	}
	h := got[0]
	if h.GoodreadsID != 5907 || h.Rating != 5 || !h.Spoiler {
		t.Errorf("hobbit = %+v", h)
	}
	if want := "Loved it.\n\nBilbo & the dwarves rule."; h.Review != want {
		t.Errorf("review = %q, want %q", h.Review, want)
	}
	if h.DateRead == nil || h.DateRead.Format("2006-01-02") != "2023-05-14" {
		t.Errorf("date read = %v", h.DateRead)
	}
	if got[1].Rating != 0 || got[1].Review != "Meh." || got[1].Authors != "Other Person, Co Writer" {
		t.Errorf("review-only = %+v", got[1])
	}
	for _, e := range got {
		if strings.Contains(e.Review, "secret") {
			t.Error("private notes must not be read")
		}
	}
}

func TestParseExportRejectsOtherFiles(t *testing.T) {
	for _, in := range []string{"", "name,email\nA,a@example.com\n"} {
		if _, err := ParseExport(strings.NewReader(in)); !errors.Is(err, ErrNotExport) {
			t.Errorf("ParseExport(%q) err = %v, want ErrNotExport", in, err)
		}
	}
}

func TestBookID(t *testing.T) {
	cases := map[string]int64{
		"https://www.goodreads.com/book/show/5907.The_Hobbit":      5907,
		"https://www.goodreads.com/book/show/5907-the-hobbit?ac=1": 5907,
		"https://goodreads.com/en/book/show/12345":                 12345,
		"https://www.goodreads.com/search?q=hobbit":                0,
		"https://openlibrary.org/works/OL27482W/book/show/1":       0,
		"": 0,
	}
	for in, want := range cases {
		if got := BookID(in); got != want {
			t.Errorf("BookID(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestMatch(t *testing.T) {
	books := []Book{
		{ID: 1, Link: "https://www.goodreads.com/book/show/5907.The_Hobbit", Title: "The Hobbit", Authors: "J. R. R. Tolkien"},
		{ID: 2, Title: "Sjálfstætt fólk", Authors: "Halldór Laxness"},
		{ID: 3, Title: "Dune", Authors: "Frank Herbert"},
		{ID: 4, Title: "Dune", Authors: "Frank Herbert"}, // ambiguous: two club books
	}
	entries := []Entry{
		{GoodreadsID: 5907, Title: "Anything", Authors: "Someone"},                         // by link
		{GoodreadsID: 77, Title: "Sjálfstætt fólk: Hetjusaga", Authors: "Halldór Laxness"}, // by title, other edition
		{GoodreadsID: 78, Title: "Sjálfstætt fólk", Authors: "Another Writer"},             // wrong author
		{GoodreadsID: 79, Title: "Dune (Dune #1)", Authors: "Frank Herbert"},               // ambiguous
	}
	got := Match(entries, books)
	want := map[int64]int64{5907: 1, 77: 2}
	if len(got) != len(want) {
		t.Fatalf("Match = %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("Match[%d] = %d, want %d", k, got[k], v)
		}
	}
}

func TestParseExportDecimalRatings(t *testing.T) {
	// Newer exports write ratings as decimals.
	in := "Book Id,Title,Author,My Rating,My Review\n" +
		"1,A,X,3.0,\n" +
		"2,B,X,0,\n" +
		"3,C,X,5.0,Great\n"
	got, err := ParseExport(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Rating != 3 || got[1].Rating != 5 {
		t.Fatalf("got %+v, want ratings 3 and 5", got)
	}
}
