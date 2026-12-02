package app

import (
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http"
	"regexp"
	"sort"
	"strings"
)

var categoryCode = regexp.MustCompile(`^[a-z][a-z0-9._-]{0,23}$`)

type classificationOption struct {
	Tag   string `json:"tag"`
	Value string `json:"value"`
	Label string `json:"label"`
}
type classificationCategory struct {
	Code    string                 `json:"code"`
	Label   string                 `json:"label"`
	Options []classificationOption `json:"options"`
	order   int
}

func optionTag(category, value string) string {
	if category == "" {
		return value
	}
	return category + ":" + value
}
func friendlyLabel(value string) string {
	value = strings.NewReplacer("-", " ", "_", " ").Replace(value)
	if value == "" {
		return "General labels"
	}
	return strings.ToUpper(value[:1]) + value[1:]
}

func MountClassificationOptions(r chi.Router, pool *pgxpool.Pool) {
	r.Group(func(r chi.Router) {
		r.Use(http.NewCrossOriginProtection().Handler)
		r.Get("/api/v1/classification-options", func(w http.ResponseWriter, r *http.Request) {
			user, ok := authorize(w, r, pool, "")
			if !ok {
				return
			}
			if !user.Can("assets.read") && !user.Can("agents.read") && !user.Can("peripherals.read") {
				fail(w, r, 403, "ACCESS_DENIED", "Read permission is required.")
				return
			}
			rows, err := pool.Query(r.Context(), "SELECT code,label,sort_order FROM classification_category ORDER BY sort_order,label")
			if err != nil {
				agentUnavailable(w, r)
				return
			}
			categories, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (classificationCategory, error) {
				var c classificationCategory
				c.Options = []classificationOption{}
				err := row.Scan(&c.Code, &c.Label, &c.order)
				return c, err
			})
			if err != nil {
				agentUnavailable(w, r)
				return
			}
			index := map[string]int{}
			seen := map[string]bool{}
			for i, c := range categories {
				index[c.Code] = i
			}
			add := func(code, value, label string) {
				tag := optionTag(code, value)
				if seen[tag] {
					return
				}
				seen[tag] = true
				i, exists := index[code]
				if !exists {
					i = len(categories)
					categories = append(categories, classificationCategory{Code: code, Label: friendlyLabel(code), Options: []classificationOption{}, order: 100})
					index[code] = i
				}
				categories[i].Options = append(categories[i].Options, classificationOption{Tag: tag, Value: value, Label: label})
			}
			rows, err = pool.Query(r.Context(), "SELECT category_code,value,label FROM classification_option ORDER BY label")
			if err != nil {
				agentUnavailable(w, r)
				return
			}
			for rows.Next() {
				var code, value, label string
				if err := rows.Scan(&code, &value, &label); err != nil {
					rows.Close()
					agentUnavailable(w, r)
					return
				}
				add(code, value, label)
			}
			err = rows.Err()
			rows.Close()
			if err != nil {
				agentUnavailable(w, r)
				return
			}
			rows, err = pool.Query(r.Context(), `SELECT DISTINCT tag FROM (SELECT unnest(tags) tag FROM asset WHERE $1 UNION ALL SELECT unnest(tags) FROM inventory_device WHERE $2 UNION ALL SELECT unnest(tags) FROM peripheral_device WHERE $3) used`, user.Can("assets.read"), user.Can("agents.read"), user.Can("peripherals.read"))
			if err != nil {
				agentUnavailable(w, r)
				return
			}
			for rows.Next() {
				var tag string
				if err := rows.Scan(&tag); err != nil {
					rows.Close()
					agentUnavailable(w, r)
					return
				}
				code, value, found := strings.Cut(tag, ":")
				if !found {
					value, code = code, ""
				}
				add(code, value, friendlyLabel(value))
			}
			err = rows.Err()
			rows.Close()
			if err != nil {
				agentUnavailable(w, r)
				return
			}
			for i := range categories {
				sort.Slice(categories[i].Options, func(a, b int) bool {
					return strings.ToLower(categories[i].Options[a].Label) < strings.ToLower(categories[i].Options[b].Label)
				})
			}
			sort.Slice(categories, func(i, j int) bool {
				if categories[i].order != categories[j].order {
					return categories[i].order < categories[j].order
				}
				return categories[i].Label < categories[j].Label
			})
			reply(w, 200, map[string]any{"categories": categories})
		})
		r.Post("/api/v1/classification-categories", func(w http.ResponseWriter, r *http.Request) {
			user, ok := authorize(w, r, pool, "")
			if !ok {
				return
			}
			if !canDefineClassifications(user.Permissions) {
				fail(w, r, 403, "ACCESS_DENIED", "Classification management permission is required.")
				return
			}
			var input struct {
				Code  string `json:"code"`
				Label string `json:"label"`
			}
			if !decode(w, r, &input) {
				return
			}
			input.Code = strings.ToLower(strings.TrimSpace(input.Code))
			input.Label = strings.TrimSpace(input.Label)
			if !categoryCode.MatchString(input.Code) || input.Label == "" || !validOperationText(input.Label, 64) {
				fail(w, r, 422, "INVALID_CATEGORY", "Use a category name and a 1–24 character lowercase key starting with a letter.")
				return
			}
			_, err := pool.Exec(r.Context(), `WITH added AS(INSERT INTO classification_category(code,label,created_by) VALUES($1,$2,$3) RETURNING code) INSERT INTO audit_log(actor_id,event) SELECT $3,'classification.category.created:'||code FROM added`, input.Code, input.Label, user.ID)
			if classificationDefinitionError(w, r, err) {
				return
			}
			reply(w, 201, map[string]string{"code": input.Code, "label": input.Label})
		})
		r.Post("/api/v1/classification-options", func(w http.ResponseWriter, r *http.Request) {
			user, ok := authorize(w, r, pool, "")
			if !ok {
				return
			}
			if !canDefineClassifications(user.Permissions) {
				fail(w, r, 403, "ACCESS_DENIED", "Classification management permission is required.")
				return
			}
			var input struct {
				Category string `json:"category"`
				Value    string `json:"value"`
				Label    string `json:"label"`
			}
			if !decode(w, r, &input) {
				return
			}
			input.Category = strings.ToLower(strings.TrimSpace(input.Category))
			input.Value = strings.ToLower(strings.TrimSpace(input.Value))
			input.Label = strings.TrimSpace(input.Label)
			tag := optionTag(input.Category, input.Value)
			if (input.Category != "" && !categoryCode.MatchString(input.Category)) || input.Value == "" || !tagFormat.MatchString(tag) || input.Label == "" || !validOperationText(input.Label, 100) {
				fail(w, r, 422, "INVALID_TAG", "Use a valid tag key of at most 48 characters and a display name.")
				return
			}
			err := pgx.BeginFunc(r.Context(), pool, func(tx pgx.Tx) error {
				if _, err := tx.Exec(r.Context(), "INSERT INTO classification_category(code,label,created_by) VALUES($1,$2,$3) ON CONFLICT DO NOTHING", input.Category, friendlyLabel(input.Category), user.ID); err != nil {
					return err
				}
				if _, err := tx.Exec(r.Context(), "INSERT INTO classification_option(category_code,value,label,created_by) VALUES($1,$2,$3,$4)", input.Category, input.Value, input.Label, user.ID); err != nil {
					return err
				}
				_, err := tx.Exec(r.Context(), "INSERT INTO audit_log(actor_id,event) VALUES($1,$2)", user.ID, "classification.option.created:"+tag)
				return err
			})
			if classificationDefinitionError(w, r, err) {
				return
			}
			reply(w, 201, classificationOption{Tag: tag, Value: input.Value, Label: input.Label})
		})
	})
}
func canDefineClassifications(permissions []string) bool {
	for _, p := range permissions {
		if p == "assets.create" || p == "assets.update" || p == "devices.manage" || p == "peripherals.manage" {
			return true
		}
	}
	return false
}
func classificationDefinitionError(w http.ResponseWriter, r *http.Request, err error) bool {
	if err == nil {
		return false
	}
	if pgerr, ok := err.(*pgconn.PgError); ok && pgerr.Code == "23505" {
		fail(w, r, 409, "CLASSIFICATION_EXISTS", "This category or tag already exists. Refresh the options and select it.")
	} else {
		agentUnavailable(w, r)
	}
	return true
}
