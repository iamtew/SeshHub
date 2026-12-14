package web

import (
	"bytes"
	"os"
	"path/filepath"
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
