CREATE TABLE links (
  id         INTEGER PRIMARY KEY,
  slug       TEXT    NOT NULL UNIQUE,
  url        TEXT    NOT NULL,
  is_private INTEGER NOT NULL DEFAULT 0,
  created_at TEXT    NOT NULL,
  updated_at TEXT    NOT NULL
);

CREATE INDEX links_created_at ON links (created_at);

CREATE TABLE visits (
  id      INTEGER PRIMARY KEY,
  link_id INTEGER NOT NULL REFERENCES links (id) ON DELETE CASCADE,
  ip      TEXT    NOT NULL,
  source  TEXT,
  lat     REAL,
  lng     REAL,
  at      TEXT    NOT NULL
);

CREATE INDEX visits_link_id ON visits (link_id);
