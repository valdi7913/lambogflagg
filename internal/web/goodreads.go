package web

import (
	"errors"
	"net/http"

	"bookclub/internal/goodreads"
	"bookclub/internal/store"
	"bookclub/internal/views"
)

// maxUploadBytes caps a request body. A Goodreads export with thousands of
// books and long reviews is still only a few megabytes.
const maxUploadBytes = 10 << 20

// meData collects what the account page shows.
func (s *Server) meData(r *http.Request) (views.MeData, error) {
	d := views.MeData{User: user(r), PwErrors: map[string]string{}}
	var err error
	d.Goodreads, err = s.st.GoodreadsImportInfo(r.Context(), d.User.ID)
	return d, err
}

// importGoodreads saves the ratings and reviews from a member's Goodreads
// export. Scope "wishlist" keeps only books on the club's want-to-read list;
// otherwise every rated or reviewed book is kept, so it also shows on club
// books added later.
func (s *Server) importGoodreads(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	u := user(r)
	fail := func(msg string) error {
		d, err := s.meData(r)
		if err != nil {
			return err
		}
		d.ImportErr = tr(r, msg)
		d.WishlistOnly = r.FormValue("scope") == "wishlist"
		return render(w, r, http.StatusUnprocessableEntity, views.MePage(d))
	}

	f, _, err := r.FormFile("file")
	if err != nil {
		return fail(trKey("Choose your Goodreads export file (a .csv file)."))
	}
	defer f.Close()
	entries, err := goodreads.ParseExport(f)
	if errors.Is(err, goodreads.ErrNotExport) {
		return fail(trKey("That file doesn't look like a Goodreads export. Export your library again and choose the .csv file."))
	} else if err != nil {
		return err
	}

	books, err := s.st.BooksForSelect(ctx)
	if err != nil {
		return err
	}
	all := r.FormValue("scope") != "wishlist"
	scope := store.ImportScope{All: all}
	var clubBooks []goodreads.Book
	for _, b := range books {
		if !all && !b.OnWishlist {
			continue
		}
		clubBooks = append(clubBooks, goodreads.Book{ID: b.ID, Link: b.GoodreadsURL, Title: b.Title, Authors: b.Authors})
		scope.BookIDs = append(scope.BookIDs, b.ID)
		if id := goodreads.BookID(b.GoodreadsURL); id > 0 {
			scope.GoodreadsIDs = append(scope.GoodreadsIDs, id)
		}
	}
	matches := goodreads.Match(entries, clubBooks)

	var rows []store.GoodreadsReview
	for _, e := range entries {
		bookID, matched := matches[e.GoodreadsID]
		if !all && !matched {
			continue
		}
		row := store.GoodreadsReview{GoodreadsID: e.GoodreadsID, Title: e.Title, Authors: e.Authors,
			Rating: e.Rating, Review: e.Review, Spoiler: e.Spoiler, DateRead: e.DateRead}
		if matched {
			row.BookID = &bookID
		}
		rows = append(rows, row)
	}

	err = s.st.Tx(ctx, func(q store.Querier) error {
		if err := s.st.ReplaceGoodreadsReviews(ctx, q, u.ID, scope, rows); err != nil {
			return err
		}
		return s.st.Log(ctx, q, u.ID, "update", "user", u.ID, store.M("imported their Goodreads ratings"), nil)
	})
	if err != nil {
		return err
	}
	s.flash(w, r, "ok", "Ratings and reviews saved: %d. Matched to club books: %d.", len(rows), len(matches))
	return redirect(w, r, "/me")
}

func (s *Server) deleteGoodreads(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	u := user(r)
	err := s.st.Tx(ctx, func(q store.Querier) error {
		if err := s.st.DeleteGoodreadsReviews(ctx, q, u.ID); err != nil {
			return err
		}
		return s.st.Log(ctx, q, u.ID, "delete", "user", u.ID, store.M("removed their imported Goodreads ratings"), nil)
	})
	if err != nil {
		return err
	}
	s.flash(w, r, "ok", "Your imported Goodreads ratings were removed.")
	return redirect(w, r, "/me")
}
