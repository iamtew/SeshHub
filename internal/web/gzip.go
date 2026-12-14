package web

import (
	"compress/gzip"
	"net/http"
	"strings"
)

// gzipRW compresses HTML, CSS, and JS on GET. Images, fonts, and downloads pass through.
type gzipRW struct {
	http.ResponseWriter
	r   *http.Request
	gz  *gzip.Writer
	on  bool
	hdr bool
}

func (g *gzipRW) WriteHeader(code int) {
	if g.hdr {
		return
	}
	g.hdr = true
	if g.want() {
		// FileServer sets the raw size. Leaving it truncates the compressed body.
		g.Header().Del("Content-Length")
		g.Header().Set("Content-Encoding", "gzip")
		g.Header().Add("Vary", "Accept-Encoding")
		g.gz = gzip.NewWriter(g.ResponseWriter)
		g.on = true
	}
	g.ResponseWriter.WriteHeader(code)
}

func (g *gzipRW) want() bool {
	if g.r.Method != http.MethodGet || g.r.Header.Get("Range") != "" {
		return false
	}
	if g.Header().Get("Content-Encoding") != "" || !acceptsGzip(g.r.Header.Get("Accept-Encoding")) {
		return false
	}
	return gzipType(g.Header().Get("Content-Type"))
}

func (g *gzipRW) Write(p []byte) (int, error) {
	if !g.hdr {
		g.WriteHeader(http.StatusOK)
	}
	if g.on {
		return g.gz.Write(p)
	}
	return g.ResponseWriter.Write(p)
}

func (g *gzipRW) Close() error {
	if g.gz != nil {
		return g.gz.Close()
	}
	return nil
}

func acceptsGzip(h string) bool {
	for part := range strings.SplitSeq(h, ",") {
		name, _, _ := strings.Cut(strings.TrimSpace(part), ";")
		if strings.EqualFold(name, "gzip") {
			return true
		}
	}
	return false
}

func gzipType(ct string) bool {
	ct, _, _ = strings.Cut(ct, ";")
	switch strings.ToLower(strings.TrimSpace(ct)) {
	case "text/html", "text/css", "text/javascript", "application/javascript":
		return true
	default:
		return false
	}
}
