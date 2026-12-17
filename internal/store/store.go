// Package store persists links and their visits in SQLite.
package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

//go:embed migrations/*.sql
var migrations embed.FS

var (
	ErrNotFound  = errors.New("not found")
	ErrSlugTaken = errors.New("slug taken")
)

const timeLayout = "2006-01-02T15:04:05.000Z07:00"

type Location struct {
	Lat float64 `json:"lat"`
	Lng float64 `json:"lng"`
}

type Visit struct {
	IP       string    `json:"ip"`
	Source   string    `json:"source,omitempty"`
	Location *Location `json:"location,omitempty"`
	At       time.Time `json:"at"`
}

type Link struct {
	ID        int64     `json:"_id"`
	Slug      string    `json:"slug"`
	URL       string    `json:"url"`
	IsPrivate bool      `json:"isPrivate"`
	Clicks    int       `json:"clicks"`
	Visits    []Visit   `json:"visits,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type Store struct {
	db *sql.DB
}

// Open opens (creating if needed) the SQLite database at path and applies migrations.
func Open(ctx context.Context, path string) (*Store, error) {
	if path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, err
		}
	}
	dsn := "file:" + path + "?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_txlock=immediate"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	if path == ":memory:" {
		db.SetMaxOpenConns(1)
	}
	s := &Store{db: db}
	if err := s.migrate(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) migrate(ctx context.Context) error {
	var version int
	if err := s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	names, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		return err
	}
	sort.Strings(names)
	for i, name := range names {
		if i < version {
			continue
		}
		body, err := migrations.ReadFile(name)
		if err != nil {
			return err
		}
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, string(body)); err != nil {
			tx.Rollback()
			return fmt.Errorf("%s: %w", name, err)
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", i+1)); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// ListOptions controls List.
type ListOptions struct {
	IncludePrivate bool
	WithVisits     bool
	// Query filters by case-insensitive substring on slug or url.
	Query string
}

// List returns links newest first, each with its click count.
func (s *Store) List(ctx context.Context, opts ListOptions) ([]Link, error) {
	q := `SELECT l.id, l.slug, l.url, l.is_private, l.created_at, l.updated_at,
	             (SELECT COUNT(*) FROM visits v WHERE v.link_id = l.id)
	      FROM links l WHERE 1=1`
	var args []any
	if !opts.IncludePrivate {
		q += " AND l.is_private = 0"
	}
	if opts.Query != "" {
		like := "%" + escapeLike(strings.ToLower(opts.Query)) + "%"
		q += ` AND (lower(l.slug) LIKE ? ESCAPE '\' OR lower(l.url) LIKE ? ESCAPE '\')`
		args = append(args, like, like)
	}
	q += " ORDER BY l.created_at DESC, l.id DESC"

	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	links := []Link{}
	index := map[int64]int{}
	for rows.Next() {
		var l Link
		var created, updated string
		if err := rows.Scan(&l.ID, &l.Slug, &l.URL, &l.IsPrivate, &created, &updated, &l.Clicks); err != nil {
			return nil, err
		}
		l.CreatedAt, l.UpdatedAt = parseTime(created), parseTime(updated)
		index[l.ID] = len(links)
		links = append(links, l)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	if opts.WithVisits && len(links) > 0 {
		for i := range links {
			links[i].Visits = []Visit{}
		}
		vrows, err := s.db.QueryContext(ctx, `SELECT link_id, ip, source, lat, lng, at FROM visits ORDER BY at, id`)
		if err != nil {
			return nil, err
		}
		defer vrows.Close()
		for vrows.Next() {
			var (
				linkID   int64
				v        Visit
				source   sql.NullString
				lat, lng sql.NullFloat64
				at       string
			)
			if err := vrows.Scan(&linkID, &v.IP, &source, &lat, &lng, &at); err != nil {
				return nil, err
			}
			i, ok := index[linkID]
			if !ok {
				continue
			}
			v.Source = source.String
			if lat.Valid && lng.Valid {
				v.Location = &Location{Lat: lat.Float64, Lng: lng.Float64}
			}
			v.At = parseTime(at)
			links[i].Visits = append(links[i].Visits, v)
		}
		if err := vrows.Err(); err != nil {
			return nil, err
		}
	}
	return links, nil
}

// GetBySlug looks up a link by (lowercased) slug.
func (s *Store) GetBySlug(ctx context.Context, slug string) (Link, error) {
	var l Link
	var created, updated string
	err := s.db.QueryRowContext(ctx,
		`SELECT id, slug, url, is_private, created_at, updated_at FROM links WHERE slug = ?`,
		strings.ToLower(slug),
	).Scan(&l.ID, &l.Slug, &l.URL, &l.IsPrivate, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return Link{}, ErrNotFound
	}
	if err != nil {
		return Link{}, err
	}
	l.CreatedAt, l.UpdatedAt = parseTime(created), parseTime(updated)
	return l, nil
}

// Create inserts a new link. CreatedAt/UpdatedAt default to now when zero.
func (s *Store) Create(ctx context.Context, l Link) (Link, error) {
	now := time.Now().UTC()
	if l.CreatedAt.IsZero() {
		l.CreatedAt = now
	}
	if l.UpdatedAt.IsZero() {
		l.UpdatedAt = l.CreatedAt
	}
	l.Slug = strings.ToLower(l.Slug)
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO links (slug, url, is_private, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		l.Slug, l.URL, l.IsPrivate, formatTime(l.CreatedAt), formatTime(l.UpdatedAt),
	)
	if err != nil {
		var se *sqlite.Error
		if errors.As(err, &se) && se.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE {
			return Link{}, ErrSlugTaken
		}
		return Link{}, err
	}
	l.ID, err = res.LastInsertId()
	l.Visits = []Visit{}
	return l, err
}

// Delete removes a link and its visits.
func (s *Store) Delete(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM links WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// AddVisit records a visit for the link and bumps its updated_at.
func (s *Store) AddVisit(ctx context.Context, linkID int64, v Visit) error {
	if v.At.IsZero() {
		v.At = time.Now().UTC()
	}
	var source any
	if v.Source != "" {
		source = v.Source
	}
	var lat, lng any
	if v.Location != nil {
		lat, lng = v.Location.Lat, v.Location.Lng
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO visits (link_id, ip, source, lat, lng, at) VALUES (?, ?, ?, ?, ?, ?)`,
		linkID, v.IP, source, lat, lng, formatTime(v.At),
	); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE links SET updated_at = ? WHERE id = ?`, formatTime(time.Now().UTC()), linkID); err != nil {
		return err
	}
	return tx.Commit()
}

func escapeLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

func formatTime(t time.Time) string { return t.UTC().Format(timeLayout) }

func parseTime(s string) time.Time {
	t, _ := time.Parse(timeLayout, s)
	return t
}

// MarshalJSON keeps the GeoJSON shape the Mongo-backed API returned.
func (l Location) MarshalJSON() ([]byte, error) {
	return []byte(fmt.Sprintf(`{"type":"Point","coordinates":[%v,%v]}`, l.Lng, l.Lat)), nil
}

// SetUpdatedAt overrides a link's updated_at (used by the Mongo importer).
func (s *Store) SetUpdatedAt(ctx context.Context, id int64, t time.Time) error {
	if t.IsZero() {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `UPDATE links SET updated_at = ? WHERE id = ?`, formatTime(t), id)
	return err
}

// GetByID looks up a link by id.
func (s *Store) GetByID(ctx context.Context, id int64) (Link, error) {
	var l Link
	var created, updated string
	err := s.db.QueryRowContext(ctx,
		`SELECT id, slug, url, is_private, created_at, updated_at,
		        (SELECT COUNT(*) FROM visits v WHERE v.link_id = links.id)
		 FROM links WHERE id = ?`, id,
	).Scan(&l.ID, &l.Slug, &l.URL, &l.IsPrivate, &created, &updated, &l.Clicks)
	if errors.Is(err, sql.ErrNoRows) {
		return Link{}, ErrNotFound
	}
	if err != nil {
		return Link{}, err
	}
	l.CreatedAt, l.UpdatedAt = parseTime(created), parseTime(updated)
	return l, nil
}

// ListVisits returns a link's visits, newest first.
func (s *Store) ListVisits(ctx context.Context, linkID int64) ([]Visit, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT ip, source, lat, lng, at FROM visits WHERE link_id = ? ORDER BY at DESC, id DESC`, linkID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	visits := []Visit{}
	for rows.Next() {
		var (
			v        Visit
			source   sql.NullString
			lat, lng sql.NullFloat64
			at       string
		)
		if err := rows.Scan(&v.IP, &source, &lat, &lng, &at); err != nil {
			return nil, err
		}
		v.Source = source.String
		if lat.Valid && lng.Valid {
			v.Location = &Location{Lat: lat.Float64, Lng: lng.Float64}
		}
		v.At = parseTime(at)
		visits = append(visits, v)
	}
	return visits, rows.Err()
}

// DeleteMany removes the links with the given ids (and their visits) in one transaction,
// returning how many existed.
func (s *Store) DeleteMany(ctx context.Context, ids []int64) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var n int64
	for _, id := range ids {
		res, err := tx.ExecContext(ctx, `DELETE FROM links WHERE id = ?`, id)
		if err != nil {
			return 0, err
		}
		c, err := res.RowsAffected()
		if err != nil {
			return 0, err
		}
		n += c
	}
	return n, tx.Commit()
}
