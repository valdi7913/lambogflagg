package store

import "context"

// BookCoverURL returns a book's cover link ("" if it has none).
func (s *Store) BookCoverURL(ctx context.Context, bookID int64) (string, error) {
	var link string
	err := s.Pool.QueryRow(ctx, `SELECT cover_url FROM books WHERE id = $1`, bookID).Scan(&link)
	return link, wrap(err)
}

// CoverImage returns a saved cover image, or ErrNotFound.
func (s *Store) CoverImage(ctx context.Context, link string) (contentType string, data []byte, err error) {
	err = s.Pool.QueryRow(ctx, `SELECT content_type, data FROM cover_images WHERE url = $1`, link).Scan(&contentType, &data)
	return contentType, data, wrap(err)
}

func (s *Store) SaveCoverImage(ctx context.Context, link, contentType string, data []byte) error {
	_, err := s.Pool.Exec(ctx, `INSERT INTO cover_images (url, content_type, data) VALUES ($1, $2, $3)
		ON CONFLICT (url) DO UPDATE SET content_type = excluded.content_type, data = excluded.data, fetched_at = now()`,
		link, contentType, data)
	return err
}

// PruneCoverImages deletes saved images that no book uses any more.
func (s *Store) PruneCoverImages(ctx context.Context) error {
	_, err := s.Pool.Exec(ctx, `DELETE FROM cover_images c WHERE NOT EXISTS (SELECT 1 FROM books b WHERE b.cover_url = c.url)`)
	return err
}
