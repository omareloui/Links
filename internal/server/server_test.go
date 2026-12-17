package server

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/omareloui/links/internal/auth"
	"github.com/omareloui/links/internal/config"
	"github.com/omareloui/links/internal/geo"
	"github.com/omareloui/links/internal/store"
)

const testKey = "test-key"

// Visit data that must never reach a signed-out visitor.
const (
	secretIP     = "203.0.113.77"
	secretSource = "secret-newsletter"
	privateSlug  = "private-link"
)

type fixture struct {
	srv    *httptest.Server
	cookie *http.Cookie
	pubID  int64
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	ctx := context.Background()

	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })

	pub, err := st.Create(ctx, store.Link{Slug: "public-link", URL: "https://example.com/public"})
	if err != nil {
		t.Fatal(err)
	}
	priv, err := st.Create(ctx, store.Link{Slug: privateSlug, URL: "https://example.com/private", IsPrivate: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{pub.ID, priv.ID} {
		if err := st.AddVisit(ctx, id, store.Visit{IP: secretIP, Source: secretSource, Location: &store.Location{Lat: 1, Lng: 2}}); err != nil {
			t.Fatal(err)
		}
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(testKey), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		Env:             "development",
		HashedKey:       string(hash),
		JWTSecret:       []byte("test." + string(hash)),
		JWTExpiresIn:    time.Hour,
		JWTExpiresInRaw: "1h",
	}

	// Geolocation never leaves the test.
	geoSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"ip":"198.51.100.1","latitude":10,"longitude":20}`))
	}))
	t.Cleanup(geoSrv.Close)
	g := &geo.Client{BaseURL: geoSrv.URL, HTTP: geoSrv.Client()}

	s := New(cfg, st, auth.New(cfg), g, slog.New(slog.NewTextHandler(io.Discard, nil)))
	s.Commit = "test-sha"
	h, err := s.Handler()
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(func() {
		srv.Close()
		s.Wait(context.Background())
	})

	f := &fixture{srv: srv, pubID: pub.ID}

	res, err := http.PostForm(srv.URL+"/auth/sign", url.Values{"key": {testKey}})
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	for _, c := range res.Cookies() {
		if c.Name == config.AccessTokenName {
			f.cookie = c
		}
	}
	if f.cookie == nil {
		t.Fatal("sign in set no cookie")
	}
	return f
}

func (f *fixture) do(t *testing.T, method, path string, authed bool, body io.Reader, headers ...string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(method, f.srv.URL+path, body)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if authed {
		req.AddCookie(f.cookie)
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res, string(b)
}

func assertNoSecrets(t *testing.T, where, body string) {
	t.Helper()
	for _, secret := range []string{secretIP, secretSource, privateSlug, "link__counter", "data-details", "data-id=", "drawer", "/visits"} {
		if strings.Contains(body, secret) {
			t.Errorf("%s: signed-out response contains %q", where, secret)
		}
	}
}

func TestSignedOutSeesNoVisitData(t *testing.T) {
	f := newFixture(t)
	visitsPath := "/links/" + itoa(f.pubID) + "/visits"

	t.Run("visits drawer is refused", func(t *testing.T) {
		res, body := f.do(t, "GET", visitsPath, false, nil)
		if res.StatusCode != http.StatusUnauthorized {
			t.Fatalf("status %d, want 401", res.StatusCode)
		}
		if strings.Contains(body, secretIP) {
			t.Fatal("401 body leaks visit data")
		}
	})

	t.Run("index page", func(t *testing.T) {
		res, body := f.do(t, "GET", "/", false, nil)
		if res.StatusCode != http.StatusOK || !strings.Contains(body, "public-link") {
			t.Fatalf("status %d, public link missing", res.StatusCode)
		}
		assertNoSecrets(t, "GET /", body)
	})

	t.Run("search fragment", func(t *testing.T) {
		_, body := f.do(t, "GET", "/links?q=link", false, nil)
		if !strings.Contains(body, "public-link") {
			t.Fatal("public link missing")
		}
		assertNoSecrets(t, "GET /links", body)
	})

	t.Run("JSON list has only public slug and url", func(t *testing.T) {
		_, body := f.do(t, "GET", "/api/links", false, nil)
		var got []map[string]any
		if err := json.Unmarshal([]byte(body), &got); err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || got[0]["slug"] != "public-link" || len(got[0]) != 2 {
			t.Fatalf("got %v", got)
		}
	})

	t.Run("forged cookie is ignored", func(t *testing.T) {
		req, _ := http.NewRequest("GET", f.srv.URL+visitsPath, nil)
		req.AddCookie(&http.Cookie{Name: config.AccessTokenName, Value: "not-a-real-jwt"})
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusUnauthorized {
			t.Fatalf("status %d, want 401", res.StatusCode)
		}
	})

	t.Run("writes are refused", func(t *testing.T) {
		for _, c := range []struct{ method, path, body string }{
			{"POST", "/links", "url=https://x.dev"},
			{"POST", "/links/delete", "id=" + itoa(f.pubID)},
			{"POST", "/api/links", `{"url":"https://x.dev"}`},
			{"DELETE", "/api/links/" + itoa(f.pubID), ""},
			{"GET", "/api/auth/refresh-token", ""},
		} {
			res, _ := f.do(t, c.method, c.path, false, strings.NewReader(c.body))
			if res.StatusCode != http.StatusUnauthorized {
				t.Errorf("%s %s: status %d, want 401", c.method, c.path, res.StatusCode)
			}
		}
	})
}

func TestSignedInSeesVisitData(t *testing.T) {
	f := newFixture(t)

	_, page := f.do(t, "GET", "/", true, nil)
	for _, want := range []string{privateSlug, "data-details", `id="drawer"`, "/links/" + itoa(f.pubID) + "/visits"} {
		if !strings.Contains(page, want) {
			t.Errorf("signed-in page missing %q", want)
		}
	}

	res, body := f.do(t, "GET", "/links/"+itoa(f.pubID)+"/visits", true, nil)
	if res.StatusCode != http.StatusOK || !strings.Contains(body, secretIP) || !strings.Contains(body, secretSource) {
		t.Fatalf("status %d, visit data missing", res.StatusCode)
	}

	res, _ = f.do(t, "GET", "/links/999999/visits", true, nil)
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown link: status %d, want 404", res.StatusCode)
	}
}

func TestDynamicResponsesAreNotCached(t *testing.T) {
	f := newFixture(t)
	for _, path := range []string{"/", "/links", "/api/links", "/links/" + itoa(f.pubID) + "/visits", "/api/auth/is-authed"} {
		for _, authed := range []bool{false, true} {
			res, _ := f.do(t, "GET", path, authed, nil)
			if cc := res.Header.Get("Cache-Control"); cc != "no-store" {
				t.Errorf("GET %s (authed=%v): Cache-Control %q, want no-store", path, authed, cc)
			}
		}
	}
	res, _ := f.do(t, "GET", "/static/css/app.css", false, nil)
	if cc := res.Header.Get("Cache-Control"); cc == "no-store" {
		t.Errorf("static asset should stay cacheable, got %q", cc)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func TestCrossSiteWritesAreBlocked(t *testing.T) {
	f := newFixture(t)
	created := func(slug string) bool {
		_, body := f.do(t, "GET", "/api/links", true, nil)
		return strings.Contains(body, `"slug":"`+slug+`"`)
	}

	// A signed-in browser tricked by another site into posting.
	for _, c := range []struct {
		name    string
		headers []string
	}{
		{"Sec-Fetch-Site cross-site", []string{"Sec-Fetch-Site", "cross-site"}},
		{"Sec-Fetch-Site same-site", []string{"Sec-Fetch-Site", "same-site"}},
		{"foreign Origin (older browsers)", []string{"Origin", "https://evil.example"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			slug := "csrf-" + strings.ReplaceAll(strings.ToLower(c.headers[1]), ".", "-")
			slug = strings.NewReplacer(":", "", "/", "").Replace(slug)
			res, body := f.do(t, "POST", "/links", true, strings.NewReader("url=https://evil.example&slug="+slug), c.headers...)
			if res.StatusCode != http.StatusForbidden {
				t.Fatalf("create: status %d, want 403", res.StatusCode)
			}
			if created(slug) {
				t.Fatal("link was created")
			}
			if !strings.Contains(body, "Cross-site request blocked.") {
				t.Errorf("unexpected body %q", body)
			}

			res, _ = f.do(t, "POST", "/links/delete", true, strings.NewReader("id="+itoa(f.pubID)), c.headers...)
			if res.StatusCode != http.StatusForbidden {
				t.Fatalf("delete: status %d, want 403", res.StatusCode)
			}
			if !created("public-link") {
				t.Fatal("link was deleted")
			}

			res, body = f.do(t, "DELETE", "/api/links/"+itoa(f.pubID), true, nil, c.headers...)
			if res.StatusCode != http.StatusForbidden || !strings.Contains(body, `"statusCode":403`) {
				t.Fatalf("api delete: status %d body %q, want JSON 403", res.StatusCode, body)
			}

			res, _ = f.do(t, "POST", "/auth/sign", false, strings.NewReader("key="+testKey), c.headers...)
			if res.StatusCode != http.StatusForbidden {
				t.Fatalf("sign in: status %d, want 403", res.StatusCode)
			}
		})
	}

	t.Run("same-origin browser request passes", func(t *testing.T) {
		res, _ := f.do(t, "POST", "/links", true, strings.NewReader("url=https://ok.example&slug=same-origin"),
			"Sec-Fetch-Site", "same-origin", "Origin", f.srv.URL)
		if res.StatusCode != http.StatusOK || !created("same-origin") {
			t.Fatalf("status %d, link created %v", res.StatusCode, created("same-origin"))
		}
	})

	t.Run("non-browser client passes", func(t *testing.T) {
		res, _ := f.do(t, "POST", "/links", true, strings.NewReader("url=https://ok.example&slug=no-headers"))
		if res.StatusCode != http.StatusOK || !created("no-headers") {
			t.Fatalf("status %d", res.StatusCode)
		}
	})

	t.Run("cross-site reads and redirects still work", func(t *testing.T) {
		res, _ := f.do(t, "GET", "/public-link", false, nil, "Sec-Fetch-Site", "cross-site")
		if res.StatusCode != http.StatusFound {
			t.Fatalf("redirect: status %d, want 302", res.StatusCode)
		}
	})
}

func TestHealthServesTheCommit(t *testing.T) {
	f := newFixture(t)
	res, body := f.do(t, "GET", "/health", false, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status %d", res.StatusCode)
	}
	var h struct{ Status, Commit string }
	if err := json.Unmarshal([]byte(body), &h); err != nil || h.Status != "ok" || h.Commit != "test-sha" {
		t.Fatalf("body %q (err %v)", body, err)
	}
}

func TestReservedSlugsAreRefused(t *testing.T) {
	f := newFixture(t)
	for _, slug := range []string{"health", "links", "Static", "api"} {
		res, body := f.do(t, "POST", "/api/links", true, strings.NewReader(`{"url":"https://x.dev","slug":"`+slug+`"}`))
		if res.StatusCode != http.StatusConflict {
			t.Errorf("slug %q: status %d, body %s", slug, res.StatusCode, body)
		}
	}
}
