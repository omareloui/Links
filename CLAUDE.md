# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Overview

Personal URL shortener (links.omareloui.com, short domain l.omareloui.com). Single Go binary: stdlib `net/http`, templ components + htmx, SQLite (`modernc.org/sqlite`, no cgo). Single admin user, no user accounts. Also serves a small JSON API under `/api/*`.

## Commands

```bash
make dev        # templ watch + go run, server on :3000 (PORT), live-reload proxy on :7331
make generate   # templ generate (run after editing *.templ; *_templ.go files are committed)
make build      # bin/links
make test       # go test ./...
make css        # recompile web/styles → web/static/css/app.css (committed output; needs npx)
make hashkey    # bcrypt hash of an admin key for HASHED_KEY (cmd/hashkey; prompts, or reads stdin)
```

The templ CLI and the `github.com/a-h/templ` module version must match (pinned to v0.3.1020). A mismatch causes `undefined: templ.…` build errors.

## Environment

`internal/config` validates env at startup and exits if anything is missing: `HASHED_KEY` (bcrypt hash of the admin key), `JWT_SECRET`, `DB_PATH` (default `./data/links.db`), `TOKEN_EXPIRES_IN` (ms-style, e.g. `5d`, parsed by `internal/duration`), `PORT`/`ADDR`, `APP_ENV` (`production|development`), `TRUSTED_ORIGINS` (optional; see below). The JWT secret is `JWT_SECRET + "." + HASHED_KEY`.

## Architecture

- `cmd/links`: wiring and graceful shutdown. Asset cache-busting version = hash of embedded static files.
- `internal/server`: all routes live in `server.go#Handler`. Middleware: `noStore` (every non-static response is `Cache-Control: no-store`, `Vary: Cookie`, since output depends on the auth cookie) and Go's `http.CrossOriginProtection` (state-changing requests a browser marks as cross-site via `Sec-Fetch-Site`/`Origin` get 403; requests without those headers, like curl or API clients, pass; `TRUSTED_ORIGINS` is for proxies that rewrite `Host`). Never change state on GET. `server_test.go` checks that signed-out requests get no visit data, private links or ids, and that cross-site writes are blocked.
  - `api.go` holds the JSON API. Errors look like `{statusCode, statusMessage, message}` (the old h3 shape).
  - `ui.go` holds the htmx handlers. They return HTML fragments. Validation errors re-render the form with a message and status 200. Other errors return plain text plus a status, and `app.js` shows them as a toast.
  - `links.go` has the shared logic: `createLink` (nanoid(5) for an empty slug, then `slug.Create`, then validation, with a unique violation mapped to 409) and `visit`. `visit` records the hit in a background goroutine with an ipapi.co lookup, and `Server.Wait` drains these goroutines on shutdown.
  - `GET /{slug}` redirects on the server with a 302. Unknown slugs render `NotFoundPage`.
- `internal/store`: SQLite tables `links` and `visits` (visits cascade on delete). `clicks` is computed with `COUNT(visits)`. Migrations are embedded `migrations/NNNN_*.sql` files tracked by `PRAGMA user_version`, so add a new file rather than editing old ones. Slugs are stored lowercase.
- `internal/auth`: bcrypt key check, HS256 JWT in the httpOnly `access_token` cookie (the bare token). Use `auth.IsAuthed(ctx)`, or `requireAuth(r)` in handlers.
- `internal/slug`: port of the old TS slug helper. `charmap.go` is generated from the old language maps, and tests pin the outputs of the TS version.
- `web/templates/*.templ`: UI, dark only, terminal-flavored (JetBrains Mono, no gradients, one solid `--accent` purple; toasts are a manual `popover` re-raised by `raiseToasts()` so they show above open dialogs). Rows are `.row[data-list-row]`; clicking a row outside its controls follows its `[data-open]` slug anchor (also what `Enter`/`o` use). The search box (`#search`, name `q`) is included via `hx-include` in create requests so the refreshed `#links` list keeps the active filter. Deleting is client-side first (`deletes` in `app.js`, like tyche's): rows hide immediately, an undo toast counts down 5s (`u` or Undo takes them back), then one `POST /links/delete` (repeated `id`) sends the batch; pending deletes are flushed with `keepalive` on `pagehide`, and hidden rows are re-hidden after any htmx swap. A successful create returns a fresh form, an OOB `#links` swap, and the `HX-Trigger: link-created` event.
- `web/static/js/app.js`: modals (native `<dialog>`), vim-like keyboard navigation over `[data-list-row]` rows (`j/k`, `h/l`, `gg/G`, `H/M/L`, counts, `yy`, `dd`, `u`, `i`, Ctrl scrolling; `?` lists them, the list lives in `shortcutGroups` in `index.templ`; ignored while typing or when a dialog is open), clipboard and toasts, htmx error toasts. A fixed status line (`#status`, hidden on touch/narrow screens) shows the mode (normal/search/insert), the focused link and its position, and pending counts/sequences; `renderStatus()` also fills the result count in the search bar. `theme.js` only swaps the favicon by system scheme.
- `web/styles`: SCSS source. `variables.scss` holds the dark tokens, `components.scss` all component styles.

## Deployment

Shared pantheon ECS host (repo `omareloui/pantheon`; its Caddy routes both domains to `127.0.0.1:3000`). `aws/infra/` holds the task definition and `up.sh`; `.github/workflows/deploy.yml` deploys `main` and waits for `GET /health` (`{"status","commit"}`, commit from `-ldflags -X main.commit`) to serve the new commit. Data at `/srv/pantheon/links/data`, image runs as uid 1001. Secrets in SSM `/links/*`. Slugs that collide with routes are refused (`reservedSlugs` in `links.go`). Details: `aws/README.md`.
