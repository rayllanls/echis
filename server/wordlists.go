package server

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/rayllanls/echis/wordlists"
)

// listDownloads are the wordlists being downloaded. The zero value is ready to use.
type listDownloads struct {
	mu   sync.Mutex
	jobs map[string]*listDownload
}

type listDownload struct {
	cancel context.CancelFunc
	done   int64
	err    string // why the last one failed
	ended  bool
}

type wordlistStatus struct {
	wordlists.List
	Installed   bool   `json:"installed"`
	Downloading bool   `json:"downloading"`
	Done        int64  `json:"done"`
	Error       string `json:"error,omitempty"`
}

func (s *Server) wordlistDir() string {
	dir := filepath.Join(s.m.dir, "wordlists")
	if abs, err := filepath.Abs(dir); err == nil {
		return abs
	}
	return dir
}

// wordlistPath finds a downloaded list written as "rockyou" or "seclists/Discovery/DNS/x.txt". ok is
// false when the text is something else.
func (s *Server) wordlistPath(name string) (path string, ok bool, err error) {
	id, rest, _ := strings.Cut(filepath.ToSlash(name), "/")
	list, known := wordlists.Find(id)
	if !known {
		return "", false, nil
	}
	if !list.Installed(s.wordlistDir()) {
		return "", true, errors.New(list.Name + " is not installed. The user can download it in System → Wordlists")
	}
	if id == "rockyou" && rest == "" {
		rest = "rockyou.txt"
	}
	root, err := os.OpenRoot(filepath.Join(s.wordlistDir(), id))
	if err != nil {
		return "", true, err
	}
	defer root.Close()
	if fi, err := root.Stat(filepath.FromSlash(rest)); rest == "" || err != nil || !fi.Mode().IsRegular() {
		return "", true, errors.New(name + " is not a file of " + list.Name + `; see the names with: ls "$ECHIS_WORDLISTS/` + id + `"`)
	}
	return filepath.Join(s.wordlistDir(), id, filepath.FromSlash(rest)), true, nil
}

func (s *Server) listWordlists(w http.ResponseWriter, _ *http.Request) {
	s.lists.mu.Lock()
	defer s.lists.mu.Unlock()
	out := make([]wordlistStatus, 0, len(wordlists.Lists))
	for _, l := range wordlists.Lists {
		st := wordlistStatus{List: l, Installed: l.Installed(s.wordlistDir())}
		if j := s.lists.jobs[l.ID]; j != nil {
			st.Downloading, st.Done, st.Error = !j.ended, j.done, j.err
		}
		out = append(out, st)
	}
	writeJSON(w, 200, out)
}

func (s *Server) downloadWordlist(w http.ResponseWriter, r *http.Request) {
	list, ok := wordlists.Find(r.PathValue("id"))
	if !ok {
		writeErr(w, 404, "Wordlist not found")
		return
	}
	s.lists.mu.Lock()
	defer s.lists.mu.Unlock()
	if j := s.lists.jobs[list.ID]; j != nil && !j.ended {
		writeErr(w, 409, "This wordlist is already being downloaded")
		return
	}
	ctx, cancel := context.WithCancel(s.ctx) // the download goes on without the request
	j := &listDownload{cancel: cancel}
	if s.lists.jobs == nil {
		s.lists.jobs = map[string]*listDownload{}
	}
	s.lists.jobs[list.ID] = j
	go func() {
		defer cancel()
		err := list.Install(ctx, s.wordlistDir(), s.m.GlobalProxy(), func(n int64) {
			s.lists.mu.Lock()
			j.done = n
			s.lists.mu.Unlock()
		})
		s.lists.mu.Lock()
		defer s.lists.mu.Unlock()
		j.ended = true
		if err != nil && ctx.Err() == nil {
			j.err = err.Error()
			log.Printf("[wordlists] %s: %v", list.ID, err)
		}
	}()
	writeJSON(w, 202, map[string]any{"ok": true})
}

// removeWordlist stops the download or deletes the files.
func (s *Server) removeWordlist(w http.ResponseWriter, r *http.Request) {
	list, ok := wordlists.Find(r.PathValue("id"))
	if !ok {
		writeErr(w, 404, "Wordlist not found")
		return
	}
	s.lists.mu.Lock()
	defer s.lists.mu.Unlock()
	if j := s.lists.jobs[list.ID]; j != nil && !j.ended {
		j.cancel() // Install deletes what it wrote
	} else if err := list.Remove(s.wordlistDir()); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}
