-- Cover images downloaded from books' cover links, so the app can serve them
-- itself with a long browser cache. Keyed by the link: when a book's cover
-- link changes, the old image is no longer used and is pruned.
CREATE TABLE cover_images (
    url          text        PRIMARY KEY,
    content_type text        NOT NULL,
    data         bytea       NOT NULL,
    fetched_at   timestamptz NOT NULL DEFAULT now()
);
