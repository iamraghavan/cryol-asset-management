package database

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Two published branches used versions 6..9 for different changes. Preserve
// their history separately and move the peripheral branch onto the canonical
// organization lineage. All business records remain in place until migration 13.
func prepareLegacyPeripheralLineage(ctx context.Context, pool *pgxpool.Pool) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(620240013)"); err != nil {
			return err
		}
		var legacy, organization, prepared bool
		err := tx.QueryRow(ctx, `SELECT to_regclass('public.oidc_identity') IS NOT NULL OR to_regclass('public.peripheral_device') IS NOT NULL,
   to_regclass('public.organization') IS NOT NULL,to_regclass('public.cryol_legacy_migration_history') IS NOT NULL`).Scan(&legacy, &organization, &prepared)
		if err != nil {
			return err
		}
		if !legacy || organization || prepared {
			return nil
		}
		var version int
		if err := tx.QueryRow(ctx, "SELECT max(version_id) FROM goose_db_version").Scan(&version); err != nil {
			return err
		}
		if version < 6 || version > 9 {
			return errors.New("unrecognized peripheral migration lineage; database unchanged")
		}
		_, err = tx.Exec(ctx, `
CREATE TABLE cryol_legacy_migration_history AS TABLE goose_db_version WITH DATA;
COMMENT ON TABLE cryol_legacy_migration_history IS 'Original peripheral lineage versions; preserved during canonical migration conversion';
DO $$ DECLARE edge record; BEGIN
 FOR edge IN SELECT conrelid::regclass AS relation,conname FROM pg_constraint
 WHERE contype='f' AND conrelid IN (SELECT oid FROM pg_class WHERE relnamespace='public'::regnamespace
 AND relname IN ('asset_assignment','oidc_identity','peripheral_report','peripheral_device','peripheral_event','classification_category','classification_option')) LOOP
 EXECUTE format('ALTER TABLE %s DROP CONSTRAINT %I',edge.relation,edge.conname);
 END LOOP;
 IF to_regclass('asset_assignment') IS NOT NULL THEN
  ALTER TABLE asset_assignment RENAME TO legacy_asset_assignment;
  ALTER INDEX asset_assignment_pkey RENAME TO legacy_asset_assignment_pkey;
 END IF;
 IF to_regclass('oidc_identity') IS NOT NULL THEN ALTER TABLE oidc_identity RENAME TO legacy_oidc_identity; END IF;
 IF EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema='public' AND table_name='asset' AND column_name='tags') THEN
  ALTER TABLE asset RENAME COLUMN tags TO legacy_tags;
  ALTER INDEX asset_tags_idx RENAME TO legacy_asset_tags_idx;
 END IF;
END $$;
DELETE FROM goose_db_version WHERE version_id>=6;
`)
		return err
	})
}
