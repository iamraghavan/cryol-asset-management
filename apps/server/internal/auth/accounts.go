package auth

import (
	"context"
	"crypto/rand"
	"errors"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func CreateAccount(ctx context.Context, pool *pgxpool.Pool, username string, password []byte, role, actor string) (string, error) {
	username = normalizeUsername(username)
	if !usernameFormat.MatchString(username) || !utf8.Valid(password) || utf8.RuneCount(password) < 15 || len(password) > 1024 {
		return "", errors.New("use a valid username and a password of at least 15 characters")
	}
	if !ValidRole(role) {
		return "", errors.New("choose a built-in account role")
	}
	salt := make([]byte, 16)
	rand.Read(salt)
	digest := derive(password, salt)
	var id string
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, "INSERT INTO app_user(username,password_salt,password_digest) VALUES($1,$2,$3) RETURNING id::text", username, salt, digest).Scan(&id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "INSERT INTO user_role(user_id,role_code) VALUES($1,$2)", id, role); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "INSERT INTO audit_log(actor_id,event) VALUES($1,$2)", actor, "account.created:"+id)
		return err
	})
	return id, err
}

func ValidRole(role string) bool {
	switch role {
	case "system-administrator", "inventory-operator", "inventory-auditor", "maintenance-manager", "stock-controller", "condition-integration":
		return true
	default:
		return false
	}
}
