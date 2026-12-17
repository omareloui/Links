# links

Personal URL shortener behind links.omareloui.com. It is a single Go binary: [templ](https://templ.guide) components, [htmx](https://htmx.org) for interactivity, and SQLite for storage. Static assets are embedded in the binary.

## Requirements

- Go 1.23+
- `templ` CLI v0.3.1020 (`go install github.com/a-h/templ/cmd/templ@v0.3.1020`)
- Only for CSS edits: Node (`make css` runs `npx sass`)

## Setup

```bash
cp .env.example .env   # fill in HASHED_KEY and JWT_SECRET
make dev               # http://localhost:3000 (live reload proxy on :7331)
```

`HASHED_KEY` is the bcrypt hash of the admin key. Hashes created by the old Node version still work.

## Commands

```bash
make generate   # templ generate
make build      # bin/links (static, CGO disabled)
make run        # build and run with .env
make test       # go test ./...
make css        # web/styles/*.scss -> web/static/css/app.css
docker build -t links .   # data volume at /data
```

## Migrating from MongoDB

```bash
mongoexport --uri "$DB_URI" --collection links --jsonArray -o links.json
DB_PATH=./data/links.db go run ./cmd/import-mongo links.json
```
