package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cryol/cryol-asset-management/apps/server/internal/auth"
	"github.com/cryol/cryol-asset-management/apps/server/internal/database"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestOrganizationIsolation(t *testing.T) {
	url := os.Getenv("CRYOL_TENANCY_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("requires a disposable database owned by a NOSUPERUSER role")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	a, err := database.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if err := database.Migrate(ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := database.ValidateRuntimeRole(ctx, a); err != nil {
		t.Fatal(err)
	}
	var organizationA, organizationB string
	if err := a.QueryRow(ctx, "SELECT id::text FROM organization").Scan(&organizationA); err != nil {
		t.Fatal(err)
	}
	if err := a.QueryRow(ctx, "SELECT gen_random_uuid()::text").Scan(&organizationB); err != nil {
		t.Fatal(err)
	}
	b, err := database.OpenOrganization(ctx, url, organizationB)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if _, err := b.Exec(ctx, "INSERT INTO organization(id,slug,name) VALUES($1,'second','Second company')", organizationB); err != nil {
		t.Fatal(err)
	}
	var defaultOptions int
	if err := b.QueryRow(ctx, "SELECT count(*) FROM classification_option WHERE category_code='type'").Scan(&defaultOptions); err != nil || defaultOptions != 12 {
		t.Fatalf("new organization classification defaults: %d, %v", defaultOptions, err)
	}
	for _, p := range []*pgxpool.Pool{a, b} {
		if err := auth.Bootstrap(ctx, p, "same-admin", []byte("temporary integration passphrase")); err != nil {
			t.Fatal(err)
		}
		if _, err := p.Exec(ctx, "INSERT INTO organization_profile(name) VALUES('Private company')"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := b.Exec(ctx, "INSERT INTO agent_policy DEFAULT VALUES"); err != nil {
		t.Fatal(err)
	}
	tokenA, err := auth.Login(ctx, a, "same-admin", "temporary integration passphrase", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := auth.Current(ctx, b, tokenA); !errors.Is(err, auth.ErrCredentials) {
		t.Fatalf("foreign session accepted: %v", err)
	}
	var userA, assetA, employeeA string
	if err := a.QueryRow(ctx, "SELECT id::text FROM app_user").Scan(&userA); err != nil {
		t.Fatal(err)
	}
	if err := a.QueryRow(ctx, "INSERT INTO asset(asset_number,name) VALUES('IT-1','Secret A') RETURNING id::text").Scan(&assetA); err != nil {
		t.Fatal(err)
	}
	if err := a.QueryRow(ctx, "INSERT INTO employee(employee_number,name) VALUES('E1','Private employee') RETURNING id::text").Scan(&employeeA); err != nil {
		t.Fatal(err)
	}
	var assetB string
	if err := b.QueryRow(ctx, "INSERT INTO asset(asset_number,name) VALUES('IT-1','Secret B') RETURNING id::text").Scan(&assetB); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Exec(ctx, "INSERT INTO asset_assignment(asset_id,employee_id) VALUES($1,$2)", assetB, employeeA); err == nil {
		t.Fatal("cross-organization foreign key accepted")
	}
	if _, err := b.Exec(ctx, "INSERT INTO audit_log(actor_id,event) VALUES($1,'foreign actor')", userA); err == nil {
		t.Fatal("cross-organization actor accepted")
	}
	if _, err := a.Exec(ctx, "INSERT INTO employee(organization_id,employee_number,name) VALUES($1,'E2','foreign write')", organizationB); err == nil {
		t.Fatal("explicit foreign organization insert accepted")
	}
	tag, err := b.Exec(ctx, "UPDATE asset SET name='stolen' WHERE id=$1", assetA)
	if err != nil || tag.RowsAffected() != 0 {
		t.Fatalf("foreign update: %v %v", tag, err)
	}
	// Database policies fail closed when the organization setting is absent.
	rawConfig, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := pgxpool.NewWithConfig(ctx, rawConfig)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var count int
	if err := raw.QueryRow(ctx, "SELECT count(*) FROM asset").Scan(&count); err != nil || count != 0 {
		t.Fatalf("unscoped read returned %d rows: %v", count, err)
	}
	if _, err := raw.Exec(ctx, "INSERT INTO asset(asset_number,name) VALUES('UNSCOPED','blocked')"); err == nil {
		t.Fatal("unscoped write accepted")
	}
	// A reused agent installation ID is valid in each organization, never shared.
	for _, p := range []*pgxpool.Pool{a, b} {
		var device string
		if err := p.QueryRow(ctx, "INSERT INTO inventory_device DEFAULT VALUES RETURNING id::text").Scan(&device); err != nil {
			t.Fatal(err)
		}
		_, digest := agentSecret()
		if _, err := p.Exec(ctx, "INSERT INTO endpoint_agent(id,device_id,token_digest) VALUES('00000000-0000-0000-0000-000000000123',$1,$2)", device, digest[:]); err != nil {
			t.Fatal(err)
		}
	}
	// Rolled-back work and concurrent use cannot move a connection to another organization.
	tx, err := a.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "INSERT INTO asset(asset_number,name) VALUES('ROLLBACK','transient')"); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	failures := make(chan error, 80)
	for i := 0; i < 80; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			pool, want := a, organizationA
			if i%2 == 1 {
				pool, want = b, organizationB
			}
			var got string
			if err := pool.QueryRow(ctx, "SELECT organization_id::text FROM asset").Scan(&got); err != nil {
				failures <- err
			} else if got != want {
				failures <- errors.New("connection crossed organization boundary")
			}
		}(i)
	}
	wg.Wait()
	close(failures)
	for err := range failures {
		t.Error(err)
	}
	configPath := filepath.Join(t.TempDir(), "organizations.json")
	encoded, _ := json.Marshal([]OrganizationOption{{ID: organizationB, Slug: "second", Name: "Second"}})
	if err := os.WriteFile(configPath, encoded, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CRYOL_ORGANIZATIONS_FILE", configPath)
	handler, closeAll, err := OrganizationRouter(ctx, url, a, func(pool *pgxpool.Pool, slug string, settings *OIDCSettings) http.Handler {
		return Handler(slog.New(slog.NewTextHandler(io.Discard, nil)), func(context.Context) error { return nil }, "test", "", func(r chi.Router) { MountIdentity(r, pool); MountAssets(r, pool); MountAgents(r, pool) })
	})
	if err != nil {
		t.Fatal(err)
	}
	defer closeAll()
	call := func(method, path, slug, payload string, cookie *http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "https://cryol.test"+path, strings.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Cryol-Organization", slug)
		if cookie != nil {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w
	}
	if w := call("GET", "/api/v1/assets", "second", "", &http.Cookie{Name: "cryol_session_second", Value: tokenA}); w.Code != 401 {
		t.Fatalf("foreign cookie accepted: %d %s", w.Code, w.Body)
	}
	if w := call("GET", "/api/v1/assets", "unknown", "", nil); w.Code != 404 {
		t.Fatalf("unknown organization fell back: %d", w.Code)
	}
	login := call("POST", "/api/v1/auth/login", "second", `{"username":"same-admin","password":"temporary integration passphrase"}`, nil)
	if login.Code != 200 || len(login.Result().Cookies()) != 1 || login.Result().Cookies()[0].Name != "cryol_session_second" {
		t.Fatalf("tenant login: %d %s", login.Code, login.Body)
	}
	w := call("GET", "/api/v1/assets", "second", "", login.Result().Cookies()[0])
	if w.Code != 200 || strings.Contains(w.Body.String(), "Secret A") || !strings.Contains(w.Body.String(), "Secret B") {
		t.Fatalf("tenant API leaked: %d %s", w.Code, w.Body)
	}
	secret, digest := agentSecret()
	if _, err := a.Exec(ctx, "INSERT INTO agent_enrollment(token_digest,created_by,expires_at) VALUES($1,$2,now()+interval '1 hour')", digest[:], userA); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "https://cryol.test/api/agent/v1/enroll", strings.NewReader(`{"installationId":"00000000-0000-0000-0000-000000000456"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Cryol-Organization", "second")
	req.Header.Set("Authorization", "Bearer "+secret)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != 401 {
		t.Fatalf("foreign agent enrollment token accepted: %d %s", w.Code, w.Body)
	}
	testOrganizationOIDC(t, a, b)
	t.Run("cache", func(t *testing.T) { testOrganizationCache(t, a, b) })
	testMaintenanceOperations(t, a, b)
	// Every private table has FORCE RLS and an explicit organization policy.
	rows, err := a.Query(ctx, "SELECT c.relname FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relkind='r' AND EXISTS(SELECT 1 FROM pg_attribute WHERE attrelid=c.oid AND attname='organization_id') AND (NOT c.relrowsecurity OR NOT c.relforcerowsecurity OR NOT EXISTS(SELECT 1 FROM pg_policy WHERE polrelid=c.oid))")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		_ = rows.Scan(&name)
		t.Errorf("unprotected tenant table %s", name)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}
