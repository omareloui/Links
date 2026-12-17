// Command import-mongo loads links exported from the old MongoDB database into SQLite.
//
// Export with:
//
//	mongoexport --uri "$DB_URI" --collection links --jsonArray -o links.json
//
// Then:
//
//	DB_PATH=./data/links.db go run ./cmd/import-mongo links.json
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/omareloui/links/internal/store"
)

// mongoDate accepts the Extended JSON forms mongoexport emits for dates.
type mongoDate struct{ time.Time }

func (d *mongoDate) UnmarshalJSON(b []byte) error {
	var wrapped struct {
		Date json.RawMessage `json:"$date"`
	}
	if err := json.Unmarshal(b, &wrapped); err != nil || wrapped.Date == nil {
		wrapped.Date = b // plain ISO string
	}
	var s string
	if err := json.Unmarshal(wrapped.Date, &s); err == nil {
		t, err := time.Parse(time.RFC3339Nano, s)
		d.Time = t
		return err
	}
	var long struct {
		N string `json:"$numberLong"`
	}
	if err := json.Unmarshal(wrapped.Date, &long); err == nil && long.N != "" {
		ms, err := strconv.ParseInt(long.N, 10, 64)
		d.Time = time.UnixMilli(ms).UTC()
		return err
	}
	var ms int64
	if err := json.Unmarshal(wrapped.Date, &ms); err != nil {
		return fmt.Errorf("unrecognized date %s", b)
	}
	d.Time = time.UnixMilli(ms).UTC()
	return nil
}

type mongoLink struct {
	Slug      string    `json:"slug"`
	URL       string    `json:"url"`
	IsPrivate bool      `json:"isPrivate"`
	CreatedAt mongoDate `json:"createdAt"`
	UpdatedAt mongoDate `json:"updatedAt"`
	Visits    []struct {
		IP       string `json:"ip"`
		Source   string `json:"source"`
		Location *struct {
			Coordinates []float64 `json:"coordinates"`
		} `json:"location"`
		At mongoDate `json:"at"`
	} `json:"visits"`
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) != 2 {
		return fmt.Errorf("usage: import-mongo <links.json>")
	}
	raw, err := os.ReadFile(os.Args[1])
	if err != nil {
		return err
	}
	var docs []mongoLink
	if err := json.Unmarshal(raw, &docs); err != nil {
		return fmt.Errorf("parse %s (export with --jsonArray): %w", os.Args[1], err)
	}

	dbPath := os.Getenv("DB_PATH")
	if dbPath == "" {
		dbPath = "./data/links.db"
	}
	ctx := context.Background()
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		return err
	}
	defer st.Close()

	var links, visits, skipped int
	for _, d := range docs {
		l, err := st.Create(ctx, store.Link{
			Slug: d.Slug, URL: d.URL, IsPrivate: d.IsPrivate,
			CreatedAt: d.CreatedAt.Time, UpdatedAt: d.UpdatedAt.Time,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "skip %q: %v\n", d.Slug, err)
			skipped++
			continue
		}
		links++
		for _, v := range d.Visits {
			visit := store.Visit{IP: v.IP, Source: v.Source, At: v.At.Time}
			if v.Location != nil && len(v.Location.Coordinates) == 2 {
				visit.Location = &store.Location{Lng: v.Location.Coordinates[0], Lat: v.Location.Coordinates[1]}
			}
			if err := st.AddVisit(ctx, l.ID, visit); err != nil {
				return fmt.Errorf("visit for %q: %w", d.Slug, err)
			}
			visits++
		}
		// AddVisit bumps updated_at; restore the original value.
		if err := st.SetUpdatedAt(ctx, l.ID, d.UpdatedAt.Time); err != nil {
			return err
		}
	}
	fmt.Printf("imported %d links, %d visits (%d skipped) into %s\n", links, visits, skipped, dbPath)
	return nil
}
