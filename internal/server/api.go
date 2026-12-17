package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/omareloui/links/internal/auth"
	"github.com/omareloui/links/internal/store"
)

type errorBody struct {
	StatusCode    int    `json:"statusCode"`
	StatusMessage string `json:"statusMessage"`
	Message       string `json:"message"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, errorBody{StatusCode: status, StatusMessage: http.StatusText(status), Message: msg})
}

// writeErr maps an error to a JSON error response.
func (s *Server) writeErr(w http.ResponseWriter, r *http.Request, err error) {
	var he *httpError
	if errors.As(err, &he) {
		writeError(w, he.Status, he.Message)
		return
	}
	s.log.Error("handler error", "path", r.URL.Path, "err", err)
	writeError(w, http.StatusInternalServerError, "Internal Server Error")
}

func requireAuth(r *http.Request) error {
	if !auth.IsAuthed(r.Context()) {
		return errStatus(http.StatusUnauthorized, "You have to be authenticated.")
	}
	return nil
}

func (s *Server) apiSign(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Key *string `json:"key"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil || body.Key == nil {
		writeError(w, http.StatusUnprocessableEntity, "key is required.")
		return
	}
	if !s.auth.CheckKey(*body.Key) {
		writeError(w, http.StatusUnprocessableEntity, "Invalid key.")
		return
	}
	if _, err := s.auth.SetCookie(w); err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}

func (s *Server) apiIsAuthed(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, auth.IsAuthed(r.Context()))
}

func (s *Server) apiRefreshToken(w http.ResponseWriter, r *http.Request) {
	if err := requireAuth(r); err != nil {
		s.writeErr(w, r, err)
		return
	}
	token, err := s.auth.SetCookie(w)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"token": token, "expiresIn": s.cfg.JWTExpiresInRaw})
}

func (s *Server) apiSignout(w http.ResponseWriter, r *http.Request) {
	s.auth.ClearCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

type publicLink struct {
	Slug string `json:"slug"`
	URL  string `json:"url"`
}

func (s *Server) apiListLinks(w http.ResponseWriter, r *http.Request) {
	authed := auth.IsAuthed(r.Context())
	links, err := s.store.List(r.Context(), store.ListOptions{IncludePrivate: authed, WithVisits: authed})
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	if authed {
		writeJSON(w, http.StatusOK, links)
		return
	}
	out := make([]publicLink, len(links))
	for i, l := range links {
		out[i] = publicLink{Slug: l.Slug, URL: l.URL}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) apiCreateLink(w http.ResponseWriter, r *http.Request) {
	if err := requireAuth(r); err != nil {
		s.writeErr(w, r, err)
		return
	}
	var body struct {
		URL       string `json:"url"`
		Slug      string `json:"slug"`
		IsPrivate bool   `json:"isPrivate"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "Invalid body.")
		return
	}
	link, err := s.createLink(r.Context(), createInput{URL: body.URL, Slug: body.Slug, IsPrivate: body.IsPrivate})
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, link)
}

func (s *Server) apiDeleteLink(w http.ResponseWriter, r *http.Request) {
	if err := requireAuth(r); err != nil {
		s.writeErr(w, r, err)
		return
	}
	if err := s.deleteLink(r); err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) deleteLink(r *http.Request) error {
	notFound := errStatus(http.StatusNotFound, "Can't find the requested URL to remove.")
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return notFound
	}
	if err := s.store.Delete(r.Context(), id); errors.Is(err, store.ErrNotFound) {
		return notFound
	} else {
		return err
	}
}

func (s *Server) apiVisit(w http.ResponseWriter, r *http.Request) {
	link, err := s.visit(r, r.PathValue("slug"))
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	// The original handler returned the bare URL string; h3 sent it as text/html.
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Write([]byte(link.URL))
}

func (s *Server) apiRedirect(w http.ResponseWriter, r *http.Request) {
	link, err := s.visit(r, r.PathValue("slug"))
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	http.Redirect(w, r, link.URL, http.StatusFound)
}
