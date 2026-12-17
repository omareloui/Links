package server

import (
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/omareloui/links/internal/slug"
	"github.com/omareloui/links/internal/store"
)

const defaultSlugLength = 5

var validSlug = regexp.MustCompile(`^[a-z0-9\-_]+$`)

// reservedSlugs are paths routed elsewhere: a link with one of them could never be opened.
var reservedSlugs = map[string]bool{"api": true, "static": true, "links": true, "health": true, "slug-preview": true}

// httpError is an error with an HTTP status, mirroring h3's createError.
type httpError struct {
	Status  int
	Message string
}

func (e *httpError) Error() string { return e.Message }

func errStatus(status int, msg string) *httpError { return &httpError{Status: status, Message: msg} }

type createInput struct {
	URL       string
	Slug      string
	IsPrivate bool
}

// createLink validates input and stores a new link. Empty slugs get a random nanoid.
func (s *Server) createLink(ctx context.Context, in createInput) (store.Link, error) {
	in.URL = strings.TrimSpace(in.URL)
	if in.Slug == "" {
		in.Slug = nanoid(defaultSlugLength)
	}
	in.Slug = slug.Create(in.Slug)

	if !isValidURL(in.URL) {
		return store.Link{}, errStatus(http.StatusUnprocessableEntity, "Invalid url.")
	}
	if !validSlug.MatchString(in.Slug) {
		return store.Link{}, errStatus(http.StatusUnprocessableEntity, "Invalid slug. Use letters, numbers, dashes or underscores.")
	}
	if reservedSlugs[in.Slug] {
		return store.Link{}, errStatus(http.StatusConflict, "This slug is taken, try another one.")
	}

	link, err := s.store.Create(ctx, store.Link{Slug: in.Slug, URL: in.URL, IsPrivate: in.IsPrivate})
	if errors.Is(err, store.ErrSlugTaken) {
		return store.Link{}, errStatus(http.StatusConflict, "This slug is taken, try another one.")
	}
	return link, err
}

func isValidURL(raw string) bool {
	u, err := url.ParseRequestURI(raw)
	return err == nil && u.Scheme != "" && u.Host != ""
}

// visit resolves slug and records the visit in the background so the caller isn't
// delayed by the geolocation lookup.
func (s *Server) visit(r *http.Request, slugParam string) (store.Link, error) {
	link, err := s.store.GetBySlug(r.Context(), slugParam)
	if errors.Is(err, store.ErrNotFound) {
		return store.Link{}, errStatus(http.StatusNotFound, "Can't find the requested URL.")
	}
	if err != nil {
		return store.Link{}, err
	}

	q := r.URL.Query()
	source := q.Get("source")
	if source == "" {
		source = q.Get("s")
	}
	ip := clientIP(r)

	s.visits.Add(1)
	go func() {
		defer s.visits.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		v := store.Visit{IP: ip, At: time.Now().UTC()}
		if loc, err := s.geo.Lookup(ctx, ip); err == nil {
			v.IP = loc.IP
			v.Location = &store.Location{Lat: *loc.Latitude, Lng: *loc.Longitude}
		} else {
			s.log.Debug("geo lookup failed", "ip", ip, "err", err)
		}
		if source != "" {
			v.Source = slug.Create(source)
		}
		if err := s.store.AddVisit(ctx, link.ID, v); err != nil {
			s.log.Error("record visit", "slug", link.Slug, "err", err)
		}
	}()
	return link, nil
}

const nanoidAlphabet = "useandom-26T198340PX75pxJACKVERYMINDBUSHWOLF_GQZbfghjklqvwyzrict"

func nanoid(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	for i := range b {
		b[i] = nanoidAlphabet[b[i]&63]
	}
	return string(b)
}
