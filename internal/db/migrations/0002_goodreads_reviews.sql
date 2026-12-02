-- Ratings and reviews that members import from their Goodreads export (CSV).
-- One row per member per Goodreads book. A row shows on a club book's page when
-- the book's Goodreads link has the same book ID (goodreads_id), or when the
-- import matched it to the book by title and author (book_id).
CREATE TABLE goodreads_reviews (
    user_id      bigint      NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    goodreads_id bigint      NOT NULL,
    book_id      bigint      REFERENCES books(id) ON DELETE SET NULL,
    title        text        NOT NULL DEFAULT '',
    authors      text        NOT NULL DEFAULT '',
    rating       smallint    NOT NULL DEFAULT 0 CHECK (rating BETWEEN 0 AND 5),
    review       text        NOT NULL DEFAULT '',
    spoiler      boolean     NOT NULL DEFAULT false,
    date_read    date,
    imported_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, goodreads_id)
);
CREATE INDEX goodreads_reviews_goodreads_id ON goodreads_reviews (goodreads_id);
CREATE INDEX goodreads_reviews_book_id ON goodreads_reviews (book_id) WHERE book_id IS NOT NULL;
