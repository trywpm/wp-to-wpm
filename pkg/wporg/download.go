package wporg

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"wpm-migration/pkg/store"
)

const (
	// maxZipSize and maxUnpackedSize bound the disk space one download can take.
	maxZipSize      = 1 << 30
	maxUnpackedSize = 4 << 30

	downloadRetries = 2
)

var (
	// ErrNoZip means wp.org serves no zip for the tag.
	ErrNoZip = errors.New("no zip for tag")

	downloadURL = "https://downloads.wordpress.org"

	// downloadClient has no timeout of its own. The request context bounds it.
	downloadClient = &http.Client{
		Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			MaxIdleConnsPerHost:   16,
			IdleConnTimeout:       90 * time.Second,
			ResponseHeaderTimeout: 60 * time.Second,
		},
	}
)

// Download fetches the zip that wp.org serves for a tag of a package and
// extracts it into a temp directory.
//
// It returns ErrNoZip if wp.org has no zip for the tag.
func Download(ctx context.Context, pkgType store.PackageType, name, tag string) (path string, cleanup func(), err error) {
	if !pkgType.Valid() {
		return "", nil, fmt.Errorf("invalid package type: %s", pkgType)
	}

	tempDir, err := os.MkdirTemp("", "zip-download-*")
	if err != nil {
		return "", nil, fmt.Errorf("failed to create temporary directory: %w", err)
	}
	cleanup = func() { _ = os.RemoveAll(tempDir) }

	zipURL := downloadURL + "/" + string(pkgType) + "/" + url.PathEscape(name+"."+tag+".zip")
	zipPath := filepath.Join(tempDir, "archive.zip")
	if err := fetch(ctx, zipURL, zipPath); err != nil {
		cleanup()
		return "", nil, err
	}

	path = filepath.Join(tempDir, name, tag)
	if err := unzip(zipPath, name, path); err != nil {
		cleanup()
		return "", nil, fmt.Errorf("failed to extract %s: %w", zipURL, err)
	}
	_ = os.Remove(zipPath)

	return path, cleanup, nil
}

// fetch downloads rawURL to dest. It retries a failed request.
func fetch(ctx context.Context, rawURL, dest string) error {
	var lastErr error
	for attempt := 0; attempt <= downloadRetries; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(attempt) * 500 * time.Millisecond):
			}
		}

		retry, err := fetchOnce(ctx, rawURL, dest)
		if err == nil {
			return nil
		}
		if !retry || ctx.Err() != nil {
			return err
		}
		lastErr = err
	}
	return lastErr
}

// fetchOnce downloads rawURL to dest. It reports whether a failed request is
// worth another attempt.
func fetchOnce(ctx context.Context, rawURL, dest string) (retry bool, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return false, fmt.Errorf("creating request: %w", err)
	}

	resp, err := downloadClient.Do(req)
	if err != nil {
		return true, fmt.Errorf("fetching %s: %w", rawURL, err)
	}
	defer func() { _ = resp.Body.Close() }()

	switch {
	case resp.StatusCode == http.StatusNotFound:
		return false, ErrNoZip
	case resp.StatusCode != http.StatusOK:
		retry = resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= http.StatusInternalServerError
		return retry, fmt.Errorf("fetching %s: unexpected status %d", rawURL, resp.StatusCode)
	}

	out, err := os.Create(dest)
	if err != nil {
		return false, err
	}
	n, err := io.Copy(out, io.LimitReader(resp.Body, maxZipSize+1))
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return true, fmt.Errorf("fetching %s: %w", rawURL, err)
	}
	if n > maxZipSize {
		return false, fmt.Errorf("fetching %s: zip is larger than %d bytes", rawURL, maxZipSize)
	}
	return false, nil
}

// unzip extracts the files under the directory root of the zip at zipPath into
// dest. It returns an error if an entry lies outside root.
func unzip(zipPath, root, dest string) error {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()

	var unpacked uint64
	for _, f := range r.File {
		unpacked += f.UncompressedSize64
	}
	if unpacked > maxUnpackedSize {
		return fmt.Errorf("unpacked size %d is larger than %d bytes", unpacked, maxUnpackedSize)
	}

	if err := os.MkdirAll(dest, 0755); err != nil {
		return err
	}

	dirs := map[string]struct{}{dest: {}}
	buf := make([]byte, 256<<10)
	files := 0
	for _, f := range r.File {
		rel, ok := strings.CutPrefix(f.Name, root+"/")
		if !ok {
			return fmt.Errorf("entry %q is outside %q", f.Name, root)
		}
		if rel == "" {
			continue
		}
		if !filepath.IsLocal(rel) {
			return fmt.Errorf("entry %q is not a local path", f.Name)
		}

		target := filepath.Join(dest, rel)
		mode := f.Mode()
		switch {
		case mode.IsDir():
			if err := os.MkdirAll(target, 0755); err != nil {
				return err
			}
			dirs[target] = struct{}{}
			continue
		case !mode.IsRegular():
			continue
		}

		if dir := filepath.Dir(target); !has(dirs, dir) {
			if err := os.MkdirAll(dir, 0755); err != nil {
				return err
			}
			dirs[dir] = struct{}{}
		}
		if err := extract(f, target, buf); err != nil {
			return fmt.Errorf("entry %q: %w", f.Name, err)
		}
		files++
	}

	if files == 0 {
		return errors.New("zip has no files")
	}
	return nil
}

func extract(f *zip.File, target string, buf []byte) error {
	src, err := f.Open()
	if err != nil {
		return err
	}
	defer func() { _ = src.Close() }()

	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, f.Mode().Perm()|0600)
	if err != nil {
		return err
	}
	_, err = io.CopyBuffer(out, src, buf)
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Chtimes(target, f.Modified, f.Modified)
}

func has(set map[string]struct{}, key string) bool {
	_, ok := set[key]
	return ok
}
