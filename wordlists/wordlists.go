// Package wordlists downloads large wordlists when the operator asks for them. Each one is pinned to a
// commit of its source and to the hash of its contents.
package wordlists

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// List is a wordlist that can be downloaded. Its files go to a folder with its ID.
type List struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Version  string `json:"version"`
	Source   string `json:"source"`
	Download int64  `json:"download"` // bytes, about
	Size     int64  `json:"size"`     // bytes on disk, about

	url    string
	sha256 string   // of the tar, not of the gzip around it: GitHub may compress it again
	folder bool     // the tar has everything inside one folder
	keep   []string // first folders to keep; empty = everything
}

const secListsCommit = "145f1f45ba7bc5fd6b3966d3a79bf95654deb20e" // tag 2026.2

// Lists are the wordlists offered.
var Lists = []List{
	{
		ID: "seclists", Name: "SecLists", Version: "2026.2", Source: "https://github.com/danielmiessler/SecLists/tree/2026.2",
		Download: 711_099_664, Size: 1_755_051_428,
		url:    "https://github.com/danielmiessler/SecLists/archive/" + secListsCommit + ".tar.gz",
		sha256: "1ce06771f3bca84c611fd87ab482ae8e31328e052edfe940e53367ec89b67a16", folder: true,
		// Payloads and Web-Shells are not wordlists: they have zip bombs and backdoors.
		keep: []string{"Ai", "Discovery", "Fuzzing", "Miscellaneous", "Passwords", "Pattern-Matching", "Usernames", "LICENSE"},
	},
	{
		ID: "rockyou", Name: "rockyou.txt", Version: "SecLists 2026.2", Source: "https://github.com/danielmiessler/SecLists/tree/2026.2/Passwords/Leaked-Databases",
		Download: 53_291_283, Size: 139_921_497,
		url:    "https://raw.githubusercontent.com/danielmiessler/SecLists/" + secListsCommit + "/Passwords/Leaked-Databases/rockyou.txt.tar.gz",
		sha256: "327325bf24da16973d5ef919e68ecf5692acefb361d8040360ec4377fe48550f",
	},
}

// Find returns the list with this ID.
func Find(id string) (List, bool) {
	i := slices.IndexFunc(Lists, func(l List) bool { return l.ID == id })
	if i < 0 {
		return List{}, false
	}
	return Lists[i], true
}

// Installed reports whether the list is complete in dir.
func (l List) Installed(dir string) bool {
	fi, err := os.Stat(filepath.Join(dir, l.ID))
	return err == nil && fi.IsDir()
}

// Remove deletes the list and what an interrupted download left.
func (l List) Remove(dir string) error {
	return errors.Join(os.RemoveAll(filepath.Join(dir, l.ID)), os.RemoveAll(l.partial(dir)))
}

func (l List) partial(dir string) string { return filepath.Join(dir, "."+l.ID+".part") }

// Install downloads the list to dir. It only appears there when it is complete and its hash is right.
// progress receives the bytes downloaded so far.
func (l List) Install(ctx context.Context, dir, proxy string, progress func(int64)) (err error) {
	if l.Installed(dir) {
		return nil
	}
	part := l.partial(dir)
	if err := os.RemoveAll(part); err != nil {
		return err
	}
	if err := os.MkdirAll(part, 0o755); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = os.RemoveAll(part)
		}
	}()
	transport := &http.Transport{Proxy: http.ProxyFromEnvironment, ResponseHeaderTimeout: time.Minute, TLSHandshakeTimeout: 30 * time.Second}
	defer transport.CloseIdleConnections()
	if proxy != "" {
		u, err := url.Parse(proxy)
		if err != nil {
			return err
		}
		transport.Proxy = http.ProxyURL(u)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, l.url, nil)
	if err != nil {
		return err
	}
	res, err := (&http.Client{Transport: transport}).Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("the source answered %s", res.Status)
	}
	unzipped, err := gzip.NewReader(&counter{r: res.Body, report: progress})
	if err != nil {
		return fmt.Errorf("the download is damaged: %w", err)
	}
	hash := sha256.New()
	// The hash is only known at the end, so the limit is what stops a file that is not the expected one.
	stream := io.TeeReader(io.LimitReader(unzipped, 2*l.Size+64<<20), hash)
	if err := l.extract(stream, part); err != nil {
		return err
	}
	if _, err := io.Copy(io.Discard, stream); err != nil {
		return err
	}
	if got := hex.EncodeToString(hash.Sum(nil)); got != l.sha256 {
		return fmt.Errorf("the contents are not the expected ones (sha256 %s)", got)
	}
	return os.Rename(part, filepath.Join(dir, l.ID))
}

func (l List) extract(stream io.Reader, dir string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	for in := tar.NewReader(stream); ; {
		h, err := in.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("the download is damaged: %w", err)
		}
		name := h.Name
		if l.folder {
			_, name, _ = strings.Cut(name, "/")
		}
		first, _, _ := strings.Cut(name, "/")
		if h.Typeflag != tar.TypeReg || !fs.ValidPath(h.Name) || !fs.ValidPath(name) || packed(name) || len(l.keep) > 0 && !slices.Contains(l.keep, first) {
			continue
		}
		if err := root.MkdirAll(path.Dir(name), 0o755); err != nil {
			return err
		}
		f, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err != nil {
			return err
		}
		_, err = io.Copy(f, in)
		if err = errors.Join(err, f.Close()); err != nil {
			return err
		}
	}
}

func packed(name string) bool {
	return slices.Contains([]string{".gz", ".zip", ".bz2", ".7z", ".xz", ".rar"}, strings.ToLower(path.Ext(name)))
}

type counter struct {
	r      io.Reader
	n      int64
	report func(int64)
}

func (c *counter) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	c.report(c.n)
	return n, err
}
