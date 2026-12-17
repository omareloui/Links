package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/a-h/templ"

	"github.com/omareloui/links/internal/auth"
	"github.com/omareloui/links/internal/slug"
	"github.com/omareloui/links/internal/store"
	"github.com/omareloui/links/web/templates"
)

func (s *Server) render(w http.ResponseWriter, r *http.Request, status int, c templ.Component) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := c.Render(r.Context(), w); err != nil {
		s.log.Error("render", "path", r.URL.Path, "err", err)
	}
}

// uiError renders a plain-text error for htmx requests (shown by app.js as a toast).
func (s *Server) uiError(w http.ResponseWriter, r *http.Request, err error) {
	var he *httpError
	if !errors.As(err, &he) {
		s.log.Error("handler error", "path", r.URL.Path, "err", err)
		he = errStatus(http.StatusInternalServerError, "Something went wrong. Please try again later.")
	}
	http.Error(w, he.Message, he.Status)
}

func (s *Server) listFor(r *http.Request) ([]store.Link, error) {
	return s.store.List(r.Context(), store.ListOptions{
		IncludePrivate: auth.IsAuthed(r.Context()),
		Query:          r.FormValue("q"),
	})
}

func (s *Server) pageIndex(w http.ResponseWriter, r *http.Request) {
	links, err := s.listFor(r)
	if err != nil {
		s.uiError(w, r, err)
		return
	}
	s.render(w, r, http.StatusOK, templates.IndexPage(auth.IsAuthed(r.Context()), links))
}

func (s *Server) pageSlug(w http.ResponseWriter, r *http.Request) {
	link, err := s.visit(r, r.PathValue("slug"))
	var he *httpError
	if errors.As(err, &he) && he.Status == http.StatusNotFound {
		s.render(w, r, http.StatusNotFound, templates.NotFoundPage(r.PathValue("slug")))
		return
	}
	if err != nil {
		s.uiError(w, r, err)
		return
	}
	http.Redirect(w, r, link.URL, http.StatusFound)
}

func (s *Server) uiLinks(w http.ResponseWriter, r *http.Request) {
	links, err := s.listFor(r)
	if err != nil {
		s.uiError(w, r, err)
		return
	}
	s.render(w, r, http.StatusOK, templates.LinksList(auth.IsAuthed(r.Context()), links))
}

func (s *Server) uiCreateLink(w http.ResponseWriter, r *http.Request) {
	if err := requireAuth(r); err != nil {
		s.uiError(w, r, err)
		return
	}
	in := templates.CreateLinkValues{
		URL:       r.FormValue("url"),
		Slug:      r.FormValue("slug"),
		IsPrivate: r.FormValue("isPrivate") == "true",
	}
	link, err := s.createLink(r.Context(), createInput{URL: in.URL, Slug: in.Slug, IsPrivate: in.IsPrivate})
	var he *httpError
	if errors.As(err, &he) && he.Status < 500 {
		// Validation errors are shown inline in the form.
		s.render(w, r, http.StatusOK, templates.CreateLinkForm(in, he.Message))
		return
	}
	if err != nil {
		s.uiError(w, r, err)
		return
	}

	links, err := s.listFor(r)
	if err != nil {
		s.uiError(w, r, err)
		return
	}
	trigger, _ := json.Marshal(map[string]any{"link-created": map[string]string{"url": origin(r) + "/" + link.Slug}})
	w.Header().Set("HX-Trigger", string(trigger))
	s.render(w, r, http.StatusOK, templ.Join(
		templates.CreateLinkForm(templates.CreateLinkValues{}, ""),
		templates.LinksListOOB(true, links),
	))
}

// uiDeleteLinks deletes the links whose ids are posted (form field "id", repeated). The page
// hides the rows itself and sends this once its undo window ends, so it answers 204.
func (s *Server) uiDeleteLinks(w http.ResponseWriter, r *http.Request) {
	if err := requireAuth(r); err != nil {
		s.uiError(w, r, err)
		return
	}
	if err := r.ParseForm(); err != nil {
		s.uiError(w, r, errStatus(http.StatusBadRequest, "Invalid request."))
		return
	}
	ids := make([]int64, 0, len(r.PostForm["id"]))
	for _, raw := range r.PostForm["id"] {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			s.uiError(w, r, errStatus(http.StatusBadRequest, "Invalid link id."))
			return
		}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		s.uiError(w, r, errStatus(http.StatusBadRequest, "No links to delete."))
		return
	}
	if _, err := s.store.DeleteMany(r.Context(), ids); err != nil {
		s.uiError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) uiSlugPreview(w http.ResponseWriter, r *http.Request) {
	sl := slug.Create(r.FormValue("slug"))
	if sl == "" {
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write([]byte(templ.EscapeString(origin(r) + "/" + sl)))
}

func (s *Server) uiSign(w http.ResponseWriter, r *http.Request) {
	if !s.auth.CheckKey(r.FormValue("key")) {
		s.render(w, r, http.StatusOK, templates.SignForm("Invalid key"))
		return
	}
	if _, err := s.auth.SetCookie(w); err != nil {
		s.render(w, r, http.StatusOK, templates.SignForm("Something went wrong. Please try again later."))
		return
	}
	w.Header().Set("HX-Redirect", "/")
}

func (s *Server) uiSignout(w http.ResponseWriter, r *http.Request) {
	s.auth.ClearCookie(w)
	w.Header().Set("HX-Redirect", "/")
}

func (s *Server) uiVisits(w http.ResponseWriter, r *http.Request) {
	if err := requireAuth(r); err != nil {
		s.uiError(w, r, err)
		return
	}
	notFound := errStatus(http.StatusNotFound, "Can't find the requested link.")
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		s.uiError(w, r, notFound)
		return
	}
	link, err := s.store.GetByID(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		err = notFound
	}
	if err != nil {
		s.uiError(w, r, err)
		return
	}
	visits, err := s.store.ListVisits(r.Context(), id)
	if err != nil {
		s.uiError(w, r, err)
		return
	}
	s.render(w, r, http.StatusOK, templates.VisitDetails(link, templates.NewVisitStats(visits), visits))
}
