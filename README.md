# links

Personal URL shortener behind links.omareloui.com. It is a single Go binary: [templ](https://templ.guide) components, [htmx](https://htmx.org) for interactivity, and SQLite for storage. Static assets are embedded in the binary.

## Requirements

- Go 1.23+
- `templ` CLI v0.3.1020 (`go install github.com/a-h/templ/cmd/templ@v0.3.1020`)
- Only for CSS edits: Node (`make css` runs `npx sass`)

## Setup

```bash
cp .env.example .env
make hashkey              # prompts for the admin key; put the output in HASHED_KEY
openssl rand -hex 32      # put the output in JWT_SECRET
make dev                  # http://localhost:3000 (live reload proxy on :7331)
```

The database is created and migrated on first start at `DB_PATH`.

## Commands

```bash
make generate   # templ generate
make build      # bin/links (static, CGO disabled)
make run        # build and run with .env
make test       # go test ./...
make css        # web/styles/*.scss -> web/static/css/app.css
make hashkey    # bcrypt hash of an admin key, for HASHED_KEY
docker build -t links .   # data volume at /data
```

## Deployment

Runs on the shared pantheon AWS host at `links.omareloui.com` and `l.omareloui.com`; pushing to `main` deploys. See [aws/README.md](aws/README.md).
