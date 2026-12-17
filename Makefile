SASS ?= npx --yes sass@1.83.0

.PHONY: generate css build run dev test vet hashkey

generate:
	templ generate

# Recompile web/styles -> web/static/css/app.css (output is committed; only needed after SCSS edits).
css:
	$(SASS) --no-source-map --style=compressed web/styles/app.scss web/static/css/app.css

build: generate
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/links ./cmd/links

run: build
	set -a; [ -f .env ] && . ./.env; set +a; ./bin/links

# Regenerates templates on change and restarts the server; browser reloads via templ's proxy on :7331.
dev:
	set -a; [ -f .env ] && . ./.env; set +a; \
	templ generate --watch --proxy="http://localhost:$${PORT:-3000}" --cmd="go run ./cmd/links"

test:
	go test ./...

vet:
	go vet ./...

# Prints the bcrypt hash of an admin key for HASHED_KEY.
hashkey:
	@go run ./cmd/hashkey
