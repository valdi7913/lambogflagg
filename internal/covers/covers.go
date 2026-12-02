// Package covers downloads book cover images so the app can serve them
// itself. Cover links usually point at Open Library, whose images arrive
// through slow redirects and may be cached by browsers for only a few hours.
package covers

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"syscall"
	"time"
)

// MaxBytes is the largest cover image the app downloads.
const MaxBytes = 2 << 20

// Version identifies a cover link. It goes in the image address, so a
// browser fetches the new image when a book's cover link changes.
func Version(link string) string {
	sum := sha256.Sum256([]byte(link))
	return hex.EncodeToString(sum[:])[:10]
}

// Allowed image types. SVG is left out on purpose: it can contain scripts,
// and the app serves covers from its own address.
var allowedTypes = map[string]bool{
	"image/jpeg": true,
	"image/png":  true,
	"image/gif":  true,
	"image/webp": true,
}

// Fetcher downloads cover images.
type Fetcher struct {
	client *http.Client
}

// New returns a Fetcher that refuses to connect to private, loopback and
// other internal addresses, so a cover link can't be used to reach the
// server's own network.
func New() *Fetcher { return newFetcher(false) }

func newFetcher(allowPrivate bool) *Fetcher {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	if !allowPrivate {
		dialer.Control = func(network, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			ip, err := netip.ParseAddr(host)
			if err != nil || !isPublic(ip) {
				return fmt.Errorf("cover address %s is not public", host)
			}
			return nil
		}
	}
	transport := &http.Transport{
		Proxy:                 nil,
		DialContext:           dialer.DialContext,
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: 10 * time.Second,
		MaxIdleConnsPerHost:   4,
		IdleConnTimeout:       30 * time.Second,
	}
	return &Fetcher{client: &http.Client{
		Transport: transport,
		Timeout:   15 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
				return errors.New("redirect to a non-web address")
			}
			return nil
		},
	}}
}

func isPublic(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsGlobalUnicast() && !ip.IsPrivate() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() &&
		// 100.64.0.0/10 (carrier-grade NAT) is used for internal networks too.
		!netip.MustParsePrefix("100.64.0.0/10").Contains(ip) &&
		// fc00::/7 is covered by IsPrivate; fdaa::/16 is Fly.io's private network.
		!netip.MustParsePrefix("fdaa::/16").Contains(ip)
}

// Fetch downloads the image at link and returns its type and bytes.
func (f *Fetcher) Fetch(ctx context.Context, link string) (contentType string, data []byte, err error) {
	u, err := url.Parse(link)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", nil, errors.New("not a web address")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return "", nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; bookclub-covers)")
	req.Header.Set("Accept", "image/webp,image/jpeg,image/png,image/gif;q=0.9,*/*;q=0.5")
	resp, err := f.client.Do(req)
	if err != nil {
		return "", nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", nil, fmt.Errorf("cover returned %s", resp.Status)
	}
	data, err = io.ReadAll(io.LimitReader(resp.Body, MaxBytes+1))
	if err != nil {
		return "", nil, err
	}
	if len(data) > MaxBytes {
		return "", nil, errors.New("cover image is too big")
	}
	// Trust the bytes, not the server's Content-Type header.
	contentType = http.DetectContentType(data)
	if !allowedTypes[contentType] {
		return "", nil, fmt.Errorf("cover is %s, not an image", contentType)
	}
	return contentType, data, nil
}
