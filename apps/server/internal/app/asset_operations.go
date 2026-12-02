package app

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

var tagFormat = regexp.MustCompile(`^[a-z0-9][a-z0-9._:/-]{0,47}$`)
var errOperationConflict = errors.New("record changed or operation not allowed")

func normalizeTags(input []string) ([]string, error) {
	if len(input) > 32 {
		return nil, errors.New("Use at most 32 classification tags.")
	}
	tags := []string{}
	seen := map[string]bool{}
	for _, value := range input {
		value = strings.ToLower(strings.TrimSpace(value))
		if !tagFormat.MatchString(value) {
			return nil, errors.New("Tags must be 1–48 letters, digits, dots, underscores, colons, slashes or hyphens, starting with a letter or digit.")
		}
		if !seen[value] {
			tags = append(tags, value)
			seen[value] = true
		}
	}
	sort.Strings(tags)
	return tags, nil
}

func MountAssetOperations(r chi.Router, pool *pgxpool.Pool) {
	r.Group(func(r chi.Router) {
		r.Use(http.NewCrossOriginProtection().Handler)
		r.Get("/api/v1/asset-tags", func(w http.ResponseWriter, r *http.Request) {
			if _, ok := authorize(w, r, pool, "assets.read"); !ok {
				return
			}
			var data json.RawMessage
			err := pool.QueryRow(r.Context(), `SELECT coalesce(jsonb_agg(to_jsonb(t)),'[]') FROM
                (SELECT tag,count(*) AS "assetCount" FROM asset CROSS JOIN LATERAL unnest(tags) tag
                 WHERE archived_at IS NULL GROUP BY tag ORDER BY tag LIMIT 500) t`).Scan(&data)
			if err != nil {
				agentUnavailable(w, r)
				return
			}
			reply(w, 200, map[string]any{"items": data})
		})
		r.Patch("/api/v1/assets/tags", func(w http.ResponseWriter, r *http.Request) { bulkAssetTags(w, r, pool) })
		r.Get("/api/v1/assignments", func(w http.ResponseWriter, r *http.Request) { listAssignments(w, r, pool) })
		r.Post("/api/v1/assets/{id}/assignments", func(w http.ResponseWriter, r *http.Request) { checkoutAsset(w, r, pool) })
		r.Post("/api/v1/assets/{id}/assignments/{assignment}/return", func(w http.ResponseWriter, r *http.Request) { returnAsset(w, r, pool) })
	})
}

func bulkAssetTags(w http.ResponseWriter, r *http.Request, pool *pgxpool.Pool) {
	user, ok := authorize(w, r, pool, "assets.update")
	if !ok {
		return
	}
	var input struct {
		Assets []struct {
			ID       string `json:"id"`
			Revision int    `json:"revision"`
		} `json:"assets"`
		Add    []string `json:"add"`
		Remove []string `json:"remove"`
	}
	if !decode(w, r, &input) {
		return
	}
	add, e1 := normalizeTags(input.Add)
	remove, e2 := normalizeTags(input.Remove)
	if e1 != nil || e2 != nil || len(input.Assets) < 1 || len(input.Assets) > 100 || len(add)+len(remove) == 0 {
		fail(w, r, 422, "INVALID_TAG_UPDATE", "Select 1–100 assets and valid tags to add or remove.")
		return
	}
	ids := []string{}
	versions := map[string]int{}
	for _, asset := range input.Assets {
		var id pgtype.UUID
		if id.Scan(asset.ID) != nil || !id.Valid || asset.Revision < 1 || versions[asset.ID] != 0 {
			fail(w, r, 422, "INVALID_TAG_UPDATE", "Choose distinct valid assets and record revisions.")
			return
		}
		ids = append(ids, asset.ID)
		versions[asset.ID] = asset.Revision
	}
	removeSet := map[string]bool{}
	for _, tag := range remove {
		removeSet[tag] = true
	}
	for _, tag := range add {
		if removeSet[tag] {
			fail(w, r, 422, "INVALID_TAG_UPDATE", "A tag cannot be both added and removed.")
			return
		}
	}
	err := pgx.BeginFunc(r.Context(), pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(r.Context(), `SELECT id::text,revision,tags FROM asset WHERE id=ANY($1::uuid[]) AND archived_at IS NULL ORDER BY id FOR UPDATE`, ids)
		if err != nil {
			return err
		}
		type entry struct {
			id       string
			revision int
			tags     []string
		}
		entries, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (entry, error) {
			var e entry
			err := row.Scan(&e.id, &e.revision, &e.tags)
			return e, err
		})
		if err != nil {
			return err
		}
		if len(entries) != len(ids) {
			return errOperationConflict
		}
		for _, entry := range entries {
			if versions[entry.id] != entry.revision {
				return errOperationConflict
			}
			tags := []string{}
			for _, tag := range entry.tags {
				if !removeSet[tag] {
					tags = append(tags, tag)
				}
			}
			tags = append(tags, add...)
			// Deduplicate before enforcing the final tag count.
			unique := map[string]bool{}
			final := []string{}
			for _, tag := range tags {
				if !unique[tag] {
					unique[tag] = true
					final = append(final, tag)
				}
			}
			sort.Strings(final)
			if len(final) > 32 {
				return errOperationConflict
			}
			if _, err := tx.Exec(r.Context(), "UPDATE asset SET tags=$2,revision=revision+1 WHERE id=$1", entry.id, final); err != nil {
				return err
			}
			if _, err := tx.Exec(r.Context(), "INSERT INTO audit_log(actor_id,event) VALUES($1,$2)", user.ID, "asset.tags.updated:"+entry.id); err != nil {
				return err
			}
		}
		return nil
	})
	if operationError(w, r, err) {
		return
	}
	reply(w, 200, map[string]any{"updated": len(ids)})
}

const assignmentJSON = `jsonb_build_object('id',x.id,'assetId',x.asset_id,'assetNumber',a.asset_number,'assetName',a.name,
 'assignee',x.assignee,'department',x.department,'location',x.location,'dueDate',coalesce(to_char(x.due_date,'YYYY-MM-DD'),''),
 'conditionOut',x.condition_out,'notes',x.notes,'checkedOutAt',x.checked_out_at,'returnedAt',x.returned_at,
 'conditionIn',coalesce(x.condition_in,''),'returnNotes',x.return_notes,
 'status',CASE WHEN x.returned_at IS NOT NULL THEN 'returned' WHEN x.due_date < (now() AT TIME ZONE 'UTC')::date THEN 'overdue' ELSE 'checked-out' END)`

func listAssignments(w http.ResponseWriter, r *http.Request, pool *pgxpool.Pool) {
	user, ok := authorize(w, r, pool, "assignments.read")
	if !ok {
		return
	}
	if !user.Can("assets.read") {
		fail(w, r, 403, "ACCESS_DENIED", "Asset read permission is required.")
		return
	}
	page, ok := agentsPage(w, r)
	if !ok {
		return
	}
	state := r.URL.Query().Get("state")
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	asset := r.URL.Query().Get("asset")
	if len(q) > 120 || strings.ContainsRune(q, 0) || (state != "" && state != "active" && state != "returned" && state != "overdue") {
		fail(w, r, 400, "INVALID_FILTER", "Check assignment filters.")
		return
	}
	if asset != "" {
		var id pgtype.UUID
		if id.Scan(asset) != nil || !id.Valid {
			fail(w, r, 400, "INVALID_ASSET_ID", "Invalid asset identifier.")
			return
		}
	}
	rows, err := pool.Query(r.Context(), `SELECT `+assignmentJSON+` FROM asset_assignment x JOIN asset a ON a.id=x.asset_id
     WHERE ($1='' OR strpos(lower(x.assignee||' '||x.department||' '||a.name||' '||a.asset_number),lower($1))>0)
     AND ($2='' OR ($2='active' AND x.returned_at IS NULL) OR ($2='returned' AND x.returned_at IS NOT NULL)
       OR ($2='overdue' AND x.returned_at IS NULL AND x.due_date<(now() AT TIME ZONE 'UTC')::date))
     AND ($3='' OR x.asset_id::text=$3) ORDER BY x.checked_out_at DESC,x.id LIMIT 26 OFFSET $4`, q, state, asset, (page-1)*25)
	if err != nil {
		agentUnavailable(w, r)
		return
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (json.RawMessage, error) {
		var raw json.RawMessage
		err := row.Scan(&raw)
		return raw, err
	})
	if err != nil {
		agentUnavailable(w, r)
		return
	}
	next := len(items) > 25
	if next {
		items = items[:25]
	}
	if items == nil {
		items = []json.RawMessage{}
	}
	reply(w, 200, map[string]any{"items": items, "hasNext": next, "page": page})
}

func validCondition(value string) bool {
	return value == "new" || value == "good" || value == "fair" || value == "damaged"
}
func validOperationText(value string, max int) bool {
	return utf8.ValidString(value) && utf8.RuneCountInString(value) <= max && !strings.ContainsRune(value, 0)
}

func checkoutAsset(w http.ResponseWriter, r *http.Request, pool *pgxpool.Pool) {
	user, ok := authorize(w, r, pool, "assignments.manage")
	if !ok {
		return
	}
	if !user.Can("assets.read") {
		fail(w, r, 403, "ACCESS_DENIED", "Asset read permission is required.")
		return
	}
	id, ok := readAssetID(w, r)
	if !ok {
		return
	}
	var input struct {
		Assignee   string `json:"assignee"`
		Department string `json:"department"`
		Location   string `json:"location"`
		DueDate    string `json:"dueDate"`
		Condition  string `json:"condition"`
		Notes      string `json:"notes"`
		Revision   int    `json:"revision"`
	}
	if !decode(w, r, &input) {
		return
	}
	input.Assignee = strings.TrimSpace(input.Assignee)
	input.Department = strings.TrimSpace(input.Department)
	input.Location = strings.TrimSpace(input.Location)
	due, valid := optionalAssetDate(input.DueDate)
	if input.Assignee == "" || !validOperationText(input.Assignee, 200) || !validOperationText(input.Department, 200) || !validOperationText(input.Location, 200) || !validOperationText(input.Notes, 2000) || !validCondition(input.Condition) || !valid || input.Revision < 1 ||
		(due.Valid && input.DueDate < time.Now().UTC().Format("2006-01-02")) || (input.Condition == "damaged" && strings.TrimSpace(input.Notes) == "") {
		fail(w, r, 422, "INVALID_CHECKOUT", "Enter an assignee, condition, a current or future due date, and notes for damaged assets.")
		return
	}
	var assignment string
	err := pgx.BeginFunc(r.Context(), pool, func(tx pgx.Tx) error {
		var revision int
		var archived *time.Time
		if err := tx.QueryRow(r.Context(), "SELECT revision,archived_at FROM asset WHERE id=$1 FOR UPDATE", id).Scan(&revision, &archived); err != nil {
			return err
		}
		if revision != input.Revision || archived != nil {
			return errOperationConflict
		}
		var active bool
		if err := tx.QueryRow(r.Context(), "SELECT EXISTS(SELECT 1 FROM asset_assignment WHERE asset_id=$1 AND returned_at IS NULL)", id).Scan(&active); err != nil {
			return err
		}
		if active {
			return errOperationConflict
		}
		err := tx.QueryRow(r.Context(), `INSERT INTO asset_assignment(asset_id,assignee,department,location,due_date,condition_out,notes,checked_out_by) VALUES($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id::text`, id, input.Assignee, input.Department, input.Location, due, input.Condition, input.Notes, user.ID).Scan(&assignment)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), "UPDATE asset SET revision=revision+1 WHERE id=$1", id); err != nil {
			return err
		}
		_, err = tx.Exec(r.Context(), "INSERT INTO audit_log(actor_id,event) VALUES($1,'asset.checked-out:'||$2::text)", user.ID, id)
		return err
	})
	if operationError(w, r, err) {
		return
	}
	reply(w, 201, map[string]string{"id": assignment, "status": "checked-out"})
}

func returnAsset(w http.ResponseWriter, r *http.Request, pool *pgxpool.Pool) {
	user, ok := authorize(w, r, pool, "assignments.manage")
	if !ok {
		return
	}
	if !user.Can("assets.read") {
		fail(w, r, 403, "ACCESS_DENIED", "Asset read permission is required.")
		return
	}
	id, ok := readAssetID(w, r)
	if !ok {
		return
	}
	var assignment pgtype.UUID
	if assignment.Scan(chi.URLParam(r, "assignment")) != nil || !assignment.Valid {
		fail(w, r, 400, "INVALID_ASSIGNMENT", "Invalid assignment identifier.")
		return
	}
	var input struct {
		Condition string `json:"condition"`
		Notes     string `json:"notes"`
	}
	if !decode(w, r, &input) {
		return
	}
	if !validCondition(input.Condition) || !validOperationText(input.Notes, 2000) || (input.Condition == "damaged" && strings.TrimSpace(input.Notes) == "") {
		fail(w, r, 422, "INVALID_RETURN", "Select the return condition and add notes for damage.")
		return
	}
	err := pgx.BeginFunc(r.Context(), pool, func(tx pgx.Tx) error {
		var exists string
		if err := tx.QueryRow(r.Context(), "SELECT id::text FROM asset WHERE id=$1 FOR UPDATE", id).Scan(&exists); err != nil {
			return err
		}
		tag, err := tx.Exec(r.Context(), `UPDATE asset_assignment SET returned_at=now(),returned_by=$3,condition_in=$4,return_notes=$5 WHERE id=$1 AND asset_id=$2 AND returned_at IS NULL`, assignment, id, user.ID, input.Condition, input.Notes)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return errOperationConflict
		}
		if _, err := tx.Exec(r.Context(), "UPDATE asset SET revision=revision+1 WHERE id=$1", id); err != nil {
			return err
		}
		_, err = tx.Exec(r.Context(), "INSERT INTO audit_log(actor_id,event) VALUES($1,'asset.returned:'||$2::text)", user.ID, id)
		return err
	})
	if operationError(w, r, err) {
		return
	}
	reply(w, 200, map[string]string{"status": "returned"})
}

func operationError(w http.ResponseWriter, r *http.Request, err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, errOperationConflict) {
		fail(w, r, 409, "OPERATION_CONFLICT", "The record changed, is already checked out/returned, is archived, or exceeds the tag limit. Refresh and try again.")
	} else if errors.Is(err, pgx.ErrNoRows) {
		fail(w, r, 404, "RECORD_NOT_FOUND", "The record could not be found.")
	} else {
		fail(w, r, 503, "OPERATION_FAILED", "The operation could not be saved.")
	}
	return true
}
