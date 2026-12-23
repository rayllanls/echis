package server

import (
	"bytes"
	"io"
	"io/fs"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

// Workspace file manager — browse / view / edit / download / upload / delete the
// shared work dir (s.m.dir), where all agents write their artifacts. Every path is
// confined to the work dir root (traversal via ".." is neutralised). All routes sit
// behind requireAuth (see Handler()).

const (
	maxWorkspaceRead   = 2 << 20   // 2 MiB: files bigger than this aren't inlined for view/edit (download instead)
	maxWorkspaceUpload = 512 << 20 // 512 MiB per upload request
)

// wsResolve maps a user-supplied relative path to an absolute path INSIDE the work
// dir. It returns ok=false if the path would escape the root. filepath.Clean on a
// rooted copy collapses any ".." so nothing can climb above the root.
func (s *Server) wsResolve(rel string) (string, bool) {
	base := filepath.Clean(s.m.dir)
	rel = strings.TrimPrefix(strings.TrimSpace(rel), "/")
	clean := filepath.Clean("/" + rel) // e.g. "/a/../../etc" → "/etc" (still rooted at "/")
	abs := filepath.Clean(filepath.Join(base, clean))
	if abs != base && !strings.HasPrefix(abs, base+string(os.PathSeparator)) {
		return "", false
	}
	return abs, true
}

// wsRel renders an absolute path back as a workspace-relative path (forward slashes).
func (s *Server) wsRel(abs string) string {
	base := filepath.Clean(s.m.dir)
	rel, err := filepath.Rel(base, abs)
	if err != nil || rel == "." {
		return ""
	}
	return filepath.ToSlash(rel)
}

type wsEntry struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	Dir   bool   `json:"dir"`
	Size  int64  `json:"size"`
	MTime int64  `json:"mtime"` // unix millis
}

// openWorkspace opens the folder that limits rel: the one of the task or chat when rel is inside one,
// or the whole work dir. The commands of the agents control what is inside a task folder and could leave
// a link to a file of the server there; os.Root refuses to follow links out of the folder, even when
// they are created in the middle of the operation. name is rel seen from that folder.
func openWorkspace(dir, rel string) (root *os.Root, name string, err error) {
	parts := strings.SplitN(filepath.ToSlash(rel), "/", 3)
	if len(parts) == 3 && (parts[0] == "tasks" || parts[0] == "sessions" || parts[0] == "drafts") {
		dir, rel = filepath.Join(dir, parts[0], parts[1]), parts[2]
	}
	root, err = os.OpenRoot(dir)
	return root, filepath.Clean(filepath.FromSlash(rel)), err
}

// wsOpen resolves a user-supplied path. It answers the request itself when it returns ok=false.
func (s *Server) wsOpen(w http.ResponseWriter, path string) (root *os.Root, name, rel string, ok bool) {
	abs, valid := s.wsResolve(path)
	if !valid {
		writeErr(w, 400, "Invalid path")
		return nil, "", "", false
	}
	rel = s.wsRel(abs)
	root, name, err := openWorkspace(s.m.dir, rel)
	if err != nil {
		writeErr(w, 404, "The path does not exist")
		return nil, "", "", false
	}
	return root, name, rel, true
}

// GET /api/workspace/list?path=<rel>
func (s *Server) wsList(w http.ResponseWriter, r *http.Request) {
	root, name, rel, ok := s.wsOpen(w, r.URL.Query().Get("path"))
	if !ok {
		return
	}
	defer root.Close()
	fi, err := root.Stat(name)
	if err != nil {
		writeErr(w, 404, "The path does not exist")
		return
	}
	if !fi.IsDir() {
		writeErr(w, 400, "Not a folder")
		return
	}
	ents, err := fs.ReadDir(root.FS(), filepath.ToSlash(name))
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	out := make([]wsEntry, 0, len(ents))
	for _, e := range ents {
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, wsEntry{
			Name:  e.Name(),
			Path:  path.Join(rel, e.Name()),
			Dir:   e.IsDir(),
			Size:  info.Size(),
			MTime: info.ModTime().UnixMilli(),
		})
	}
	// Directories first, each group sorted by name.
	sort.Slice(out, func(i, j int) bool {
		if out[i].Dir != out[j].Dir {
			return out[i].Dir
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	writeJSON(w, 200, map[string]any{"path": rel, "entries": out})
}

// GET /api/workspace/read?path=<rel> — inline text for view/edit. Binary or oversize
// files return {binary:true}/{too_large:true} with no content (use download instead).
func (s *Server) wsRead(w http.ResponseWriter, r *http.Request) {
	root, name, rel, ok := s.wsOpen(w, r.URL.Query().Get("path"))
	if !ok {
		return
	}
	defer root.Close()
	fi, err := root.Stat(name)
	if err != nil {
		writeErr(w, 404, "File not found")
		return
	}
	if fi.IsDir() {
		writeErr(w, 400, "This is a folder and cannot be read as a file")
		return
	}
	if !fi.Mode().IsRegular() { // opening a pipe would wait forever
		writeErr(w, 400, "Not a regular file")
		return
	}
	if fi.Size() > maxWorkspaceRead {
		writeJSON(w, 200, map[string]any{"path": rel, "size": fi.Size(), "too_large": true, "binary": true})
		return
	}
	data, err := root.ReadFile(name)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
		writeJSON(w, 200, map[string]any{"path": rel, "size": fi.Size(), "binary": true})
		return
	}
	writeJSON(w, 200, map[string]any{"path": rel, "size": fi.Size(), "binary": false, "content": string(data)})
}

// POST /api/workspace/write  {path, content} — create/overwrite a text file.
func (s *Server) wsWrite(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	root, name, rel, ok := s.wsOpen(w, req.Path)
	if !ok {
		return
	}
	defer root.Close()
	if rel == "" {
		writeErr(w, 400, "Invalid path")
		return
	}
	if fi, err := root.Stat(name); err == nil && fi.IsDir() {
		writeErr(w, 400, "The destination is a folder")
		return
	}
	if err := root.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if err := root.WriteFile(name, []byte(req.Content), 0o644); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "path": rel})
}

// POST /api/workspace/mkdir  {path}
func (s *Server) wsMkdir(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path string `json:"path"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	root, name, rel, ok := s.wsOpen(w, req.Path)
	if !ok {
		return
	}
	defer root.Close()
	if rel == "" {
		writeErr(w, 400, "Invalid path")
		return
	}
	if err := root.MkdirAll(name, 0o755); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "path": rel})
}

// DELETE /api/workspace/delete?path=<rel> — removes a file or a directory tree
// (confined to the work dir; the root itself can't be deleted).
func (s *Server) wsDelete(w http.ResponseWriter, r *http.Request) {
	root, name, rel, ok := s.wsOpen(w, r.URL.Query().Get("path"))
	if !ok {
		return
	}
	defer root.Close()
	if rel == "" {
		writeErr(w, 400, "The workspace root folder cannot be deleted")
		return
	}
	if _, err := root.Lstat(name); err != nil {
		writeErr(w, 404, "The path does not exist")
		return
	}
	if err := root.RemoveAll(name); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

// GET /api/workspace/download?path=<rel> — stream a file as an attachment.
func (s *Server) wsDownload(w http.ResponseWriter, r *http.Request) {
	root, name, _, ok := s.wsOpen(w, r.URL.Query().Get("path"))
	if !ok {
		return
	}
	defer root.Close()
	fi, err := root.Stat(name)
	if err != nil || !fi.Mode().IsRegular() {
		writeErr(w, 404, "File not found")
		return
	}
	file, err := root.Open(name)
	if err != nil {
		writeErr(w, 404, "File not found")
		return
	}
	defer file.Close()
	name = filepath.Base(name)
	// RFC 5987 filename* keeps non-ASCII names intact; plain filename is the fallback.
	w.Header().Set("Content-Disposition", "attachment; filename=\""+sanitizeFilename(name)+"\"; filename*=UTF-8''"+url.PathEscape(name))
	http.ServeContent(w, r, name, fi.ModTime(), file)
}

// POST /api/workspace/upload?path=<dir> — multipart form field "file" (one or more).
func (s *Server) wsUpload(w http.ResponseWriter, r *http.Request) {
	_, _, rel, ok := s.wsOpen(w, strings.TrimSuffix(r.URL.Query().Get("path"), "/"))
	if !ok {
		return
	}
	// A file inside the folder of a task is limited to that folder, even at its top.
	root, dir, err := openWorkspace(s.m.dir, path.Join(rel, "x"))
	if err != nil {
		writeErr(w, 400, "The destination folder does not exist")
		return
	}
	defer root.Close()
	dir = filepath.Dir(dir)
	if fi, err := root.Stat(dir); err != nil || !fi.IsDir() {
		writeErr(w, 400, "The destination folder does not exist")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxWorkspaceUpload)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeErr(w, 400, "Could not read the upload, or it is too large: "+err.Error())
		return
	}
	files := r.MultipartForm.File["file"]
	if len(files) == 0 {
		writeErr(w, 400, "Missing file (form field \"file\")")
		return
	}
	saved := 0
	for _, hdr := range files {
		name := filepath.Base(hdr.Filename) // strip any path component
		if name == "" || name == "." || name == ".." {
			continue
		}
		if err := saveUpload(hdr, root, filepath.Join(dir, name), os.O_TRUNC); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		saved++
	}
	writeJSON(w, 200, map[string]any{"uploaded": saved})
}

// saveUpload writes the file inside root; mode is os.O_TRUNC to replace or os.O_EXCL to refuse a file
// that already exists.
func saveUpload(hdr *multipart.FileHeader, root *os.Root, dest string, mode int) error {
	src, err := hdr.Open()
	if err != nil {
		return err
	}
	defer src.Close()
	out, err := root.OpenFile(dest, os.O_CREATE|os.O_WRONLY|mode, 0o644)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, src)
	return err
}

// sanitizeFilename strips characters unsafe for a Content-Disposition filename token.
func sanitizeFilename(name string) string {
	name = strings.ReplaceAll(name, "\"", "")
	name = strings.ReplaceAll(name, "\\", "")
	name = strings.ReplaceAll(name, "\n", "")
	name = strings.ReplaceAll(name, "\r", "")
	return name
}
