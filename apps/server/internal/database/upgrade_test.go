package database

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/cryol/cryol-asset-management/apps/server/migrations"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

func TestOrganizationUpgradePreservesLegacyData(t *testing.T) {
	address := os.Getenv("CRYOL_UPGRADE_TEST_DATABASE_URL")
	if address == "" {
		t.Skip("requires a disposable empty restricted-role database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	pool, err := Open(ctx, address)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	db := stdlib.OpenDBFromPool(pool)
	provider, err := goose.NewProvider(goose.DialectPostgres, db, migrations.Files)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 7); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	pool.Reset()
	var installation, asset, user string
	if err := pool.QueryRow(ctx, "SELECT id::text FROM installation_info").Scan(&installation); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO organization_profile(name,asset_prefix) VALUES('Preserved organization','OLD')"); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "INSERT INTO app_user(username,password_salt,password_digest) VALUES('legacy-admin',decode(repeat('00',16),'hex'),decode(repeat('00',32),'hex')) RETURNING id::text").Scan(&user); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO user_role(user_id,role_code) VALUES($1,'system-administrator')", user); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "INSERT INTO asset(asset_number,name,notes,tags) VALUES('OLD-'||nextval('asset_number_seq')::text,'Legacy laptop','Retain these notes',ARRAY['site:legacy']) RETURNING id::text").Scan(&asset); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO audit_log(actor_id,event) VALUES($1,'legacy.event')", user); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if err := ValidateRuntimeRole(ctx, pool); err != nil {
		t.Fatal(err)
	}
	var orgID, name, notes string
	var tags []string
	if err := pool.QueryRow(ctx, "SELECT organization_id::text,name,notes,tags FROM asset WHERE id=$1", asset).Scan(&orgID, &name, &notes, &tags); err != nil {
		t.Fatal(err)
	}
	if orgID != installation || name != "Legacy laptop" || notes != "Retain these notes" || len(tags) != 1 || tags[0] != "site:legacy" {
		t.Fatal("upgrade changed existing asset data")
	}
	var counter int64
	if err := pool.QueryRow(ctx, "UPDATE organization SET asset_counter=asset_counter+1 WHERE id=cryol_organization_id() RETURNING asset_counter").Scan(&counter); err != nil || counter != 2 {
		t.Fatalf("asset numbering did not continue: %d %v", counter, err)
	}
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM audit_log WHERE actor_id=$1 AND event='legacy.event'", user).Scan(&count); err != nil || count != 1 {
		t.Fatal("legacy audit identity lost")
	}
	if err := Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
}
