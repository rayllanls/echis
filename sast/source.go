package sast

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

var (
	ErrBadURL    = errors.New("use an https:// Git address without a user name or password")
	ErrBadFolder = errors.New("folder not found")
)

// CheckURL accepts only plain https Git addresses. Credentials are refused
// because git would store them in the clone and expose them in the process list.
func CheckURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || strings.Trim(u.Path, "/") == "" ||
		u.RawQuery != "" || u.Fragment != "" {
		return "", ErrBadURL
	}
	return u.String(), nil
}

// Folders lists the projects placed directly under root.
func Folders(root string) ([]string, error) {
	entries, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return []string{}, nil
	}
	if err != nil {
		return nil, err
	}
	names := []string{}
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			names = append(names, e.Name())
		}
	}
	return names, nil
}

// Folder resolves one direct child of root, refusing symlinks and nested paths.
func Folder(root, name string) (string, error) {
	if name == "" || strings.HasPrefix(name, ".") || strings.ContainsAny(name, `/\`) || !filepath.IsLocal(name) {
		return "", ErrBadFolder
	}
	path := filepath.Join(root, name)
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() {
		return "", ErrBadFolder
	}
	return path, nil
}

const maxUploadFiles = 100_000

// Receive stores a folder sent by the browser in dest, which must not exist yet.
// Each part is named after the escaped relative path, starting with the folder's
// name. Git data is dropped: its configuration can make Git run commands.
func Receive(parts *multipart.Reader, dest string) (name string, err error) {
	if err := os.MkdirAll(dest, 0o700); err != nil {
		return "", err
	}
	root, err := os.OpenRoot(dest)
	if err != nil {
		return "", err
	}
	defer root.Close()
	for files := 0; ; {
		part, err := parts.NextPart()
		if errors.Is(err, io.EOF) {
			if files == 0 {
				return "", errors.New("the folder has no file to analyze")
			}
			return name, nil
		}
		if err != nil {
			return "", err
		}
		path, err := url.PathUnescape(part.FormName())
		if err != nil {
			return "", ErrBadFolder
		}
		top, rel, ok := strings.Cut(path, "/")
		if !ok || top == "" || strings.ContainsAny(path, "\\\x00") || !filepath.IsLocal(rel) || (name != "" && top != name) {
			return "", ErrBadFolder
		}
		name = top
		if slices.Contains(strings.Split(rel, "/"), ".git") {
			continue
		}
		if files++; files > maxUploadFiles {
			return "", errors.New("the folder has too many files")
		}
		if err := root.MkdirAll(filepath.Dir(rel), 0o700); err != nil {
			return "", err
		}
		file, err := root.OpenFile(rel, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return "", err
		}
		_, err = io.Copy(file, part)
		if err = errors.Join(err, file.Close()); err != nil {
			return "", err
		}
	}
}

// Clone makes a shallow copy and returns the commit it points to.
func Clone(ctx context.Context, address, dest, home string) (commit string, err error) {
	address, err = CheckURL(address)
	if err != nil {
		return "", err
	}
	if _, err := git(ctx, home, "clone", "--quiet", "--depth", "1", "--no-tags", "--", address, dest); err != nil {
		return "", err
	}
	return git(ctx, home, "-C", dest, "rev-parse", "HEAD")
}

// git accepts folders of another owner (safe.directory): in Docker, data/ can be on a disk where every
// file belongs to the user of the host, such as a Windows one, and Git would refuse the copy it just made.
func git(ctx context.Context, home string, args ...string) (string, error) {
	path, err := exec.LookPath("git")
	if err != nil {
		return "", errors.New("git is not installed")
	}
	out, errOut := &limitedBuffer{limit: 1 << 20}, &limitedBuffer{limit: 1 << 20}
	cmd := exec.CommandContext(ctx, path, append([]string{"-c", "core.hooksPath=/dev/null", "-c", "credential.helper=", "-c", "safe.directory=*"}, args...)...)
	cmd.Env = Env(home, "GIT_TERMINAL_PROMPT=0", "GIT_ALLOW_PROTOCOL=https", "GIT_LFS_SKIP_SMUDGE=1")
	cmd.Stdout, cmd.Stderr = out, errOut
	isolate(cmd)
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", failure("git", cmd.ProcessState.ExitCode(), errOut.String())
	}
	return strings.TrimSpace(out.String()), nil
}

type Line struct {
	Number int    `json:"number"`
	Text   string `json:"text"`
}

// ReadLines returns lines from..to of a file inside root. os.Root rejects paths
// and symlinks that leave the tree.
func ReadLines(root, file string, from, to int) ([]Line, error) {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	info, err := dir.Stat(filepath.FromSlash(file))
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", file)
	}
	f, err := dir.Open(filepath.FromSlash(file))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	lines := []Line{}
	in := bufio.NewScanner(f)
	in.Buffer(make([]byte, 64<<10), 8<<20)
	for n := 1; n <= to && in.Scan(); n++ {
		if n < from {
			continue
		}
		text := strings.ToValidUTF8(in.Text(), "\uFFFD")
		if r := []rune(text); len(r) > 500 {
			text = string(r[:500]) + "…"
		}
		lines = append(lines, Line{n, text})
	}
	return lines, in.Err()
}
