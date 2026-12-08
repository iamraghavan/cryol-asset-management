package database

import (
	"context"
	"github.com/cryol/cryol-asset-management/apps/server/migrations"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"io/fs"
	"os"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func TestPeripheralLineageUpgradePreservesRecords(t *testing.T) {
	address := os.Getenv("CRYOL_PERIPHERAL_UPGRADE_TEST_DATABASE_URL")
	if address == "" {
		t.Skip("requires empty disposable database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	pool, err := Open(ctx, address)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	old := fstest.MapFS{}
	entries, _ := fs.ReadDir(migrations.Files, ".")
	for _, entry := range entries {
		if entry.Name() < "00006" && strings.HasSuffix(entry.Name(), ".sql") {
			data, _ := migrations.Files.ReadFile(entry.Name())
			old[entry.Name()] = &fstest.MapFile{Data: data}
		}
	}
	legacy, _ := fs.Sub(migrations.PeripheralHistory, "lineages/peripherals")
	entries, _ = fs.ReadDir(legacy, ".")
	for _, entry := range entries {
		data, _ := fs.ReadFile(legacy, entry.Name())
		old[entry.Name()] = &fstest.MapFile{Data: data}
	}
	db := stdlib.OpenDBFromPool(pool)
	provider, err := goose.NewProvider(goose.DialectPostgres, db, old)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = provider.Up(ctx); err != nil {
		t.Fatal(err)
	}
	db.Close()
	pool.Reset()
	_, err = pool.Exec(ctx, `INSERT INTO app_user(username,password_salt,password_digest) VALUES('legacy-user',decode(repeat('11',16),'hex'),decode(repeat('22',32),'hex'));
 INSERT INTO asset(asset_number,name,serial_number,tags) VALUES('OLD-001','Preserved laptop','KEEP-001',ARRAY['department:finance','type:laptop']);
 INSERT INTO asset_assignment(asset_id,assignee,department,condition_out,checked_out_by) SELECT a.id,'Existing employee','Finance','good',u.id FROM asset a CROSS JOIN app_user u;
 INSERT INTO oidc_identity(issuer,subject,user_id) SELECT 'https://identity.example/realms/cryol','keep-subject',id FROM app_user;
 INSERT INTO classification_category(code,label) VALUES('cost-centre','Cost centre');
 INSERT INTO classification_option(category_code,value,label) VALUES('cost-centre','cc-01','CC 01');`)
	if err != nil {
		t.Fatal(err)
	}
	var installation string
	pool.QueryRow(ctx, "SELECT id::text FROM installation_info").Scan(&installation)
	if err = Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if err = Migrate(ctx, pool); err != nil {
		t.Fatal("migration rerun", err)
	}
	var name, serial, org, lifecycle string
	var tags []string
	err = pool.QueryRow(ctx, "SELECT name,serial_number,organization_id::text,tags FROM asset WHERE asset_number='OLD-001'").Scan(&name, &serial, &org, &tags)
	if err != nil || name != "Preserved laptop" || serial != "KEEP-001" || org != installation || len(tags) != 2 {
		t.Fatalf("asset changed: %s %s %s %v %v", name, serial, org, tags, err)
	}
	if err := pool.QueryRow(ctx, "SELECT lifecycle_state FROM asset WHERE asset_number='OLD-001'").Scan(&lifecycle); err != nil || lifecycle != "in_use" {
		t.Fatalf("legacy custody lifecycle: %s, %v", lifecycle, err)
	}
	for _, query := range []string{"SELECT count(*) FROM asset_assignment WHERE assignee='Existing employee' AND department='Finance' AND returned_at IS NULL", "SELECT count(*) FROM sso_identity WHERE subject='keep-subject'", "SELECT count(*) FROM classification_option WHERE category_code='cost-centre' AND value='cc-01'", "SELECT count(*) FROM cryol_legacy_migration_history WHERE version_id=9"} {
		var count int
		if err = pool.QueryRow(ctx, query).Scan(&count); err != nil || count != 1 {
			t.Fatalf("record lost: %s (%d, %v)", query, count, err)
		}
	}
}
