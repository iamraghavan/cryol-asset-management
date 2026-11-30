package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// LoginSSO only accepts an explicitly provisioned issuer/subject binding.
// Provider email claims never create an account or confer an application role.
func LoginSSO(ctx context.Context, pool *pgxpool.Pool, issuer, subject, previous string) (string, error) {
	raw := make([]byte, 32)
	rand.Read(raw)
	hash := sha256.Sum256(raw)
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var id string
		err := tx.QueryRow(ctx, `SELECT u.id::text FROM sso_identity s JOIN app_user u ON u.id=s.user_id
 WHERE s.issuer=$1 AND s.subject=$2 AND u.active FOR UPDATE OF u,s`, issuer, subject).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrCredentials
		}
		if err != nil {
			return err
		}
		if old, err := sessionDigest(previous); err == nil {
			if _, err := tx.Exec(ctx, "DELETE FROM user_session WHERE token_digest=$1", old[:]); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, "DELETE FROM user_session WHERE expires_at<=now()"); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "INSERT INTO user_session(token_digest,user_id,expires_at) VALUES($1,$2,$3)", hash[:], id, time.Now().Add(SessionLifetime)); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "INSERT INTO audit_log(actor_id,event) VALUES($1,'session.sso.started')", id)
		return err
	})
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}
