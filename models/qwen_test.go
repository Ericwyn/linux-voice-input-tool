package models

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestVerifiedDownload(t *testing.T) {
	body := "invalid"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, body) }))
	defer srv.Close()
	dir := t.TempDir()
	a := asset{Name: "part", URL: srv.URL, Size: 7, Digest: fmt.Sprintf("%x", sha256.Sum256([]byte("correct")))}
	set := []Model{{Dir: "model", Files: []string{a.Name}, assets: []asset{a}}}
	dst := filepath.Join(dir, "model", a.Name)
	if DownloadMissing(t.Context(), dir, set, nil, nil) == nil {
		t.Fatal("bad download succeeded")
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Fatal("bad file published")
	}
	body = "correct"
	if err := DownloadMissing(t.Context(), dir, set, nil, nil); err != nil || !a.valid(dst) {
		t.Fatal(err)
	}
	srv.Close()
	if err := DownloadMissing(t.Context(), dir, set, nil, nil); err != nil {
		t.Fatal(err)
	}
}
