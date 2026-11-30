package auth

import (
	"context"
	"crypto/rand"
	"errors"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// RecoverAdministrator is an operator-only recovery action requiring direct
// database credentials. It is intentionally not exposed through an HTTP route.
func RecoverAdministrator(ctx context.Context, pool *pgxpool.Pool, username string, password []byte) error {
	username = normalizeUsername(username)
	if !usernameFormat.MatchString(username) {
		return errors.New("username must contain 3–64 letters, digits, dots, underscores or hyphens and start with a letter or digit")
	}
	if !utf8.Valid(password) || utf8.RuneCount(password) < 15 || len(password) > 1024 {
		return errors.New("password must contain at least 15 characters and at most 1024 bytes")
	}

	salt := make([]byte, 16)
	rand.Read(salt)
	digest := derive(password, salt)
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT singleton FROM installation_info WHERE singleton FOR UPDATE"); err != nil {
			return err
		}
		var id string
		if err := tx.QueryRow(ctx, `
INSERT INTO app_user (username, password_salt, password_digest)
VALUES ($1,$2,$3)
ON CONFLICT (organization_id,username) DO UPDATE SET
    password_salt=EXCLUDED.password_salt,
    password_digest=EXCLUDED.password_digest,
    active=true
RETURNING id::text`, username, salt, digest).Scan(&id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "INSERT INTO user_role (user_id,role_code) VALUES ($1,'system-administrator') ON CONFLICT DO NOTHING", id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "DELETE FROM user_session WHERE user_id=$1", id); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "INSERT INTO audit_log (actor_id,event) VALUES ($1,'administrator.recovered')", id)
		return err
	})
}
