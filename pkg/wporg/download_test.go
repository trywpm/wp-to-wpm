package wporg

import (
	"archive/zip"
	"bytes"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"wpm-migration/pkg/store"
)

type entry struct {
	name, body string
	mode       fs.FileMode
}

func zipOf(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, e := range entries {
		h := &zip.FileHeader{Name: e.name, Method: zip.Deflate}
		h.SetMode(e.mode)
		f, err := w.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte(e.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// serve makes Download fetch from a server that answers every path in zips and
// 404 for the rest.
func serve(t *testing.T, zips map[string][]byte) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := zips[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	old := downloadURL
	downloadURL = srv.URL
	t.Cleanup(func() { downloadURL = old })
}

func TestDownload(t *testing.T) {
	serve(t, map[string][]byte{
		"/plugin/my-plugin.1.2.zip": zipOf(t,
			entry{"my-plugin/", "", fs.ModeDir | 0755},
			entry{"my-plugin/my-plugin.php", "<?php", 0644},
			entry{"my-plugin/bin/run", "#!/bin/sh", 0755},
			entry{"my-plugin/inc/deep/a.txt", "a", 0644},
			entry{"my-plugin/link", "my-plugin.php", fs.ModeSymlink | 0777},
		),
	})

	path, cleanup, err := Download(t.Context(), store.Plugin, "my-plugin", "1.2")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(path) != "1.2" || filepath.Base(filepath.Dir(path)) != "my-plugin" {
		t.Errorf("got path %q, want it to end in my-plugin/1.2", path)
	}
	for name, want := range map[string]string{"my-plugin.php": "<?php", "bin/run": "#!/bin/sh", "inc/deep/a.txt": "a"} {
		if got, err := os.ReadFile(filepath.Join(path, name)); err != nil || string(got) != want {
			t.Errorf("%s: got %q, error %v, want %q", name, got, err, want)
		}
	}
	if info, err := os.Stat(filepath.Join(path, "bin/run")); err != nil || info.Mode().Perm()&0100 == 0 {
		t.Errorf("bin/run is not executable: %v, %v", info, err)
	}
	if _, err := os.Lstat(filepath.Join(path, "link")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the symlink was extracted: %v", err)
	}

	cleanup()
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("cleanup left %q: %v", path, err)
	}
}

func TestDownloadRejects(t *testing.T) {
	serve(t, map[string][]byte{
		"/plugin/a.1.zip":  zipOf(t, entry{"a/../../evil", "x", 0644}),
		"/plugin/b.1.zip":  zipOf(t, entry{"other/b.php", "x", 0644}),
		"/plugin/c.1.zip":  zipOf(t, entry{"c/", "", fs.ModeDir | 0755}),
		"/plugin/d.1.zip":  []byte("not a zip"),
		"/theme/e.1.0.zip": zipOf(t, entry{"e/style.css", "x", 0644}),
	})

	for _, name := range []string{"a", "b", "c", "d"} {
		if path, _, err := Download(t.Context(), store.Plugin, name, "1"); err == nil || errors.Is(err, ErrNoZip) {
			t.Errorf("%s: got path %q and error %v, want an error that is not ErrNoZip", name, path, err)
		}
	}
	if _, _, err := Download(t.Context(), store.Plugin, "missing", "1"); !errors.Is(err, ErrNoZip) {
		t.Errorf("missing zip: got error %v, want ErrNoZip", err)
	}
	if _, _, err := Download(t.Context(), store.Plugin, "e", "1.0"); !errors.Is(err, ErrNoZip) {
		t.Errorf("a theme zip was served for a plugin: %v", err)
	}
	if _, cleanup, err := Download(t.Context(), store.Theme, "e", "1.0"); err != nil {
		t.Errorf("theme: %v", err)
	} else {
		cleanup()
	}
}

func TestDownloadRetries(t *testing.T) {
	calls := 0
	body := zipOf(t, entry{"p/p.php", "x", 0644})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls++; calls < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	old := downloadURL
	downloadURL = srv.URL
	t.Cleanup(func() { downloadURL = old })

	_, cleanup, err := Download(t.Context(), store.Plugin, "p", "1")
	if err != nil || calls != 3 {
		t.Fatalf("got error %v after %d requests, want success on the third", err, calls)
	}
	cleanup()
}
