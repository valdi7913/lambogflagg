package store

import (
	"context"
	"time"
)

// GoodreadsReview is a rating or review a member imported from Goodreads.
type GoodreadsReview struct {
	GoodreadsID int64
	BookID      *int64 // the club book it was matched to on import, if any
	Title       string
	Authors     string
	Rating      int // 1–5, or 0 for no rating
	Review      string
	Spoiler     bool
	DateRead    *time.Time
}

// ImportScope limits which of a member's earlier imported rows an import
// replaces. When All is set, every earlier row is replaced. Otherwise only rows
// for these club books (by ID or Goodreads ID) are.
type ImportScope struct {
	All          bool
	BookIDs      []int64
	GoodreadsIDs []int64
}

// ReplaceGoodreadsReviews deletes the member's earlier rows in scope, then
// saves rows.
func (s *Store) ReplaceGoodreadsReviews(ctx context.Context, q Querier, userID int64, scope ImportScope, rows []GoodreadsReview) error {
	var err error
	if scope.All {
		_, err = q.Exec(ctx, `DELETE FROM goodreads_reviews WHERE user_id = $1`, userID)
	} else {
		_, err = q.Exec(ctx, `DELETE FROM goodreads_reviews WHERE user_id = $1
			AND (book_id = ANY($2) OR goodreads_id = ANY($3))`, userID, scope.BookIDs, scope.GoodreadsIDs)
	}
	if err != nil || len(rows) == 0 {
		return err
	}
	n := len(rows)
	grIDs, bookIDs := make([]int64, n), make([]*int64, n)
	titles, authors, reviews := make([]string, n), make([]string, n), make([]string, n)
	ratings, spoilers, dates := make([]int32, n), make([]bool, n), make([]*time.Time, n)
	for i, r := range rows {
		grIDs[i], bookIDs[i] = r.GoodreadsID, r.BookID
		titles[i], authors[i], reviews[i] = r.Title, r.Authors, r.Review
		ratings[i], spoilers[i], dates[i] = int32(r.Rating), r.Spoiler, r.DateRead
	}
	_, err = q.Exec(ctx, `INSERT INTO goodreads_reviews
			(user_id, goodreads_id, book_id, title, authors, rating, review, spoiler, date_read)
		SELECT $1, * FROM unnest($2::bigint[], $3::bigint[], $4::text[], $5::text[], $6::smallint[],
			$7::text[], $8::boolean[], $9::date[])
		ON CONFLICT (user_id, goodreads_id) DO UPDATE SET book_id = excluded.book_id, title = excluded.title,
			authors = excluded.authors, rating = excluded.rating, review = excluded.review,
			spoiler = excluded.spoiler, date_read = excluded.date_read, imported_at = now()`,
		userID, grIDs, bookIDs, titles, authors, ratings, reviews, spoilers, dates)
	return wrap(err)
}

func (s *Store) DeleteGoodreadsReviews(ctx context.Context, q Querier, userID int64) error {
	_, err := q.Exec(ctx, `DELETE FROM goodreads_reviews WHERE user_id = $1`, userID)
	return err
}

// GoodreadsImport summarises a member's imported rows.
type GoodreadsImport struct {
	Count      int // rows saved
	Matched    int // rows that show on a club book's page
	ImportedAt *time.Time
}

func (s *Store) GoodreadsImportInfo(ctx context.Context, userID int64) (GoodreadsImport, error) {
	var gi GoodreadsImport
	err := s.Pool.QueryRow(ctx, `SELECT count(*),
		count(*) FILTER (WHERE r.book_id IS NOT NULL OR EXISTS (
			SELECT 1 FROM books b WHERE b.goodreads_url ~ ('goodreads\.com/([a-z]{2}/)?book/show/' || r.goodreads_id || '([^0-9]|$)'))),
		max(r.imported_at)
		FROM goodreads_reviews r WHERE r.user_id = $1`, userID).Scan(&gi.Count, &gi.Matched, &gi.ImportedAt)
	return gi, err
}

// MemberReview is a member's imported rating and review of a club book.
type MemberReview struct {
	UserID   int64
	Name     string
	Rating   int
	Review   string
	Spoiler  bool
	DateRead *time.Time
}

// BookReviews returns members' imported ratings of a club book: rows matched
// to the book on import, or with the same Goodreads ID as the book's link
// (goodreadsID, 0 if none). If a member has more than one, the one with the
// same Goodreads ID wins.
func (s *Store) BookReviews(ctx context.Context, bookID, goodreadsID int64) ([]MemberReview, error) {
	rows, err := s.Pool.Query(ctx, `SELECT user_id, name, rating, review, spoiler, date_read FROM (
			SELECT DISTINCT ON (r.user_id) r.user_id, u.display_name AS name, r.rating, r.review, r.spoiler, r.date_read
			FROM goodreads_reviews r JOIN users u ON u.id = r.user_id
			WHERE r.book_id = $1 OR ($2 > 0 AND r.goodreads_id = $2)
			ORDER BY r.user_id, (r.goodreads_id = $2) DESC, r.imported_at DESC
		) x ORDER BY lower(name)`, bookID, goodreadsID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MemberReview
	for rows.Next() {
		var m MemberReview
		if err := rows.Scan(&m.UserID, &m.Name, &m.Rating, &m.Review, &m.Spoiler, &m.DateRead); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
