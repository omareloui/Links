package templates

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/omareloui/links/internal/store"
)

// SourceCount is one row of the per-source breakdown.
type SourceCount struct {
	Source string
	Count  int
	// Percent of all visits, 0-100.
	Percent int
}

// VisitStats summarizes a link's visits for the details drawer.
type VisitStats struct {
	Total     int
	UniqueIPs int
	Last      time.Time
	Sources   []SourceCount
}

// NewVisitStats computes the summary from visits (any order).
func NewVisitStats(visits []store.Visit) VisitStats {
	st := VisitStats{Total: len(visits)}
	ips := map[string]struct{}{}
	counts := map[string]int{}
	for _, v := range visits {
		ips[v.IP] = struct{}{}
		counts[v.Source]++
		if v.At.After(st.Last) {
			st.Last = v.At
		}
	}
	st.UniqueIPs = len(ips)
	for src, n := range counts {
		st.Sources = append(st.Sources, SourceCount{Source: src, Count: n, Percent: n * 100 / max(st.Total, 1)})
	}
	sort.Slice(st.Sources, func(i, j int) bool {
		if st.Sources[i].Count != st.Sources[j].Count {
			return st.Sources[i].Count > st.Sources[j].Count
		}
		return st.Sources[i].Source < st.Sources[j].Source
	})
	return st
}

func sourceLabel(s string) string {
	if s == "" {
		return "direct"
	}
	return s
}

func isoTime(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// displayTime is the server-side fallback; app.js rewrites <time> elements to the viewer's locale.
func displayTime(t time.Time) string { return t.UTC().Format("Jan 2, 2006 15:04 UTC") }

func mapURL(l *store.Location) string {
	return fmt.Sprintf("https://www.openstreetmap.org/?mlat=%.5f&mlon=%.5f#map=8/%.5f/%.5f", l.Lat, l.Lng, l.Lat, l.Lng)
}

func coords(l *store.Location) string { return fmt.Sprintf("%.2f, %.2f", l.Lat, l.Lng) }

func barWidth(p int) string { return fmt.Sprintf("width: %d%%", max(p, 2)) }

// displayURL shortens a destination for the list: no scheme, no "www.", no trailing slash.
func displayURL(raw string) string {
	s := raw
	for _, p := range []string{"https://", "http://"} {
		if strings.HasPrefix(s, p) {
			s = s[len(p):]
			break
		}
	}
	s = strings.TrimPrefix(s, "www.")
	return strings.TrimSuffix(s, "/")
}
