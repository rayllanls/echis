package wordlists

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type entry struct {
	name, body string
	kind       byte
}

func archive(t *testing.T, entries ...entry) (packed []byte, hash string) {
	t.Helper()
	var plain, out bytes.Buffer
	w := tar.NewWriter(&plain)
	for _, e := range entries {
		h := &tar.Header{Name: e.name, Typeflag: e.kind, Mode: 0o777}
		if e.kind == tar.TypeReg {
			h.Size = int64(len(e.body))
		} else {
			h.Linkname = e.body
		}
		if err := w.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if e.kind == tar.TypeReg {
			_, _ = w.Write([]byte(e.body))
		}
	}
	w.Close()
	sum := sha256.Sum256(plain.Bytes())
	z := gzip.NewWriter(&out)
	_, _ = z.Write(plain.Bytes())
	z.Close()
	return out.Bytes(), hex.EncodeToString(sum[:])
}

func TestInstall(t *testing.T) {
	body, hash := archive(t,
		entry{"L-1/Discovery/common.txt", "admin\n", tar.TypeReg},
		entry{"L-1/Payloads/shell.txt", "bad", tar.TypeReg},
		entry{"L-1/Passwords/more.tar.gz", "bad", tar.TypeReg},
		entry{"L-1/Discovery/link", "/etc/passwd", tar.TypeSymlink},
		entry{"L-1/../../Discovery/escape.txt", "bad", tar.TypeReg},
		entry{"L-1/Passwords/a/b.txt", "123456\n", tar.TypeReg},
	)
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write(body)
	}))
	defer srv.Close()
	good := List{ID: "lab", Size: 1000, url: srv.URL, sha256: hash, folder: true, keep: []string{"Discovery", "Passwords"}}
	base := t.TempDir()
	dir := filepath.Join(base, "wordlists")

	var seen int64
	if err := good.Install(t.Context(), dir, "", func(n int64) { seen = n }); err != nil {
		t.Fatal(err)
	}
	if !good.Installed(dir) || seen != int64(len(body)) {
		t.Errorf("installed %v, progress %d of %d", good.Installed(dir), seen, len(body))
	}
	var files []string
	_ = filepath.Walk(base, func(p string, fi os.FileInfo, _ error) error {
		if !fi.IsDir() {
			rel, _ := filepath.Rel(dir, p)
			files = append(files, rel)
			if fi.Mode()&0o111 != 0 {
				t.Errorf("%s is executable", rel)
			}
		}
		return nil
	})
	if got := strings.Join(files, " "); got != "lab/Discovery/common.txt lab/Passwords/a/b.txt" {
		t.Errorf("files: %s", got)
	}
	if err := good.Remove(dir); err != nil || good.Installed(dir) {
		t.Errorf("remove: %v", err)
	}

	// Nothing stays behind when it goes wrong.
	fails := func(name, want string, ctx context.Context, l List) {
		t.Helper()
		err := l.Install(ctx, dir, "", func(int64) {})
		left, _ := os.ReadDir(dir)
		if err == nil || !strings.Contains(err.Error(), want) || l.Installed(dir) || len(left) > 0 {
			t.Errorf("%s: err=%v, left=%v", name, err, left)
		}
	}
	wrong := good
	wrong.sha256 = strings.Repeat("0", 64)
	fails("other contents", "not the expected", t.Context(), wrong)
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	fails("canceled", "canceled", canceled, good)
	status = http.StatusNotFound
	fails("missing", "404", t.Context(), good)
	status, body = http.StatusOK, body[:len(body)/2]
	fails("cut in the middle", "", t.Context(), good)
}

// The lists offered have a fixed version and a hash. ECHIS_TEST_DOWNLOAD=1 downloads them for real.
func TestLists(t *testing.T) {
	for _, l := range Lists {
		if len(l.sha256) != 64 || !strings.HasPrefix(l.url, "https://") || !strings.Contains(l.url, secListsCommit) {
			t.Errorf("%s is not pinned", l.ID)
		}
		if os.Getenv("ECHIS_TEST_DOWNLOAD") == "" {
			continue
		}
		dir := t.TempDir()
		if err := l.Install(t.Context(), dir, "", func(int64) {}); err != nil {
			t.Errorf("%s: %v", l.ID, err)
		}
		var size int64
		_ = filepath.Walk(filepath.Join(dir, l.ID), func(_ string, fi os.FileInfo, _ error) error {
			if !fi.IsDir() {
				size += fi.Size()
			}
			return nil
		})
		if size != l.Size {
			t.Errorf("%s has %d bytes, not %d", l.ID, size, l.Size)
		}
	}
}
