package app

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type operationInput struct {
	Name, Code, Email, DepartmentID, Product, Vendor, Reference, ExpiresOn string
	Notes, AssetID, EmployeeID, LicenseID, State, EmploymentType           string
	Seats                                                                  int
	Active                                                                 *bool
}
type operationRule string

func (e operationRule) Error() string { return string(e) }

func operationPermission(kind string, write bool) string {
	switch kind {
	case "departments", "employees":
		if write {
			return "people.manage"
		}
		return "people.read"
	case "licenses", "allocations":
		if write {
			return "licenses.manage"
		}
		return "licenses.read"
	default:
		if write {
			return "assets.update"
		}
		return "assets.read"
	}
}
func validOperationID(raw string) bool {
	var id pgtype.UUID
	return id.Scan(raw) == nil && id.Valid
}
func operationFailure(w http.ResponseWriter, r *http.Request, err error) {
	var rule operationRule
	var dbErr *pgconn.PgError
	switch {
	case errors.As(err, &rule):
		fail(w, r, 409, "OPERATION_REJECTED", rule.Error())
	case errors.Is(err, pgx.ErrNoRows):
		fail(w, r, 409, "RECORD_CHANGED", "The record is missing, changed, or no longer eligible.")
	case errors.As(err, &dbErr) && strings.HasPrefix(dbErr.Code, "23"):
		fail(w, r, 409, "RECORD_CONFLICT", "A duplicate reference or required relationship prevents this change.")
	default:
		fail(w, r, 503, "OPERATIONS_UNAVAILABLE", "The operation could not be completed. Refresh and try again.")
	}
}
func serveOperationRows(w http.ResponseWriter, r *http.Request, pool *pgxpool.Pool, query string, args ...any) {
	rows, err := pool.Query(r.Context(), query, args...)
	if err != nil {
		operationFailure(w, r, err)
		return
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (json.RawMessage, error) {
		var item json.RawMessage
		err := row.Scan(&item)
		return item, err
	})
	if err != nil {
		operationFailure(w, r, err)
		return
	}
	if items == nil {
		items = []json.RawMessage{}
	}
	next := len(items) > 50
	if next {
		items = items[:50]
	}
	reply(w, 200, map[string]any{"items": items, "hasNext": next})
}
func MountOperations(r chi.Router, pool *pgxpool.Pool) {
	r.Group(func(r chi.Router) {
		r.Use(http.NewCrossOriginProtection().Handler)
		for _, kind := range []string{"departments", "employees", "licenses", "assignments", "allocations"} {
			r.Get("/api/v1/operations/"+kind, func(w http.ResponseWriter, r *http.Request) { listOperations(w, r, pool, kind) })
			r.Post("/api/v1/operations/"+kind, func(w http.ResponseWriter, r *http.Request) { writeOperation(w, r, pool, kind, false) })
			r.Put("/api/v1/operations/"+kind+"/{id}", func(w http.ResponseWriter, r *http.Request) { writeOperation(w, r, pool, kind, true) })
		}
		r.Post("/api/v1/assets/{id}/lifecycle", func(w http.ResponseWriter, r *http.Request) { changeLifecycle(w, r, pool) })
		r.Get("/api/v1/assets/{id}/lifecycle", func(w http.ResponseWriter, r *http.Request) {
			if _, ok := authorize(w, r, pool, "assets.read"); !ok {
				return
			}
			id := chi.URLParam(r, "id")
			if !validOperationID(id) {
				fail(w, r, 400, "INVALID_ID", "Asset identifier is invalid.")
				return
			}
			serveOperationRows(w, r, pool, `SELECT jsonb_build_object('state',state,'previousState',previous_state,'reason',reason,'occurredAt',occurred_at)
FROM asset_lifecycle_event WHERE asset_id=$1 ORDER BY id DESC LIMIT 50`, id)
		})
		r.Get("/api/v1/operations/summary", func(w http.ResponseWriter, r *http.Request) { businessSummary(w, r, pool) })
		mountReports(r, pool)
		mountAccounts(r, pool)
	})
}
func listOperations(w http.ResponseWriter, r *http.Request, pool *pgxpool.Pool, kind string) {
	if _, ok := authorize(w, r, pool, operationPermission(kind, false)); !ok {
		return
	}
	if kind == "assignments" || kind == "allocations" {
		if _, ok := authorize(w, r, pool, "people.read"); !ok {
			return
		}
	}
	page, ok := agentsPage(w, r)
	if !ok {
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if len(q) > 120 {
		fail(w, r, 400, "INVALID_FILTER", "Search must be at most 120 bytes.")
		return
	}
	queries := map[string]string{
		"departments": `SELECT jsonb_build_object('id',id,'name',name,'code',code) FROM department WHERE strpos(lower(name||' '||code),lower($1))>0 ORDER BY name,id LIMIT 51 OFFSET $2`,
		"employees":   `SELECT jsonb_build_object('id',e.id,'name',e.name,'code',e.employee_number,'email',e.email,'active',e.active,'employmentType',e.employment_type,'departmentId',coalesce(d.id::text,''),'department',coalesce(d.name,'')) FROM employee e LEFT JOIN department d ON d.id=e.department_id WHERE strpos(lower(e.name||' '||e.employee_number),lower($1))>0 ORDER BY e.name,e.id LIMIT 51 OFFSET $2`,
		"licenses":    `SELECT jsonb_build_object('id',l.id,'product',l.product,'vendor',l.vendor,'reference',l.entitlement_reference,'seats',l.seats,'allocated',(SELECT count(*) FROM license_allocation WHERE license_id=l.id AND released_at IS NULL),'expiresOn',coalesce(to_char(l.expires_on,'YYYY-MM-DD'),''),'notes',l.notes) FROM software_license l WHERE strpos(lower(l.product||' '||l.vendor),lower($1))>0 ORDER BY l.product,l.id LIMIT 51 OFFSET $2`,
		"assignments": `SELECT jsonb_build_object('id',x.id,'asset',a.asset_number||' · '||a.name,'assetId',a.id,'employee',e.name,'employeeId',e.id,'assignedAt',x.assigned_at,'returnedAt',x.returned_at,'notes',x.notes) FROM asset_assignment x JOIN asset a ON a.id=x.asset_id JOIN employee e ON e.id=x.employee_id WHERE strpos(lower(a.asset_number||' '||a.name||' '||e.name),lower($1))>0 ORDER BY x.assigned_at DESC,x.id LIMIT 51 OFFSET $2`,
		"allocations": `SELECT jsonb_build_object('id',x.id,'product',l.product,'employee',e.name,'assignedAt',x.assigned_at,'releasedAt',x.released_at) FROM license_allocation x JOIN software_license l ON l.id=x.license_id JOIN employee e ON e.id=x.employee_id WHERE strpos(lower(l.product||' '||e.name),lower($1))>0 ORDER BY x.assigned_at DESC,x.id LIMIT 51 OFFSET $2`,
	}
	serveOperationRows(w, r, pool, queries[kind], q, (page-1)*50)
}
func writeOperation(w http.ResponseWriter, r *http.Request, pool *pgxpool.Pool, kind string, update bool) {
	user, ok := authorize(w, r, pool, operationPermission(kind, true))
	if !ok {
		return
	}
	if kind == "assignments" || kind == "allocations" {
		if _, ok := authorize(w, r, pool, "people.read"); !ok {
			return
		}
	}
	var input operationInput
	if !decode(w, r, &input) {
		return
	}
	for _, value := range []string{input.Name, input.Code, input.Email, input.Product, input.Vendor, input.Reference, input.Notes} {
		if strings.ContainsRune(value, 0) {
			fail(w, r, 422, "INVALID_RECORD", "Fields cannot contain null characters.")
			return
		}
	}
	input.Name = strings.TrimSpace(input.Name)
	input.Code = strings.TrimSpace(input.Code)
	input.Product = strings.TrimSpace(input.Product)
	id := chi.URLParam(r, "id")
	if update && !validOperationID(id) {
		fail(w, r, 400, "INVALID_ID", "Record identifier is invalid.")
		return
	}
	err := pgx.BeginFunc(r.Context(), pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), "SELECT id FROM organization WHERE id=cryol_organization_id() FOR UPDATE"); err != nil {
			return err
		}
		query := ""
		var args []any
		switch kind {
		case "departments":
			if input.Name == "" || len(input.Name) > 120 || input.Code == "" || len(input.Code) > 32 {
				return operationRule("Department name and code are required.")
			}
			if update {
				query = "UPDATE department SET name=$1,code=$2 WHERE id=$3 RETURNING id::text"
				args = []any{input.Name, input.Code, id}
			} else {
				query = "INSERT INTO department(name,code) VALUES($1,$2) RETURNING id::text"
				args = []any{input.Name, input.Code}
			}
		case "employees":
			if input.Name == "" || len(input.Name) > 160 || input.Code == "" || len(input.Code) > 64 || len(input.Email) > 254 {
				return operationRule("Check employee name, number and email.")
			}
			var department pgtype.UUID
			if input.DepartmentID != "" {
				if !validOperationID(input.DepartmentID) {
					return operationRule("Choose a valid department.")
				}
				if err := department.Scan(input.DepartmentID); err != nil {
					return err
				}
			}
			if input.EmploymentType == "" {
				input.EmploymentType = "employee"
			}
			if input.EmploymentType != "employee" && input.EmploymentType != "contractor" {
				return operationRule("Choose employee or contractor.")
			}
			active := true
			if input.Active != nil {
				active = *input.Active
			}
			if update {
				if _, err := tx.Exec(r.Context(), "SELECT id FROM employee WHERE id=$1 FOR UPDATE", id); err != nil {
					return err
				}
				if !active {
					var owned bool
					if err := tx.QueryRow(r.Context(), "SELECT EXISTS(SELECT 1 FROM asset_assignment WHERE employee_id=$1 AND returned_at IS NULL) OR EXISTS(SELECT 1 FROM license_allocation WHERE employee_id=$1 AND released_at IS NULL) OR EXISTS(SELECT 1 FROM work_order WHERE technician_id=$1 AND status NOT IN ('completed','cancelled'))", id).Scan(&owned); err != nil {
						return err
					}
					if owned {
						return operationRule("Return assets, release license seats and reassign open work orders before deactivating this employee.")
					}
				}
				query = "UPDATE employee SET name=$1,employee_number=$2,email=$3,department_id=$4,active=$5,employment_type=$7 WHERE id=$6 RETURNING id::text"
				args = []any{input.Name, input.Code, input.Email, department, active, id, input.EmploymentType}
			} else {
				query = "INSERT INTO employee(name,employee_number,email,department_id,active,employment_type) VALUES($1,$2,$3,$4,$5,$6) RETURNING id::text"
				args = []any{input.Name, input.Code, input.Email, department, active, input.EmploymentType}
			}
		case "licenses":
			expires, valid := optionalAssetDate(input.ExpiresOn)
			if input.Product == "" || len(input.Product) > 200 || len(input.Vendor) > 120 || len(input.Reference) > 200 || len(input.Notes) > 2000 || input.Seats < 1 || input.Seats > 1000000 || !valid {
				return operationRule("Check license product, seat count and expiry date.")
			}
			if update {
				var capacity, used int
				if err := tx.QueryRow(r.Context(), "SELECT seats FROM software_license WHERE id=$1 FOR UPDATE", id).Scan(&capacity); err != nil {
					return err
				}
				if err := tx.QueryRow(r.Context(), "SELECT count(*) FROM license_allocation WHERE license_id=$1 AND released_at IS NULL", id).Scan(&used); err != nil {
					return err
				}
				if input.Seats < used {
					return operationRule("Release seats before reducing entitlement capacity.")
				}
				query = "UPDATE software_license SET product=$1,vendor=$2,entitlement_reference=$3,seats=$4,expires_on=$5,notes=$6 WHERE id=$7 RETURNING id::text"
				args = []any{input.Product, input.Vendor, input.Reference, input.Seats, expires, input.Notes, id}
			} else {
				query = "INSERT INTO software_license(product,vendor,entitlement_reference,seats,expires_on,notes) VALUES($1,$2,$3,$4,$5,$6) RETURNING id::text"
				args = []any{input.Product, input.Vendor, input.Reference, input.Seats, expires, input.Notes}
			}
		case "assignments", "allocations":
			if len(input.Notes) > 1000 {
				return operationRule("Notes must be at most 1000 bytes.")
			}
			if update {
				if kind == "assignments" {
					var asset string
					if err := tx.QueryRow(r.Context(), "SELECT asset_id::text FROM asset_assignment WHERE id=$1", id).Scan(&asset); err != nil {
						return err
					}
					if _, err := tx.Exec(r.Context(), "SELECT id FROM asset WHERE id=$1 FOR UPDATE", asset); err != nil {
						return err
					}
					query = "UPDATE asset_assignment SET returned_at=now() WHERE id=$1 AND returned_at IS NULL RETURNING id::text"
					args = []any{id}
					changed, err := tx.Exec(r.Context(), "UPDATE asset SET lifecycle_state='available',revision=revision+1 WHERE id=$1 AND lifecycle_state='in_use'", asset)
					if err != nil {
						return err
					}
					if changed.RowsAffected() > 0 {
						if _, err := tx.Exec(r.Context(), "INSERT INTO asset_lifecycle_event(asset_id,actor_id,previous_state,state,reason) VALUES($1,$2,'in_use','available','Recorded return')", asset, user.ID); err != nil {
							return err
						}
					}
				} else {
					query = "UPDATE license_allocation SET released_at=now() WHERE id=$1 AND released_at IS NULL RETURNING id::text"
					args = []any{id}
				}
			} else {
				if !validOperationID(input.EmployeeID) {
					return operationRule("Choose an employee.")
				}
				var active bool
				if err := tx.QueryRow(r.Context(), "SELECT active FROM employee WHERE id=$1 FOR SHARE", input.EmployeeID).Scan(&active); err != nil {
					return err
				}
				if !active {
					return operationRule("Only active employees can receive assets or license seats.")
				}
				if kind == "assignments" {
					if !validOperationID(input.AssetID) {
						return operationRule("Choose an asset.")
					}
					var available bool
					if err := tx.QueryRow(r.Context(), "SELECT archived_at IS NULL AND lifecycle_state='available' FROM asset WHERE id=$1 FOR UPDATE", input.AssetID).Scan(&available); err != nil {
						return err
					}
					if !available {
						return operationRule("Only available, active assets can be assigned.")
					}
					query = "INSERT INTO asset_assignment(asset_id,employee_id,notes) VALUES($1,$2,$3) RETURNING id::text"
					args = []any{input.AssetID, input.EmployeeID, input.Notes}
					if _, err := tx.Exec(r.Context(), "UPDATE asset SET lifecycle_state='in_use',revision=revision+1 WHERE id=$1", input.AssetID); err != nil {
						return err
					}
					if _, err := tx.Exec(r.Context(), "INSERT INTO asset_lifecycle_event(asset_id,actor_id,previous_state,state,reason) VALUES($1,$2,'available','in_use',$3)", input.AssetID, user.ID, "Assigned to employee "+input.EmployeeID); err != nil {
						return err
					}
				} else {
					if !validOperationID(input.LicenseID) {
						return operationRule("Choose a license.")
					}
					var seats, used int
					if err := tx.QueryRow(r.Context(), "SELECT seats FROM software_license WHERE id=$1 AND (expires_on IS NULL OR expires_on>=current_date) FOR UPDATE", input.LicenseID).Scan(&seats); err != nil {
						return err
					}
					if err := tx.QueryRow(r.Context(), "SELECT count(*) FROM license_allocation WHERE license_id=$1 AND released_at IS NULL", input.LicenseID).Scan(&used); err != nil {
						return err
					}
					if used >= seats {
						return operationRule("No license seats are available.")
					}
					query = "INSERT INTO license_allocation(license_id,employee_id) VALUES($1,$2) RETURNING id::text"
					args = []any{input.LicenseID, input.EmployeeID}
				}
			}
		}
		if err := tx.QueryRow(r.Context(), query, args...).Scan(&id); err != nil {
			return err
		}
		_, err := tx.Exec(r.Context(), "INSERT INTO audit_log(actor_id,event) VALUES($1,$2)", user.ID, "operations."+kind+".saved:"+id)
		return err
	})
	if err != nil {
		operationFailure(w, r, err)
		return
	}
	reply(w, 200, map[string]string{"status": "saved", "id": id})
}
func changeLifecycle(w http.ResponseWriter, r *http.Request, pool *pgxpool.Pool) {
	user, ok := authorize(w, r, pool, "assets.update")
	if !ok {
		return
	}
	id := chi.URLParam(r, "id")
	if !validOperationID(id) {
		fail(w, r, 400, "INVALID_ID", "Asset identifier is invalid.")
		return
	}
	var input operationInput
	if !decode(w, r, &input) {
		return
	}
	if input.State == "disposed" && !user.Can("assets.archive") {
		fail(w, r, 403, "DISPOSAL_ACCESS_DENIED", "Asset disposal requires archive permission.")
		return
	}
	if strings.TrimSpace(input.Notes) == "" || len(input.Notes) > 1000 {
		fail(w, r, 422, "REASON_REQUIRED", "Enter a lifecycle reason of at most 1000 bytes.")
		return
	}
	err := pgx.BeginFunc(r.Context(), pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), "SELECT id FROM organization WHERE id=cryol_organization_id() FOR UPDATE"); err != nil {
			return err
		}
		var previous string
		if err := tx.QueryRow(r.Context(), "SELECT lifecycle_state FROM asset WHERE id=$1 AND archived_at IS NULL FOR UPDATE", id).Scan(&previous); err != nil {
			return err
		}
		allowed := map[string][]string{"available": {"maintenance", "retired"}, "in_use": {"maintenance", "retired"}, "maintenance": {"available", "in_use", "retired"}, "retired": {"available", "disposed"}}
		valid := false
		for _, state := range allowed[previous] {
			if state == input.State {
				valid = true
			}
		}
		if !valid {
			return operationRule("This lifecycle transition is not allowed. Assignment and return control the in-use state.")
		}
		var assigned bool
		if err := tx.QueryRow(r.Context(), "SELECT EXISTS(SELECT 1 FROM asset_assignment WHERE asset_id=$1 AND returned_at IS NULL)", id).Scan(&assigned); err != nil {
			return err
		}
		if (input.State == "available" && assigned) || (input.State == "in_use" && !assigned) {
			return operationRule("Return or assign the asset before changing its ownership state.")
		}
		if input.State == "retired" || input.State == "disposed" {
			var open bool
			if err := tx.QueryRow(r.Context(), "SELECT EXISTS(SELECT 1 FROM work_order WHERE asset_id=$1 AND status NOT IN ('completed','cancelled'))", id).Scan(&open); err != nil {
				return err
			}
			if open {
				return operationRule("Complete or cancel open work orders before retiring this asset.")
			}
		}
		if input.State == "retired" || input.State == "disposed" {
			if _, err := tx.Exec(r.Context(), "UPDATE maintenance_plan SET enabled=false WHERE asset_id=$1", id); err != nil {
				return err
			}
		}
		if input.State == "retired" {
			if _, err := tx.Exec(r.Context(), "UPDATE asset_assignment SET returned_at=now() WHERE asset_id=$1 AND returned_at IS NULL", id); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(r.Context(), "UPDATE asset SET lifecycle_state=$2,revision=revision+1 WHERE id=$1", id, input.State); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), "INSERT INTO asset_lifecycle_event(asset_id,actor_id,previous_state,state,reason) VALUES($1,$2,$3,$4,$5)", id, user.ID, previous, input.State, input.Notes); err != nil {
			return err
		}
		_, err := tx.Exec(r.Context(), "INSERT INTO audit_log(actor_id,event) VALUES($1,$2)", user.ID, "asset.lifecycle:"+id)
		return err
	})
	if err != nil {
		operationFailure(w, r, err)
		return
	}
	reply(w, 200, map[string]string{"status": "saved"})
}

func businessSummary(w http.ResponseWriter, r *http.Request, pool *pgxpool.Pool) {
	user, ok := authorize(w, r, pool, "")
	if !ok {
		return
	}
	if !user.Can("people.read") && !user.Can("licenses.read") && !user.Can("assets.read") {
		fail(w, r, 403, "ACCESS_DENIED", "No business summary modules are enabled.")
		return
	}
	result := map[string]int64{}
	if user.Can("people.read") {
		var employees, active, departments int64
		if err := pool.QueryRow(r.Context(), "SELECT count(*),count(*) FILTER(WHERE active),(SELECT count(*) FROM department) FROM employee").Scan(&employees, &active, &departments); err != nil {
			operationFailure(w, r, err)
			return
		}
		result["employees"] = employees
		result["activeEmployees"] = active
		result["departments"] = departments
	}
	if user.Can("licenses.read") {
		var licenses, seats, allocated, expired, due int64
		if err := pool.QueryRow(r.Context(), `SELECT count(*),coalesce(sum(seats),0),
(SELECT count(*) FROM license_allocation WHERE released_at IS NULL),
count(*) FILTER(WHERE expires_on<current_date),
count(*) FILTER(WHERE expires_on BETWEEN current_date AND current_date+30) FROM software_license`).Scan(&licenses, &seats, &allocated, &expired, &due); err != nil {
			operationFailure(w, r, err)
			return
		}
		result["licenses"] = licenses
		result["purchasedSeats"] = seats
		result["allocatedSeats"] = allocated
		result["expiredLicenses"] = expired
		result["renewalsDue"] = due
	}
	if user.Can("assets.read") {
		var assigned int64
		if err := pool.QueryRow(r.Context(), "SELECT count(*) FROM asset_assignment WHERE returned_at IS NULL").Scan(&assigned); err != nil {
			operationFailure(w, r, err)
			return
		}
		result["assignedAssets"] = assigned
	}
	reply(w, 200, result)
}
