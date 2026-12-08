package database

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/cryol/cryol-asset-management/apps/server/internal/database/dbsql"
	"github.com/cryol/cryol-asset-management/apps/server/migrations"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
)

func Open(ctx context.Context, url string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, errors.New("invalid CRYOL_DATABASE_URL")
	}
	cfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		var id string
		err := conn.QueryRow(ctx, "SELECT id::text FROM installation_info WHERE singleton").Scan(&id)
		var pgerr *pgconn.PgError
		if errors.As(err, &pgerr) && pgerr.Code == "42P01" {
			return nil
		}
		if err != nil {
			return err
		}
		_, err = conn.Exec(ctx, "SELECT set_config('cryol.organization_id',$1,false)", id)
		return err
	}
	cfg.MaxConns = 12
	cfg.ConnConfig.ConnectTimeout = 3 * time.Second
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, errors.New("could not initialize the database pool")
	}
	return pool, nil
}

func Migrate(ctx context.Context, pool *pgxpool.Pool) error {
	if err := prepareLegacyPeripheralLineage(ctx, pool); err != nil {
		return err
	}
	db := stdlib.OpenDBFromPool(pool)
	defer db.Close()
	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return err
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, db, migrations.Files, goose.WithSessionLocker(locker))
	if err != nil {
		return err
	}
	if _, err := provider.Up(ctx); err != nil {
		return err
	}
	if err := db.Close(); err != nil {
		return err
	}
	pool.Reset()
	return Check(ctx, pool)
}

func Check(ctx context.Context, pool *pgxpool.Pool) error {
	const target = 14
	var current int64
	err := pool.QueryRow(ctx, "SELECT COALESCE(max(version_id), 0) FROM goose_db_version").Scan(&current)
	if err != nil {
		return err
	}
	if current != target {
		return fmt.Errorf("database schema version %d, expected %d", current, target)
	}
	exists, err := dbsql.New(pool).InstallationExists(ctx)
	if err != nil {
		return err
	}
	if !exists {
		return errors.New("database is missing its Cryol installation identity")
	}
	return nil
}

// OpenOrganization creates a pool whose connections belong to one organization.
// Never SET a request-selected organization on a shared pool.
func OpenOrganization(ctx context.Context, url, organizationID string) (*pgxpool.Pool, error) {
	var id pgtype.UUID
	if id.Scan(organizationID) != nil || !id.Valid || id.Bytes == [16]byte{} {
		return nil, errors.New("invalid organization identifier")
	}
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, errors.New("invalid CRYOL_DATABASE_URL")
	}
	cfg.MaxConns = 4
	cfg.ConnConfig.ConnectTimeout = 3 * time.Second
	cfg.ConnConfig.RuntimeParams["cryol.organization_id"] = organizationID
	return pgxpool.NewWithConfig(ctx, cfg)
}

// ValidateRuntimeRole prevents PostgreSQL roles that bypass RLS from serving traffic.
func ValidateRuntimeRole(ctx context.Context, pool *pgxpool.Pool) error {
	var bypass, createrole, createdb bool
	if err := pool.QueryRow(ctx, "SELECT rolsuper OR rolbypassrls,rolcreaterole,rolcreatedb FROM pg_roles WHERE rolname=current_user").Scan(&bypass, &createrole, &createdb); err != nil {
		return err
	}
	if bypass || createrole || createdb {
		return errors.New("runtime database role must be NOSUPERUSER NOBYPASSRLS NOCREATEROLE NOCREATEDB")
	}
	return nil
}
