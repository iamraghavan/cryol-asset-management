package app

import (
	"errors"
	"net/http"
	"regexp"
	"sort"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var tagFormat = regexp.MustCompile(`^[a-z0-9][a-z0-9._:/-]{0,47}$`)

func normalizeTags(tags []string) ([]string, error) {
	if tags == nil {
		return nil, nil
	}
	if len(tags) > 32 {
		return nil, errors.New("use at most 32 tags per asset")
	}
	result := make([]string, 0, len(tags))
	seen := map[string]bool{}
	for _, raw := range tags {
		tag := strings.ToLower(strings.Join(strings.Fields(raw), "-"))
		if !tagFormat.MatchString(tag) {
			return nil, errors.New("tags must be 1–48 letters, digits, dots, slashes, colons, underscores or hyphens")
		}
		if !seen[tag] {
			seen[tag] = true
			result = append(result, tag)
		}
	}
	sort.Strings(result)
	return result, nil
}

func tagFilter(raw string) (string, bool) {
	if strings.TrimSpace(raw) == "" {
		return "", true
	}
	tags, err := normalizeTags([]string{raw})
	if err != nil {
		return "", false
	}
	return tags[0], true
}

func mountEnrollmentPolicy(r chi.Router, pool *pgxpool.Pool) {
	r.Get("/api/v1/administration/enrollment-policy", func(w http.ResponseWriter, r *http.Request) {
		user, ok := authorize(w, r, pool, "")
		if !ok {
			return
		}
		if !user.Can("settings.read") && !user.Can("agents.enroll") {
			fail(w, r, 403, "ACCESS_DENIED", "You do not have permission to view enrollment policy.")
			return
		}
		var hours int
		if err := pool.QueryRow(r.Context(), "SELECT enrollment_token_hours FROM agent_policy WHERE singleton").Scan(&hours); err != nil {
			fail(w, r, 503, "POLICY_UNAVAILABLE", "Enrollment policy is temporarily unavailable.")
			return
		}
		reply(w, 200, map[string]int{"enrollmentTokenHours": hours})
	})
	r.Put("/api/v1/administration/enrollment-policy", func(w http.ResponseWriter, r *http.Request) {
		user, ok := authorize(w, r, pool, "settings.manage")
		if !ok {
			return
		}
		var input struct {
			Hours int `json:"enrollmentTokenHours"`
		}
		if !decode(w, r, &input) {
			return
		}
		if input.Hours < 1 || input.Hours > 168 {
			fail(w, r, 422, "INVALID_ENROLLMENT_POLICY", "Token lifetime must be between 1 and 168 hours.")
			return
		}
		_, err := pool.Exec(r.Context(), `WITH saved AS (
UPDATE agent_policy SET enrollment_token_hours=$1,updated_at=now() WHERE singleton RETURNING singleton
) INSERT INTO audit_log(actor_id,event) SELECT $2,'agent.policy.updated' FROM saved`, input.Hours, user.ID)
		if err != nil {
			fail(w, r, 503, "POLICY_UNAVAILABLE", "Enrollment policy could not be saved.")
			return
		}
		reply(w, 200, map[string]int{"enrollmentTokenHours": input.Hours})
	})
}
