package app

import (
	"net/http"
	"strings"

	"github.com/cryol/cryol-asset-management/apps/server/internal/auth"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func mountAccounts(r chi.Router, pool *pgxpool.Pool) {
	r.Get("/api/v1/administration/accounts", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := authorize(w, r, pool, "accounts.manage"); !ok {
			return
		}
		page, ok := agentsPage(w, r)
		if !ok {
			return
		}
		q := strings.TrimSpace(r.URL.Query().Get("q"))
		if len(q) > 120 {
			fail(w, r, 400, "INVALID_FILTER", "Search is too long.")
			return
		}
		serveOperationRows(w, r, pool, `SELECT jsonb_build_object('id',u.id,'username',username,'active',active,'roles',coalesce((SELECT jsonb_agg(role_code ORDER BY role_code) FROM user_role WHERE user_id=u.id),'[]'::jsonb))
FROM app_user u WHERE strpos(lower(username),lower($1))>0 ORDER BY username,u.id LIMIT 51 OFFSET $2`, q, (page-1)*50)
	})
	r.Post("/api/v1/administration/accounts", func(w http.ResponseWriter, r *http.Request) {
		user, ok := authorize(w, r, pool, "accounts.manage")
		if !ok {
			return
		}
		var input struct{ Username, Password, Role string }
		if !decode(w, r, &input) {
			return
		}
		password := []byte(input.Password)
		input.Password = ""
		defer clear(password)
		id, err := auth.CreateAccount(r.Context(), pool, input.Username, password, input.Role, user.ID)
		if err != nil {
			fail(w, r, 409, "ACCOUNT_REJECTED", "Check username uniqueness, built-in role and the 15-character password minimum.")
			return
		}
		reply(w, 201, map[string]string{"id": id, "status": "created"})
	})
	r.Put("/api/v1/administration/accounts/{id}", func(w http.ResponseWriter, r *http.Request) {
		user, ok := authorize(w, r, pool, "accounts.manage")
		if !ok {
			return
		}
		id := chi.URLParam(r, "id")
		if !validOperationID(id) {
			fail(w, r, 400, "INVALID_ID", "Account identifier is invalid.")
			return
		}
		var input struct {
			Role   string
			Active *bool
		}
		if !decode(w, r, &input) {
			return
		}
		if input.Active == nil || (input.Role != "system-administrator" && input.Role != "inventory-operator" && input.Role != "inventory-auditor") {
			fail(w, r, 422, "INVALID_ROLE", "Choose a built-in role.")
			return
		}
		err := pgx.BeginFunc(r.Context(), pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(r.Context(), "SELECT singleton FROM installation_info WHERE singleton FOR UPDATE"); err != nil {
				return err
			}
			var exists bool
			if err := tx.QueryRow(r.Context(), "SELECT EXISTS(SELECT 1 FROM app_user WHERE id=$1)", id).Scan(&exists); err != nil {
				return err
			}
			if !exists {
				return pgx.ErrNoRows
			}
			if !*input.Active || input.Role != "system-administrator" {
				var admins int
				if err := tx.QueryRow(r.Context(), "SELECT count(*) FROM app_user u JOIN user_role ur ON ur.user_id=u.id WHERE u.active AND ur.role_code='system-administrator' AND u.id<>$1", id).Scan(&admins); err != nil {
					return err
				}
				if admins == 0 {
					return operationRule("Keep at least one active system administrator.")
				}
			}
			if _, err := tx.Exec(r.Context(), "UPDATE app_user SET active=$2 WHERE id=$1", id, *input.Active); err != nil {
				return err
			}
			if _, err := tx.Exec(r.Context(), "DELETE FROM user_role WHERE user_id=$1", id); err != nil {
				return err
			}
			if _, err := tx.Exec(r.Context(), "INSERT INTO user_role(user_id,role_code) VALUES($1,$2)", id, input.Role); err != nil {
				return err
			}
			if _, err := tx.Exec(r.Context(), "DELETE FROM user_session WHERE user_id=$1", id); err != nil {
				return err
			}
			_, err := tx.Exec(r.Context(), "INSERT INTO audit_log(actor_id,event) VALUES($1,$2)", user.ID, "account.updated:"+id)
			return err
		})
		if err != nil {
			operationFailure(w, r, err)
			return
		}
		reply(w, 200, map[string]string{"status": "saved"})
	})
}
