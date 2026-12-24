package server

import (
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

const (
	jwtKeyFilename = "jwt.key"
	authPassKey    = "auth.password_hash"
	jwtTTL         = 7 * 24 * time.Hour
	minPassword    = 8
	keyChars       = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
)

const (
	passwordTooShort = "Use a password with at least 8 characters"
	tooManyTries     = "Too many attempts. Wait one minute and try again"
)

// limitBody is for the routes that answer before the login.
func limitBody(w http.ResponseWriter, r *http.Request) *http.Request {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	return r
}

// loadOrCreateJWTKey reads the 32-byte signing key from keyDir/jwt.key. keyDir is
// the project base dir (next to the executable), NOT the browsable workspace root
// (dataDir) — the signing key must never be listable/downloadable via the file
// manager. Legacy installs kept it at dataDir/jwt.key; if present there and not yet
// at the new location, it is migrated (key preserved, so sessions stay valid) and
// the old file removed so it disappears from the workspace. On first run a random
// key is generated and persisted.
func loadOrCreateJWTKey(keyDir, dataDir string) ([]byte, error) {
	path := filepath.Join(keyDir, jwtKeyFilename)
	// one-time migration out of the old in-workspace location.
	if legacy := filepath.Join(dataDir, jwtKeyFilename); legacy != path {
		if _, err := os.Stat(path); os.IsNotExist(err) {
			if data, rerr := os.ReadFile(legacy); rerr == nil {
				if werr := os.WriteFile(path, data, 0o600); werr == nil {
					_ = os.Remove(legacy)
					log.Printf("[auth] JWT key moved from %s to %s (out of the browsable workspace)", legacy, path)
				}
			}
		}
	}
	if data, err := os.ReadFile(path); err == nil && len(strings.TrimSpace(string(data))) >= 32 {
		return []byte(strings.TrimSpace(string(data))), nil
	}
	buf := make([]byte, 32)
	for i := range buf {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(keyChars))))
		if err != nil {
			return nil, fmt.Errorf("generate jwt key: %w", err)
		}
		buf[i] = keyChars[n.Int64()]
	}
	if err := os.WriteFile(path, buf, 0600); err != nil {
		return nil, fmt.Errorf("write jwt key: %w", err)
	}
	log.Printf("[auth] new JWT key saved in %s", path)
	return buf, nil
}

// signJWT issues a 7-day HS256 token for user ECHIS.
func signJWT(key []byte) (string, error) {
	return jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{
		Subject:   "ECHIS",
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(jwtTTL)),
		IssuedAt:  jwt.NewNumericDate(time.Now()),
	}).SignedString(key)
}

// verifyJWT returns true when tokenStr is a valid, non-expired HS256 token.
func verifyJWT(tokenStr string, key []byte) bool {
	t, err := jwt.Parse(tokenStr, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method")
		}
		return key, nil
	})
	return err == nil && t.Valid
}

// sessionSlack tolerates a database on another machine with a slightly different clock.
const sessionSlack = time.Minute

// validSession is verifyJWT plus the end of the sessions opened before the password was last changed, in
// the page or with reset-password.sh.
func (s *Server) validSession(tokenStr string) (bool, error) {
	if !verifyJWT(tokenStr, s.jwtKey) {
		return false, nil
	}
	if s.m == nil || s.m.pg == nil {
		return true, nil
	}
	var changed int64
	err := s.m.pg.QueryRow(`SELECT extract(epoch FROM updated_at)::bigint FROM settings WHERE key=$1`, authPassKey).Scan(&changed)
	if errors.Is(err, sql.ErrNoRows) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	var claims jwt.RegisteredClaims
	if _, _, err := jwt.NewParser().ParseUnverified(tokenStr, &claims); err != nil || claims.IssuedAt == nil {
		return false, nil
	}
	return claims.IssuedAt.Unix() >= changed-int64(sessionSlack.Seconds()), nil
}

// extractToken reads the JWT from Authorization: Bearer header,
// artex_token cookie, or ?token= query param (for SSE connections).
func extractToken(r *http.Request) string {
	if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
		return strings.TrimPrefix(h, "Bearer ")
	}
	if c, err := r.Cookie("artex_token"); err == nil && c.Value != "" {
		return c.Value
	}
	return r.URL.Query().Get("token")
}

// requireAuth wraps h with JWT validation.
// /api/auth/* and /api/health are exempt.
func (s *Server) requireAuth(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if strings.HasPrefix(p, "/api/auth/") || p == "/api/health" {
			h.ServeHTTP(w, r)
			return
		}
		tok := extractToken(r)
		if tok == "" {
			writeErr(w, 401, "Not signed in")
			return
		}
		valid, err := s.validSession(tok)
		if err != nil {
			writeErr(w, 503, "The database is not answering")
			return
		}
		if !valid {
			writeErr(w, 401, "The session is invalid or has expired")
			return
		}
		s.rememberLanguage(r)
		h.ServeHTTP(w, r)
	})
}

// GET /api/auth/status — reports whether the admin password has been initialised.
func (s *Server) authStatus(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	hash, _, _ := pg.GetSetting(authPassKey)
	writeJSON(w, 200, map[string]any{"initialized": hash != ""})
}

// POST /api/auth/init — sets the password for the first time; rejected if already set.
func (s *Server) authInit(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	if !localName(r.Host) {
		writeErr(w, 403, "Set the first password by opening the page with the IP address of the machine or with localhost")
		return
	}
	existing, _, err := pg.GetSetting(authPassKey)
	if err != nil {
		writeErr(w, 503, "The database is not answering")
		return
	}
	if existing != "" {
		writeErr(w, 403, "The password is already set")
		return
	}
	var req struct {
		Password string `json:"password"`
	}
	if err := decode(limitBody(w, r), &req); err != nil || req.Password == "" {
		writeErr(w, 400, "The password cannot be empty")
		return
	}
	if len(req.Password) < minPassword {
		writeErr(w, 400, passwordTooShort)
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		writeErr(w, 500, "Could not encrypt the password")
		return
	}
	// Two people may open the page at the same time: only the first one sets it.
	saved, err := pg.Exec(`INSERT INTO settings(key, value) VALUES ($1, $2)
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now() WHERE settings.value = ''`, authPassKey, string(hash))
	if err != nil {
		writeErr(w, 500, "Could not save: "+err.Error())
		return
	}
	if n, _ := saved.RowsAffected(); n != 1 {
		writeErr(w, 403, "The password is already set")
		return
	}
	tok, err := signJWT(s.jwtKey)
	if err != nil {
		writeErr(w, 500, "Could not create the session")
		return
	}
	writeJSON(w, 200, map[string]any{"token": tok})
}

// POST /api/auth/change-password — changes the admin password. Requires a valid
// token (this route is under /api/auth/* which requireAuth exempts, so the token
// is validated here) AND the current password.
func (s *Server) authChangePassword(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	if valid, err := s.validSession(extractToken(r)); err != nil || !valid {
		writeErr(w, 401, "Not signed in")
		return
	}
	var req struct {
		OldPassword string `json:"old_password"`
		NewPassword string `json:"new_password"`
	}
	if err := decode(limitBody(w, r), &req); err != nil {
		writeErr(w, 400, "Invalid request format")
		return
	}
	if req.NewPassword == "" {
		writeErr(w, 400, "The new password cannot be empty")
		return
	}
	if len(req.NewPassword) < minPassword {
		writeErr(w, 400, passwordTooShort)
		return
	}
	if !s.signIns.take(clientAddress(r), time.Now()) {
		writeErr(w, 429, tooManyTries)
		return
	}
	hash, ok, _ := pg.GetSetting(authPassKey)
	if !ok || hash == "" {
		writeErr(w, 403, "No password has been set yet; set one first")
		return
	}
	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(req.OldPassword)); err != nil {
		writeErr(w, 403, "The current password is wrong")
		return
	}
	newHash, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		writeErr(w, 500, "Could not encrypt the password")
		return
	}
	if err := pg.SetSetting(authPassKey, string(newHash)); err != nil {
		writeErr(w, 500, "Could not save: "+err.Error())
		return
	}
	s.signIns.forget(clientAddress(r))
	// The other sessions end; this one goes on with a new token.
	tok, err := signJWT(s.jwtKey)
	if err != nil {
		writeErr(w, 500, "Could not create the session")
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "token": tok})
}

// POST /api/auth/login — validates username/password and returns a JWT.
func (s *Server) authLogin(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := decode(limitBody(w, r), &req); err != nil {
		writeErr(w, 400, "Invalid request format")
		return
	}
	if !s.signIns.take(clientAddress(r), time.Now()) {
		writeErr(w, 429, tooManyTries)
		return
	}
	if req.Username != "ECHIS" {
		writeErr(w, 401, "Wrong username or password")
		return
	}
	hash, ok, _ := pg.GetSetting(authPassKey)
	if !ok || hash == "" {
		writeErr(w, 403, "No password has been set yet; set one first")
		return
	}
	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(req.Password)); err != nil {
		writeErr(w, 401, "Wrong username or password")
		return
	}
	s.signIns.forget(clientAddress(r))
	tok, err := signJWT(s.jwtKey)
	if err != nil {
		writeErr(w, 500, "Could not create the session")
		return
	}
	writeJSON(w, 200, map[string]any{"token": tok})
}
