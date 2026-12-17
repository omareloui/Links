package store

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestStoreLifecycle(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)

	pub, err := s.Create(ctx, Link{Slug: "Pub", URL: "https://example.com", CreatedAt: time.Now().Add(-time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if pub.Slug != "pub" {
		t.Fatalf("slug not lowercased: %q", pub.Slug)
	}
	priv, err := s.Create(ctx, Link{Slug: "priv_1", URL: "https://secret.dev", IsPrivate: true})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := s.Create(ctx, Link{Slug: "pub", URL: "https://x.y"}); !errors.Is(err, ErrSlugTaken) {
		t.Fatalf("want ErrSlugTaken, got %v", err)
	}

	if err := s.AddVisit(ctx, pub.ID, Visit{IP: "1.2.3.4", Source: "links", Location: &Location{Lat: 1, Lng: 2}}); err != nil {
		t.Fatal(err)
	}
	if err := s.AddVisit(ctx, pub.ID, Visit{IP: "5.6.7.8"}); err != nil {
		t.Fatal(err)
	}

	all, err := s.List(ctx, ListOptions{IncludePrivate: true, WithVisits: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 || all[0].ID != priv.ID {
		t.Fatalf("want newest first, got %+v", all)
	}
	if all[1].Clicks != 2 || len(all[1].Visits) != 2 || all[1].Visits[0].Source != "links" {
		t.Fatalf("visits not loaded: %+v", all[1])
	}
	b, _ := json.Marshal(all[1].Visits[0])
	if !strings.Contains(string(b), `"location":{"lat":1,"lng":2}`) {
		t.Fatalf("unexpected location json: %s", b)
	}

	public, _ := s.List(ctx, ListOptions{})
	if len(public) != 1 || public[0].Slug != "pub" {
		t.Fatalf("private leaked: %+v", public)
	}

	// Substring search with LIKE metacharacters must be literal.
	found, _ := s.List(ctx, ListOptions{IncludePrivate: true, Query: "_1"})
	if len(found) != 1 || found[0].Slug != "priv_1" {
		t.Fatalf("search _1: %+v", found)
	}
	found, _ = s.List(ctx, ListOptions{IncludePrivate: true, Query: "EXAMPLE"})
	if len(found) != 1 || found[0].Slug != "pub" {
		t.Fatalf("search EXAMPLE: %+v", found)
	}

	got, err := s.GetBySlug(ctx, "PUB")
	if err != nil || got.ID != pub.ID {
		t.Fatalf("GetBySlug: %v %+v", err, got)
	}

	if err := s.Delete(ctx, pub.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, pub.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	var n int
	s.db.QueryRow("SELECT COUNT(*) FROM visits").Scan(&n)
	if n != 0 {
		t.Fatalf("visits not cascaded: %d", n)
	}
}

func TestDeleteMany(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	var ids []int64
	for _, slug := range []string{"a", "b", "c"} {
		l, err := s.Create(ctx, Link{Slug: slug, URL: "https://example.com/" + slug})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, l.ID)
	}
	n, err := s.DeleteMany(ctx, []int64{ids[0], ids[2], 999})
	if err != nil || n != 2 {
		t.Fatalf("DeleteMany = %d, %v; want 2", n, err)
	}
	left, _ := s.List(ctx, ListOptions{IncludePrivate: true})
	if len(left) != 1 || left[0].Slug != "b" {
		t.Fatalf("left %+v", left)
	}
}
