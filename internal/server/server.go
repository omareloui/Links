// Package server wires HTTP routes for the JSON API and the htmx-driven UI.
package server

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/omareloui/links/internal/auth"
	"github.com/omareloui/links/internal/config"
	"github.com/omareloui/links/internal/geo"
	"github.com/omareloui/links/internal/store"
	"github.com/omareloui/links/web"
)

type Server struct {
	cfg   config.Config
	store *store.Store
	auth  *auth.Auth
	geo   *geo.Client
	log   *slog.Logger

	// Commit is the git commit the binary was built from, served by /health.
	Commit string

	// visits tracks in-flight background visit recordings so shutdown can wait for them.
	visits sync.WaitGroup
}

func New(cfg config.Config, st *store.Store, a *auth.Auth, g *geo.Client, log *slog.Logger) *Server {
	return &Server{cfg: cfg, store: st, auth: a, geo: g, log: log}
}

// Handler returns the root handler with middleware applied. It fails only on an invalid
// trusted origin in the config.
func (s *Server) Handler() (http.Handler, error) {
	mux := http.NewServeMux()

	// JSON API.
	mux.HandleFunc("POST /api/auth/sign", s.apiSign)
	mux.HandleFunc("GET /api/auth/is-authed", s.apiIsAuthed)
	mux.HandleFunc("GET /api/auth/refresh-token", s.apiRefreshToken)
	mux.HandleFunc("POST /api/auth/signout", s.apiSignout)
	mux.HandleFunc("GET /api/links", s.apiListLinks)
	mux.HandleFunc("POST /api/links", s.apiCreateLink)
	mux.HandleFunc("DELETE /api/links/{id}", s.apiDeleteLink)
	mux.HandleFunc("GET /api/visit/{slug}", s.apiVisit)
	mux.HandleFunc("GET /api/redirect/{slug}", s.apiRedirect)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "Page not found: "+r.URL.Path)
	})

	// Health check (deploys and the pantheon status page): up, and which commit is served.
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "commit": s.Commit})
	})

	// UI.
	mux.HandleFunc("GET /{$}", s.pageIndex)
	mux.HandleFunc("GET /links", s.uiLinks)
	mux.HandleFunc("POST /links", s.uiCreateLink)
	mux.HandleFunc("POST /links/delete", s.uiDeleteLinks)
	mux.HandleFunc("GET /links/{id}/visits", s.uiVisits)
	mux.HandleFunc("GET /slug-preview", s.uiSlugPreview)
	mux.HandleFunc("POST /auth/sign", s.uiSign)
	mux.HandleFunc("POST /auth/signout", s.uiSignout)
	mux.Handle("GET /static/", http.StripPrefix("/static/", cacheForever(http.FileServerFS(web.Static))))
	mux.HandleFunc("GET /favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/static/images/favicon-dark.svg", http.StatusMovedPermanently)
	})
	mux.HandleFunc("GET /{slug}", s.pageSlug)

	csrf, err := s.crossOriginProtection()
	if err != nil {
		return nil, err
	}
	return s.recoverer(s.logRequests(noStore(csrf.Handler(s.auth.Middleware(mux))))), nil
}

// crossOriginProtection rejects state-changing requests (POST, DELETE…) a browser sends from
// another site, so a page elsewhere can't create or delete links with the signed-in cookie.
// Requests without Sec-Fetch-Site or Origin (curl, scripts, API clients) pass.
func (s *Server) crossOriginProtection() (*http.CrossOriginProtection, error) {
	c := http.NewCrossOriginProtection()
	for _, o := range s.cfg.TrustedOrigins {
		if err := c.AddTrustedOrigin(o); err != nil {
			return nil, fmt.Errorf("TRUSTED_ORIGINS: %w", err)
		}
	}
	c.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.log.Warn("cross-origin request blocked", "method", r.Method, "path", r.URL.Path,
			"origin", r.Header.Get("Origin"), "sec-fetch-site", r.Header.Get("Sec-Fetch-Site"))
		const msg = "Cross-site request blocked."
		if strings.HasPrefix(r.URL.Path, "/api/") {
			writeError(w, http.StatusForbidden, msg)
			return
		}
		http.Error(w, msg, http.StatusForbidden)
	}))
	return c, nil
}

// noStore keeps every dynamic response out of shared and browser caches: pages and API
// answers depend on the auth cookie, so a cached signed-in response must never be served to
// someone signed out (or shown again after signing out). Static assets set their own policy.
func noStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/static/") {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Add("Vary", "Cookie")
		}
		next.ServeHTTP(w, r)
	})
}

// Wait blocks until background visit recordings finish or ctx is done.
func (s *Server) Wait(ctx context.Context) {
	done := make(chan struct{})
	go func() { s.visits.Wait(); close(done) }()
	select {
	case <-done:
	case <-ctx.Done():
	}
}

func cacheForever(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Has("v") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "public, max-age=3600")
		}
		h.ServeHTTP(w, r)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		// Static files and the health checks (every 15s) would drown the rest.
		if strings.HasPrefix(r.URL.Path, "/static/") || (r.URL.Path == "/health" && rec.status == http.StatusOK) {
			return
		}
		s.log.Info("request", "method", r.Method, "path", r.URL.Path, "status", rec.status, "dur", time.Since(start))
	})
}

func (s *Server) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler {
					panic(v)
				}
				s.log.Error("panic", "err", v, "path", r.URL.Path)
				writeError(w, http.StatusInternalServerError, "Internal Server Error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// clientIP returns the first X-Forwarded-For entry, falling back to the connection address.
func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		ip, _, _ := strings.Cut(xff, ",")
		return strings.TrimSpace(ip)
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// origin reconstructs the public origin (scheme://host) of the request.
func origin(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if p := r.Header.Get("X-Forwarded-Proto"); p != "" {
		scheme, _, _ = strings.Cut(p, ",")
	}
	host := r.Host
	if h := r.Header.Get("X-Forwarded-Host"); h != "" {
		host, _, _ = strings.Cut(h, ",")
	}
	return strings.TrimSpace(scheme) + "://" + strings.TrimSpace(host)
}
