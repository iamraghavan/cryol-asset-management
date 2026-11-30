package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/cryol/cryol-asset-management/apps/server/internal/auth"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func testOrganizationCache(t *testing.T, a, b *pgxpool.Pool) {
	t.Helper()
	address := os.Getenv("CRYOL_CACHE_TEST_REDIS_URL")
	if address == "" {
		t.Skip("requires disposable Redis")
	}
	ctx := context.Background()
	cache, err := NewResponseCache(ctx, address, a)
	if err != nil {
		t.Fatal(err)
	}
	defer cache.Close()
	if err := cache.client.Ping(ctx).Err(); err != nil {
		t.Fatal(err)
	}
	tokens := map[string]string{}
	handlers := map[string]http.Handler{}
	for slug, pool := range map[string]*pgxpool.Pool{"default": a, "second": b} {
		token, err := auth.Login(ctx, pool, "same-admin", "temporary integration passphrase", "")
		if err != nil {
			t.Fatal(err)
		}
		tokens[slug] = token
		router := chi.NewRouter()
		router.Use(cache.Middleware(pool))
		MountAssets(router, pool)
		handlers[slug] = router
	}
	call := func(slug, method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "https://cryol.test"+path, nil)
		if body != "" {
			t.Fatal("unexpected test payload")
		}
		req = req.WithContext(context.WithValue(req.Context(), organizationContextKey{}, slug))
		req.AddCookie(&http.Cookie{Name: cookieName(req), Value: tokens[slug]})
		w := httptest.NewRecorder()
		handlers[slug].ServeHTTP(w, req)
		return w
	}
	total := func(slug string, want int) {
		w := call(slug, "GET", "/api/v1/dashboard/summary", "")
		if w.Code != 200 {
			t.Fatalf("cache request %s: %d %s", slug, w.Code, w.Body)
		}
		var result struct {
			TotalAssets int `json:"totalAssets"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || result.TotalAssets != want {
			t.Fatalf("cache boundary %s: want %d got %s (%v)", slug, want, w.Body, err)
		}
	}
	// Warm A's cache, change its database without invalidation, then verify both tenants.
	total("default", 1)
	if _, err := a.Exec(ctx, "INSERT INTO asset(asset_number,name) VALUES('CACHE-2','Only A')"); err != nil {
		t.Fatal(err)
	}
	total("default", 1)
	total("second", 1)
	// Normal successful mutations bump only the selected organization's revision.
	for slug, pool := range map[string]*pgxpool.Pool{"default": a, "second": b} {
		router := chi.NewRouter()
		router.Use(cache.Middleware(pool))
		MountAssets(router, pool)
		router.Post("/mutation", func(w http.ResponseWriter, r *http.Request) { reply(w, 200, map[string]string{"status": "saved"}) })
		handlers[slug] = router
	}
	call("default", "POST", "/mutation", "")
	total("default", 2)
	total("second", 1)
	// An already-cached response never bypasses a disabled account check.
	if _, err := a.Exec(ctx, "UPDATE app_user SET active=false WHERE username='same-admin'"); err != nil {
		t.Fatal(err)
	}
	if w := call("default", "GET", "/api/v1/dashboard/summary", ""); w.Code != 401 {
		t.Fatalf("cache bypassed revocation: %d", w.Code)
	}
	if _, err := a.Exec(ctx, "UPDATE app_user SET active=true WHERE username='same-admin'"); err != nil {
		t.Fatal(err)
	}
	// Core inventory remains available when optional Redis is unavailable.
	cache.Close()
	total("default", 2)
}
