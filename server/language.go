package server

import (
	"log"
	"net/http"
	"strings"

	"github.com/Autumn-27/artex/locale"
)

const (
	languageCookie  = "echis_lang"
	languageSetting = "language"
)

// LoadLanguage restores the language chosen in the web interface; English is
// the default. The program calls it at startup, and tests that do not call it
// keep the source texts.
func (s *Server) LoadLanguage() {
	lang := locale.En
	if s.m != nil && s.m.pg != nil {
		if v, _, err := s.m.pg.GetSetting(languageSetting); err == nil {
			if l, ok := locale.Parse(v); ok {
				lang = l
			}
		}
	}
	locale.Set(lang)
}

func requestLanguage(r *http.Request) (locale.Lang, bool) {
	c, err := r.Cookie(languageCookie)
	if err != nil {
		return locale.Source, false
	}
	return locale.Parse(c.Value)
}

// rememberLanguage makes the language of an authenticated request the one of the
// installation, which agents, reports and notifications also use.
func (s *Server) rememberLanguage(r *http.Request) {
	lang, ok := requestLanguage(r)
	if !ok || lang == locale.Current() {
		return
	}
	locale.Set(lang)
	if s.m == nil || s.m.pg == nil {
		return
	}
	if err := s.m.pg.SetSetting(languageSetting, string(lang)); err != nil {
		log.Printf("[language] could not save the language: %v", err)
	}
}

// languageWriter carries the language of one response. Only the sign-in routes
// need it: before the sign-in, a visitor must not change the installation.
type languageWriter struct {
	http.ResponseWriter
	lang locale.Lang
}

func (w *languageWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (s *Server) withLanguage(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/auth/") {
			if lang, ok := requestLanguage(r); ok {
				w = &languageWriter{w, lang}
			}
		}
		next.ServeHTTP(w, r)
	})
}

func responseLang(w http.ResponseWriter) locale.Lang {
	if lw, ok := w.(*languageWriter); ok {
		return lw.lang
	}
	return locale.Current()
}
