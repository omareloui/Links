package templates

import (
	"testing"
	"time"

	"github.com/omareloui/links/internal/store"
)

func TestNewVisitStats(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	st := NewVisitStats([]store.Visit{
		{IP: "a", Source: "twitter", At: t0},
		{IP: "a", Source: "twitter", At: t0.Add(time.Hour)},
		{IP: "b", At: t0.Add(2 * time.Hour)},
		{IP: "c", Source: "links", At: t0.Add(-time.Hour)},
	})
	if st.Total != 4 || st.UniqueIPs != 3 || !st.Last.Equal(t0.Add(2*time.Hour)) {
		t.Fatalf("unexpected stats %+v", st)
	}
	want := []SourceCount{{"twitter", 2, 50}, {"", 1, 25}, {"links", 1, 25}}
	for i, w := range want {
		if st.Sources[i] != w {
			t.Errorf("source %d = %+v, want %+v", i, st.Sources[i], w)
		}
	}
	if empty := NewVisitStats(nil); empty.Total != 0 || len(empty.Sources) != 0 {
		t.Fatalf("empty stats %+v", empty)
	}
}

func TestDisplayURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://www.example.com/":      "example.com",
		"http://example.com/a/b?c=1":    "example.com/a/b?c=1",
		"https://github.com/omareloui/": "github.com/omareloui",
		"ftp://host/x":                  "ftp://host/x",
	} {
		if got := displayURL(in); got != want {
			t.Errorf("displayURL(%q) = %q, want %q", in, got, want)
		}
	}
}
