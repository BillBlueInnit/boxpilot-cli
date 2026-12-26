// Package update only installs a release asset after verification against
// the official GitHub metadata. Mirrors are transport-only.
package update

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/BillBlueInnit/boxpilot-cli/internal/store"
)

type Asset struct {
	Name   string
	Size   int64
	URL    string `json:"browser_download_url"`
	Digest string
}

type Release struct {
	Version string `json:"tag_name"`
	Pre     bool   `json:"prerelease"`
	Draft   bool
	Assets  []Asset
}

const maxFile = 160 << 20

func get(ctx context.Context, addr string, limit int64) ([]byte, error) {
	req, e := http.NewRequestWithContext(ctx, "GET", addr, nil)
	if e != nil {
		return nil, errors.New("invalid download URL")
	}
	req.Header.Set("User-Agent", "boxpilot-cli")
	cl := http.Client{Timeout: 3 * time.Minute}
	resp, e := cl.Do(req)
	if e != nil {
		return nil, e
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, errors.New(resp.Status)
	}
	b, e := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if int64(len(b)) > limit {
		return nil, errors.New("download size exceeded")
	}
	return b, e
}

func Name(self bool) string {
	s := "sing-box"
	if self {
		s = "boxpilot-cli"
	}
	if runtime.GOOS == "windows" {
		s += ".exe"
	}
	return s
}

func Find(ctx context.Context, self, pre bool) (Asset, error) {
	repo := "SagerNet/sing-box"
	if self {
		repo = "BillBlueInnit/boxpilot-cli"
	}
	b, e := get(ctx, "https://api.github.com/repos/"+repo+"/releases?per_page=20", 8<<20)
	if e != nil {
		return Asset{}, e
	}
	var releases []Release
	if e = json.Unmarshal(b, &releases); e != nil {
		return Asset{}, e
	}
	ext := ".tar.gz"
	if runtime.GOOS == "windows" {
		ext = ".zip"
	} else if runtime.GOOS == "linux" && !self {
		if loaders, _ := filepath.Glob("/lib/ld-musl-*.so.1"); len(loaders) > 0 {
			ext = "-musl.tar.gz"
		}
	}
	for _, r := range releases {
		if r.Draft || r.Pre && !pre {
			continue
		}
		name := strings.TrimSuffix(Name(self), ".exe") + "-" + strings.TrimPrefix(r.Version, "v") + "-" + runtime.GOOS + "-" + runtime.GOARCH + ext
		for _, a := range r.Assets {
			official := strings.HasPrefix(a.URL, "https://github.com/"+repo+"/releases/download/")
			if a.Name == name && official {
				return a, nil
			}
		}
	}
	return Asset{}, errors.New("no matching release; use a system binary")
}

func Extract(raw []byte, name string, zipFile bool) ([]byte, error) {
	read := func(r io.Reader) ([]byte, error) {
		b, e := io.ReadAll(io.LimitReader(r, maxFile+1))
		if len(b) == 0 || len(b) > maxFile {
			return nil, errors.New("unexpected binary size")
		}
		return b, e
	}
	if zipFile {
		z, e := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
		if e != nil {
			return nil, e
		}
		for _, f := range z.File {
			if filepath.Base(f.Name) == name && f.Mode().IsRegular() {
				r, e := f.Open()
				if e != nil {
					return nil, e
				}
				defer r.Close()
				return read(r)
			}
		}
	} else {
		gz, e := gzip.NewReader(bytes.NewReader(raw))
		if e != nil {
			return nil, e
		}
		defer gz.Close()
		t := tar.NewReader(io.LimitReader(gz, maxFile*2))
		for {
			h, e := t.Next()
			if e == io.EOF {
				break
			}
			if e != nil {
				return nil, e
			}
			if h.Typeflag == tar.TypeReg && filepath.Base(h.Name) == name {
				return read(t)
			}
		}
	}
	return nil, errors.New("binary missing in archive")
}

func Download(ctx context.Context, a Asset, mirror string, self bool) ([]byte, error) {
	if a.Size <= 0 || a.Size > maxFile || !strings.HasPrefix(a.Digest, "sha256:") {
		return nil, errors.New("official SHA-256 and size required")
	}
	if mirror != "" {
		m, e := url.Parse(mirror)
		if e != nil || m.Scheme != "https" || m.Host == "" {
			return nil, errors.New("expected HTTPS mirror prefix")
		}
	}
	raw, e := get(ctx, mirror+a.URL, a.Size)
	if e != nil {
		return nil, e
	}
	if int64(len(raw)) != a.Size || fmt.Sprintf("sha256:%x", sha256.Sum256(raw)) != a.Digest {
		return nil, errors.New("asset checksum failed")
	}
	return Extract(raw, Name(self), strings.HasSuffix(a.Name, ".zip"))
}

func Replace(path string, data []byte) error {
	old, e := os.ReadFile(path)
	if e == nil {
		if e = store.Atomic(path+".previous", old, 0755); e != nil {
			return e
		}
	} else if !os.IsNotExist(e) {
		return e
	}
	if runtime.GOOS == "windows" && len(old) > 0 {
		if exe, _ := os.Executable(); strings.EqualFold(exe, path) {
			rotated := path + ".running"
			if e = os.Rename(path, rotated); e != nil {
				return e
			}
			if e = store.Atomic(path, data, 0755); e != nil {
				return errors.Join(e, os.Rename(rotated, path))
			}
			return nil
		}
	}
	return store.Atomic(path, data, 0755)
}

func InstallSelf() (string, error) {
	exe, e := os.Executable()
	if e != nil {
		return "", e
	}
	home, e := os.UserHomeDir()
	if e != nil {
		return "", e
	}
	dir := filepath.Join(home, ".local", "bin")
	if runtime.GOOS != "windows" && os.Geteuid() == 0 {
		dir = "/usr/local/bin"
	}
	dest := filepath.Join(dir, Name(true))
	alias := "bp"
	if runtime.GOOS == "windows" {
		alias += ".exe"
	}
	data, e := os.ReadFile(exe)
	if e != nil {
		return "", e
	}
	if exe != dest {
		if _, e = os.Lstat(dest); !os.IsNotExist(e) {
			return "", errors.New("target exists")
		}
		if e = store.Atomic(dest, data, 0755); e != nil {
			return "", e
		}
	}
	target := filepath.Join(dir, alias)
	if _, e = os.Lstat(target); os.IsNotExist(e) {
		if runtime.GOOS == "windows" {
			e = os.Link(dest, target)
		} else {
			e = os.Symlink(Name(true), target)
		}
		if e != nil {
			return dest, e
		}
	}
	return dest, nil
}
