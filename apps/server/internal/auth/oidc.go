package auth

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// LinkOIDC is an operator action. Never link accounts by a token's email or username.
func LinkOIDC(ctx context.Context, pool *pgxpool.Pool, username, issuer, subject string) error {
	if issuer == "" || subject == "" {
		return errors.New("issuer and subject are required")
	}
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var id string
		if err := tx.QueryRow(ctx, "SELECT id::text FROM app_user WHERE username=$1 AND active", normalizeUsername(username)).Scan(&id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "INSERT INTO oidc_identity (issuer,subject,user_id) VALUES ($1,$2,$3)", issuer, subject, id); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "INSERT INTO audit_log (actor_id,event) VALUES ($1,'identity.oidc.linked')", id)
		return err
	})
}

func LoginOIDC(ctx context.Context, pool *pgxpool.Pool, issuer, subject, previousToken string) (string, error) {
	var id string
	err := pool.QueryRow(ctx, `SELECT u.id::text FROM oidc_identity i JOIN app_user u ON u.id=i.user_id WHERE i.issuer=$1 AND i.subject=$2 AND u.active`, issuer, subject).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrCredentials
	}
	if err != nil {
		return "", err
	}
	return startSession(ctx, pool, id, previousToken)
}
