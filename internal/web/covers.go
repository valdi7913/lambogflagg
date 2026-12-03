package web

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"time"

	"bookclub/internal/covers"
	"bookclub/internal/store"
)

// coverCache downloads book covers on first view and remembers links that
// failed, so a broken link doesn't slow down every page view.
type coverCache struct {
	fetcher *covers.Fetcher
	slots   chan struct{} // limits downloads running at once

	mu     sync.Mutex
	failed map[string]time.Time
}

// coverRetryAfter is how long a failed download isn't tried again.
const coverRetryAfter = 10 * time.Minute

func newCoverCache() *coverCache {
	return &coverCache{fetcher: covers.New(), slots: make(chan struct{}, 4), failed: map[string]time.Time{}}
}

func (c *coverCache) recentlyFailed(link string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	t, ok := c.failed[link]
	if ok && time.Since(t) > coverRetryAfter {
		delete(c.failed, link)
		return false
	}
	return ok
}

func (c *coverCache) markFailed(link string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.failed[link] = time.Now()
}

// bookCover serves a book's cover image from the database, downloading it
// the first time. The page links to it with ?v=<version of the cover link>,
// so the browser can keep it for a year: a new link gets a new address. If
// the image can't be downloaded, the browser is sent to the original link.
func (s *Server) bookCover(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	link, err := s.st.BookCoverURL(ctx, id)
	if err != nil {
		return err
	}
	if link == "" {
		return errNotFound
	}
	version := covers.Version(link)
	h := w.Header()
	h.Set("ETag", `"`+version+`"`)
	if r.URL.Query().Get("v") == version {
		h.Set("Cache-Control", "private, max-age=31536000, immutable")
	} else {
		h.Set("Cache-Control", "private, no-cache")
	}
	if r.Header.Get("If-None-Match") == `"`+version+`"` {
		w.WriteHeader(http.StatusNotModified)
		return nil
	}

	contentType, data, err := s.st.CoverImage(ctx, link)
	if errors.Is(err, store.ErrNotFound) {
		contentType, data, err = s.downloadCover(ctx, link)
		if err != nil {
			slog.Warn("cover download failed", "book", id, "err", err)
			h.Del("ETag")
			h.Set("Cache-Control", "no-store")
			http.Redirect(w, r, link, http.StatusFound)
			return nil
		}
	} else if err != nil {
		return err
	}

	h.Set("Content-Type", contentType)
	h.Set("Content-Length", strconv.Itoa(len(data)))
	_, err = w.Write(data)
	return err
}

// downloadCover fetches a cover and saves it. The download keeps going if the
// visitor leaves the page, so the next visitor gets the saved image.
func (s *Server) downloadCover(ctx context.Context, link string) (string, []byte, error) {
	c := s.covers
	if c.recentlyFailed(link) {
		return "", nil, errors.New("failed recently; not retrying yet")
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
	defer cancel()
	select {
	case c.slots <- struct{}{}:
		defer func() { <-c.slots }()
	case <-ctx.Done():
		return "", nil, ctx.Err()
	}
	// Another request may have saved it while this one waited.
	if contentType, data, err := s.st.CoverImage(ctx, link); err == nil {
		return contentType, data, nil
	}
	contentType, data, err := c.fetcher.Fetch(ctx, link)
	if err != nil {
		c.markFailed(link)
		return "", nil, err
	}
	if err := s.st.SaveCoverImage(ctx, link, contentType, data); err != nil {
		return "", nil, err
	}
	return contentType, data, nil
}
