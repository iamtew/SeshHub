package web

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestParsedFollowsEdit(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "base.html")
	bit := filepath.Join(dir, "bit.html")
	if err := os.WriteFile(base, []byte(`{{define "base.html"}}{{template "bit"}}{{end}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bit, []byte(`{{define "bit"}}one{{end}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	s := &Server{}
	files := []string{base, bit}
	body := func() string {
		t.Helper()
		tpl, err := s.parsed("p", files)
		if err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		if err := tpl.ExecuteTemplate(&buf, "base.html", nil); err != nil {
			t.Fatal(err)
		}
		return buf.String()
	}
	if got := body(); got != "one" {
		t.Fatalf("first: %q", got)
	}
	a, err := s.parsed("p", files)
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.parsed("p", files)
	if err != nil {
		t.Fatal(err)
	}
	if a != b {
		t.Fatal("unchanged files parsed again")
	}
	if err := os.WriteFile(bit, []byte(`{{define "bit"}}two!{{end}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(time.Second)
	if err := os.Chtimes(bit, future, future); err != nil {
		t.Fatal(err)
	}
	if got := body(); got != "two!" {
		t.Fatalf("edited: %q", got)
	}
}

func serveGzip(h http.Handler, r *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	gw := &gzipRW{ResponseWriter: rec, r: r}
	defer gw.Close()
	h.ServeHTTP(gw, r)
	return rec
}

func TestGzipCSS(t *testing.T) {
	body := bytes.Repeat([]byte("body{color:red}"), 40)
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		_, _ = w.Write(body)
	})
	req := httptest.NewRequest(http.MethodGet, "/static/css/app.css", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rec := serveGzip(h, req)
	if rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("encoding: %q", rec.Header().Get("Content-Encoding"))
	}
	if rec.Header().Get("Vary") != "Accept-Encoding" {
		t.Fatalf("vary: %q", rec.Header().Get("Vary"))
	}
	if rec.Header().Get("Content-Length") != "" {
		t.Fatalf("length: %q", rec.Header().Get("Content-Length"))
	}
	zr, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(body) {
		t.Fatalf("round trip %d bytes", len(got))
	}
}

func TestGzipSkipsPNGAndIdentity(t *testing.T) {
	raw := []byte{0x89, 0x50, 0x4e, 0x47}
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/a.png" {
			w.Header().Set("Content-Type", "image/png")
		} else {
			w.Header().Set("Content-Type", "text/css")
		}
		_, _ = w.Write(raw)
	})
	pngReq := httptest.NewRequest(http.MethodGet, "/a.png", nil)
	pngReq.Header.Set("Accept-Encoding", "gzip")
	png := serveGzip(h, pngReq)
	if png.Header().Get("Content-Encoding") != "" || png.Body.String() != string(raw) {
		t.Fatalf("png: %q %q", png.Header().Get("Content-Encoding"), png.Body.String())
	}
	plain := httptest.NewRequest(http.MethodGet, "/app.css", nil)
	got := serveGzip(h, plain)
	if got.Header().Get("Content-Encoding") != "" || got.Body.String() != string(raw) {
		t.Fatalf("identity: %q %q", got.Header().Get("Content-Encoding"), got.Body.String())
	}
	ranged := httptest.NewRequest(http.MethodGet, "/app.css", nil)
	ranged.Header.Set("Accept-Encoding", "gzip")
	ranged.Header.Set("Range", "bytes=0-1")
	skip := serveGzip(h, ranged)
	if skip.Header().Get("Content-Encoding") != "" || skip.Body.String() != string(raw) {
		t.Fatalf("range: %q %q", skip.Header().Get("Content-Encoding"), skip.Body.String())
	}
}
