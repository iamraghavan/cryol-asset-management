package auth

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/cryol/cryol-asset-management/apps/server/internal/database"
)

func TestOIDCAccountMapping(t *testing.T) {
	url := os.Getenv("CRYOL_OIDC_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("requires a disposable empty CRYOL_OIDC_TEST_DATABASE_URL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := database.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := database.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if err := Bootstrap(ctx, pool, "admin", []byte("disposable test administrator password")); err != nil {
		t.Fatal(err)
	}
	issuer := "https://keycloak.test/realms/cryol"
	if _, err := LoginOIDC(ctx, pool, issuer, "admin", ""); !errors.Is(err, ErrCredentials) {
		t.Fatal("unlinked subject accepted", err)
	}
	if err := LinkOIDC(ctx, pool, "admin", issuer, "subject-1"); err != nil {
		t.Fatal(err)
	}
	if err := LinkOIDC(ctx, pool, "admin", issuer, "subject-2"); err == nil {
		t.Fatal("existing identity silently replaced")
	}
	if _, err := LoginOIDC(ctx, pool, "https://other.test", "subject-1", ""); !errors.Is(err, ErrCredentials) {
		t.Fatal("wrong issuer accepted", err)
	}
	first, err := LoginOIDC(ctx, pool, issuer, "subject-1", "")
	if err != nil {
		t.Fatal(err)
	}
	user, err := Current(ctx, pool, first)
	if err != nil || user.Username != "admin" || !user.Can("settings.manage") {
		t.Fatal("linked permissions unavailable", err)
	}
	second, err := LoginOIDC(ctx, pool, issuer, "subject-1", first)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Current(ctx, pool, first); !errors.Is(err, ErrCredentials) {
		t.Fatal("old session not revoked")
	}
	if _, err := pool.Exec(ctx, "UPDATE app_user SET active=false WHERE username='admin'"); err != nil {
		t.Fatal(err)
	}
	if _, err := Current(ctx, pool, second); !errors.Is(err, ErrCredentials) {
		t.Fatal("disabled user's session accepted")
	}
	if _, err := LoginOIDC(ctx, pool, issuer, "subject-1", ""); !errors.Is(err, ErrCredentials) {
		t.Fatal("disabled user could sign in")
	}
}
