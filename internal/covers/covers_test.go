package covers

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

// A 1×1 PNG.
var png = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89\x00\x00\x00\rIDATx\x9cc\xf8\x0f\x00\x00\x01\x01\x00\x05\x18\xd8N\x00\x00\x00\x00IEND\xaeB`\x82")

func server(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/cover.png", func(w http.ResponseWriter, r *http.Request) { w.Write(png) })
	mux.HandleFunc("/redirect", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/cover.png", http.StatusFound) })
	mux.HandleFunc("/svg", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Write([]byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`))
	})
	mux.HandleFunc("/html", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/jpeg") // lies about its type
		w.Write([]byte("<html><body>hi</body></html>"))
	})
	mux.HandleFunc("/big", func(w http.ResponseWriter, r *http.Request) {
		w.Write(append(append([]byte{}, png...), bytes.Repeat([]byte{0}, MaxBytes)...))
	})
	mux.HandleFunc("/missing", http.NotFound)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestFetch(t *testing.T) {
	srv := server(t)
	f := newFetcher(true)
	ctx := context.Background()

	for _, path := range []string{"/cover.png", "/redirect"} {
		ct, data, err := f.Fetch(ctx, srv.URL+path)
		if err != nil || ct != "image/png" || !bytes.Equal(data, png) {
			t.Errorf("Fetch(%s) = %q, %d bytes, %v; want a PNG", path, ct, len(data), err)
		}
	}
	for _, path := range []string{"/svg", "/html", "/big", "/missing"} {
		if _, _, err := f.Fetch(ctx, srv.URL+path); err == nil {
			t.Errorf("Fetch(%s) succeeded, want an error", path)
		}
	}
	for _, link := range []string{"", "ftp://example.com/a.png", "file:///etc/passwd", "/relative.png"} {
		if _, _, err := f.Fetch(ctx, link); err == nil {
			t.Errorf("Fetch(%q) succeeded, want an error", link)
		}
	}
}

func TestFetchBlocksInternalAddresses(t *testing.T) {
	srv := server(t) // listens on 127.0.0.1
	_, _, err := New().Fetch(context.Background(), srv.URL+"/cover.png")
	if err == nil || !strings.Contains(err.Error(), "not public") {
		t.Fatalf("Fetch from loopback: err = %v, want 'not public'", err)
	}
}

func TestIsPublic(t *testing.T) {
	cases := map[string]bool{
		"8.8.8.8":         true,
		"207.241.224.2":   true, // archive.org
		"2606:4700::1111": true,
		"127.0.0.1":       false,
		"10.1.2.3":        false,
		"172.16.0.1":      false,
		"192.168.1.1":     false,
		"169.254.169.254": false, // cloud metadata service
		"100.64.0.1":      false,
		"0.0.0.0":         false,
		"::1":             false,
		"fd00::1":         false,
		"fdaa::3":         false,
		"fe80::1":         false,
		"::ffff:10.0.0.1": false,
	}
	for in, want := range cases {
		if got := isPublic(netip.MustParseAddr(in)); got != want {
			t.Errorf("isPublic(%s) = %v, want %v", in, got, want)
		}
	}
}

func TestVersion(t *testing.T) {
	a, b := Version("https://x/a.jpg"), Version("https://x/b.jpg")
	if len(a) != 10 || a == b || a != Version("https://x/a.jpg") {
		t.Errorf("Version: %q %q", a, b)
	}
}
