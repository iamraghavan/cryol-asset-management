package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/cryol/cryol-asset-management/apps/server/internal/database/dbsql"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type maintenanceInput struct {
	Name, Code, ParentID, AssetID, PartID, LocationID, TechnicianID, EmployeeID, Skill, Certificate, ExpiresOn string
	Title, Kind, Priority, Status, RequiredSkill, DueAt, Notes, Currency, WarrantyUntil, SKU                   string
	StockID, DestinationStockID, WorkOrderID, Reason, IdempotencyKey, Metric, Unit, Direction, ObservedAt      string
	AcquisitionCost, UnitCost, ActualCost, LaborHours                                                          string
	Specifications                                                                                             map[string]string
	Revision, IntervalHours, ReorderLevel, Delta                                                               int
	Storeroom, Critical, Enabled                                                                               bool
	Threshold                                                                                                  *float64
	Value                                                                                                      *float64
}

var moneyPattern = regexp.MustCompile(`^(0|[1-9][0-9]{0,13})(\.[0-9]{1,2})?$`)
var skillPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._:-]{0,63}$`)

func MountMaintenance(r chi.Router, pool *pgxpool.Pool) {
	r.Group(func(r chi.Router) {
		r.Use(http.NewCrossOriginProtection().Handler)
		r.Get("/api/v1/maintenance/work-orders/{id}/history", func(w http.ResponseWriter, r *http.Request) {
			if _, ok := authorize(w, r, pool, "maintenance.read"); !ok {
				return
			}
			id := chi.URLParam(r, "id")
			if !validOperationID(id) {
				fail(w, r, 400, "INVALID_ID", "Invalid work order identifier.")
				return
			}
			serveOperationRows(w, r, pool, `SELECT jsonb_build_object('id',e.id,'previousStatus',e.previous_status,'status',e.status,'notes',e.notes,'actor',coalesce(u.username,'Automation'),'occurredAt',e.occurred_at)
 FROM work_order_event e LEFT JOIN app_user u ON u.id=e.actor_id WHERE e.work_order_id=$1 ORDER BY e.id DESC LIMIT 50`, id)
		})
		r.Get("/api/v1/maintenance/summary", func(w http.ResponseWriter, r *http.Request) {
			if _, ok := authorize(w, r, pool, "maintenance.read"); !ok {
				return
			}
			summary, err := dbsql.New(pool).MaintenanceSummary(r.Context())
			if err != nil {
				operationFailure(w, r, err)
				return
			}
			reply(w, 200, json.RawMessage(summary))
		})
		for _, kind := range []string{"locations", "qualifications", "asset-details", "work-orders", "parts", "stock", "plans", "notifications", "movements", "jobs"} {
			r.Get("/api/v1/maintenance/"+kind, func(w http.ResponseWriter, r *http.Request) { listMaintenance(w, r, pool, kind) })
			if kind != "notifications" && kind != "movements" && kind != "jobs" {
				r.Post("/api/v1/maintenance/"+kind, func(w http.ResponseWriter, r *http.Request) { writeMaintenance(w, r, pool, kind, false) })
				r.Put("/api/v1/maintenance/"+kind+"/{id}", func(w http.ResponseWriter, r *http.Request) { writeMaintenance(w, r, pool, kind, true) })
			}
		}
		r.Post("/api/v1/maintenance/jobs/{id}/retry", func(w http.ResponseWriter, r *http.Request) {
			user, ok := authorize(w, r, pool, "maintenance.manage")
			if !ok {
				return
			}
			id := chi.URLParam(r, "id")
			if !validOperationID(id) {
				fail(w, r, 400, "INVALID_ID", "Invalid event identifier.")
				return
			}
			tag, err := pool.Exec(r.Context(), `WITH retried AS(UPDATE domain_outbox SET state='pending',last_error='' WHERE id=$1 AND state='failed' RETURNING id)
 INSERT INTO audit_log(actor_id,event) SELECT $2,'maintenance.job.retried:'||id::text FROM retried`, id, user.ID)
			if err != nil {
				operationFailure(w, r, err)
				return
			}
			if tag.RowsAffected() == 0 {
				fail(w, r, 409, "RETRY_UNAVAILABLE", "Only a failed job can be retried.")
				return
			}
			reply(w, 200, map[string]string{"status": "pending"})
		})
		r.Post("/api/v1/maintenance/movements", func(w http.ResponseWriter, r *http.Request) { writeMaintenance(w, r, pool, "movements", false) })
		r.Post("/api/v1/maintenance/plans/{id}/readings", func(w http.ResponseWriter, r *http.Request) { writeMaintenance(w, r, pool, "readings", true) })
		r.Put("/api/v1/maintenance/notifications/{id}", func(w http.ResponseWriter, r *http.Request) { writeMaintenance(w, r, pool, "notifications", true) })
	})
}

func listMaintenance(w http.ResponseWriter, r *http.Request, pool *pgxpool.Pool, kind string) {
	if _, ok := authorize(w, r, pool, "maintenance.read"); !ok {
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
	queries := map[string]string{
		"jobs":           `SELECT jsonb_build_object('id',id,'kind',kind,'state',state,'createdAt',created_at,'attempts',attempts,'lastError',last_error) FROM domain_outbox WHERE strpos(lower(kind||' '||state),lower($1))>0 ORDER BY created_at DESC,id LIMIT 51 OFFSET $2`,
		"locations":      `SELECT jsonb_build_object('id',id,'code',code,'name',name,'parentId',coalesce(parent_id::text,''),'storeroom',storeroom) FROM maintenance_location WHERE strpos(lower(name||' '||code),lower($1))>0 ORDER BY code,id LIMIT 51 OFFSET $2`,
		"qualifications": `SELECT jsonb_build_object('id',q.id,'employeeId',e.id,'employee',e.name,'skill',skill,'certificate',certificate,'expiresOn',coalesce(to_char(expires_on,'YYYY-MM-DD'),'')) FROM labor_qualification q JOIN employee e ON e.id=q.employee_id WHERE strpos(lower(e.name||' '||skill),lower($1))>0 ORDER BY e.name,skill,q.id LIMIT 51 OFFSET $2`,
		"asset-details":  `SELECT jsonb_build_object('id',a.id,'assetId',a.id,'asset',a.asset_number||' · '||a.name,'parentId',coalesce(m.parent_asset_id::text,''),'locationId',coalesce(m.location_id::text,''),'technicianId',coalesce(m.technician_id::text,''),'acquisitionCost',m.acquisition_cost::text,'currency',m.currency,'warrantyUntil',coalesce(to_char(m.warranty_until,'YYYY-MM-DD'),''),'specifications',m.specifications) FROM asset_maintenance m JOIN asset a ON a.id=m.asset_id WHERE strpos(lower(a.name||' '||a.asset_number),lower($1))>0 ORDER BY a.asset_number LIMIT 51 OFFSET $2`,
		"work-orders":    `SELECT jsonb_build_object('id',w.id,'number',w.number,'assetId',w.asset_id,'asset',a.asset_number,'title',w.title,'kind',w.kind,'priority',w.priority,'status',w.status,'technicianId',coalesce(w.technician_id::text,''),'requiredSkill',w.required_skill,'dueAt',coalesce(to_char(w.due_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS"Z"'),''),'notes',w.completion_notes,'laborHours',w.labor_hours::text,'actualCost',w.actual_cost::text,'currency',w.currency,'revision',w.revision) FROM work_order w JOIN asset a ON a.id=w.asset_id WHERE strpos(lower(w.title||' '||a.asset_number||' '||w.status),lower($1))>0 ORDER BY w.created_at DESC,w.id LIMIT 51 OFFSET $2`,
		"parts":          `SELECT jsonb_build_object('id',id,'sku',sku,'name',name,'critical',critical,'unitCost',unit_cost::text,'currency',currency) FROM spare_part WHERE strpos(lower(name||' '||sku),lower($1))>0 ORDER BY sku,id LIMIT 51 OFFSET $2`,
		"stock":          `SELECT jsonb_build_object('id',s.id,'partId',p.id,'sku',p.sku,'name',p.name,'critical',p.critical,'locationId',l.id,'location',l.name,'quantity',s.quantity,'reorderLevel',s.reorder_level,'low',s.quantity<=s.reorder_level) FROM spare_stock s JOIN spare_part p ON p.id=s.part_id JOIN maintenance_location l ON l.id=s.location_id WHERE strpos(lower(p.name||' '||p.sku||' '||l.name),lower($1))>0 ORDER BY p.sku,l.name,s.id LIMIT 51 OFFSET $2`,
		"plans":          `SELECT jsonb_build_object('id',p.id,'assetId',p.asset_id,'asset',a.asset_number,'title',p.title,'intervalHours',p.interval_hours,'dueAt',to_char(p.next_due_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS"Z"'),'requiredSkill',p.required_skill,'metric',p.metric,'threshold',p.threshold,'direction',p.threshold_direction,'unit',p.unit,'enabled',p.enabled) FROM maintenance_plan p JOIN asset a ON a.id=p.asset_id WHERE strpos(lower(p.title||' '||a.asset_number),lower($1))>0 ORDER BY p.next_due_at,p.id LIMIT 51 OFFSET $2`,
		"notifications":  `SELECT jsonb_build_object('id',id,'title',title,'createdAt',created_at,'readAt',read_at) FROM maintenance_notification WHERE strpos(lower(title),lower($1))>0 ORDER BY created_at DESC,id LIMIT 51 OFFSET $2`,
		"movements":      `SELECT jsonb_build_object('id',m.id,'sku',p.sku,'location',l.name,'delta',m.delta,'reason',m.reason,'unitCost',m.unit_cost::text,'currency',m.currency,'occurredAt',m.occurred_at) FROM stock_movement m JOIN spare_stock s ON s.id=m.stock_id JOIN spare_part p ON p.id=s.part_id JOIN maintenance_location l ON l.id=s.location_id WHERE strpos(lower(p.sku||' '||m.reason),lower($1))>0 ORDER BY m.occurred_at DESC,m.id LIMIT 51 OFFSET $2`,
	}
	serveOperationRows(w, r, pool, queries[kind], q, (page-1)*50)
}

func writeMaintenance(w http.ResponseWriter, r *http.Request, pool *pgxpool.Pool, kind string, update bool) {
	permission := "maintenance.manage"
	if kind == "readings" {
		permission = "conditions.write"
	}
	if kind == "stock" || kind == "movements" || kind == "parts" {
		permission = "stock.manage"
	}
	user, ok := authorize(w, r, pool, permission)
	if !ok {
		return
	}
	var in maintenanceInput
	if !decode(w, r, &in) {
		return
	}
	id := chi.URLParam(r, "id")
	if update && !validOperationID(id) {
		fail(w, r, 400, "INVALID_ID", "Invalid record identifier.")
		return
	}
	for _, value := range []string{in.Name, in.Code, in.Title, in.Notes, in.Reason, in.Certificate, in.SKU, in.Metric, in.Unit} {
		if len(value) > 4000 || strings.ContainsRune(value, 0) {
			fail(w, r, 422, "INVALID_RECORD", "A field is too long or contains invalid characters.")
			return
		}
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Title = strings.TrimSpace(in.Title)
	for _, value := range []string{in.ParentID, in.AssetID, in.PartID, in.LocationID, in.TechnicianID, in.EmployeeID, in.StockID, in.DestinationStockID, in.WorkOrderID} {
		if value != "" && !validOperationID(value) {
			fail(w, r, 422, "INVALID_REFERENCE", "Select a valid related record.")
			return
		}
	}
	if in.Currency == "" {
		in.Currency = "USD"
	}
	if !currencyFormat.MatchString(in.Currency) {
		fail(w, r, 422, "INVALID_CURRENCY", "Use a three-letter currency code.")
		return
	}
	for _, value := range []*string{&in.AcquisitionCost, &in.UnitCost, &in.ActualCost, &in.LaborHours} {
		if *value == "" {
			*value = "0"
		}
		if !moneyPattern.MatchString(*value) {
			fail(w, r, 422, "INVALID_AMOUNT", "Use a nonnegative amount with at most two decimal places.")
			return
		}
	}
	if (in.Skill != "" && !skillPattern.MatchString(in.Skill)) || (in.RequiredSkill != "" && !skillPattern.MatchString(in.RequiredSkill)) {
		fail(w, r, 422, "INVALID_SKILL", "Use a lowercase skill code up to 64 characters.")
		return
	}
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT set_config('cryol.actor_id',$1,true)", user.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "SELECT id FROM organization WHERE id=cryol_organization_id() FOR UPDATE"); err != nil {
			return err
		}
		nullable := func(value string) any {
			if value == "" {
				return nil
			}
			return value
		}
		save := func(query string, args ...any) error { return tx.QueryRow(ctx, query, args...).Scan(&id) }
		switch kind {
		case "locations":
			if update && !in.Storeroom {
				var stocked bool
				if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM spare_stock WHERE location_id=$1)", id).Scan(&stocked); err != nil {
					return err
				}
				if stocked {
					return operationRule("A location with stock records must remain a storeroom.")
				}
			}
			if in.Code == "" || in.Name == "" {
				return operationRule("Location code and name are required.")
			}
			if update && in.ParentID != "" {
				var cycle bool
				if err := tx.QueryRow(ctx, `WITH RECURSIVE ancestors AS (SELECT id,parent_id FROM maintenance_location WHERE id=$1 UNION SELECT l.id,l.parent_id FROM maintenance_location l JOIN ancestors a ON l.id=a.parent_id) SELECT EXISTS(SELECT 1 FROM ancestors WHERE id=$2)`, in.ParentID, id).Scan(&cycle); err != nil {
					return err
				}
				if cycle {
					return operationRule("A location cannot contain itself.")
				}
			}
			if update {
				if err := save("UPDATE maintenance_location SET code=$2,name=$3,parent_id=$4,storeroom=$5 WHERE id=$1 RETURNING id::text", id, in.Code, in.Name, nullable(in.ParentID), in.Storeroom); err != nil {
					return err
				}
			} else {
				if err := save("INSERT INTO maintenance_location(code,name,parent_id,storeroom) VALUES($1,$2,$3,$4) RETURNING id::text", in.Code, in.Name, nullable(in.ParentID), in.Storeroom); err != nil {
					return err
				}
			}
		case "qualifications":
			if in.EmployeeID == "" || in.Skill == "" {
				return operationRule("Employee and skill are required.")
			}
			date, valid := optionalAssetDate(in.ExpiresOn)
			if !valid {
				return operationRule("Enter a valid qualification expiry date.")
			}
			if update {
				if err := save("UPDATE labor_qualification SET employee_id=$2,skill=$3,certificate=$4,expires_on=$5 WHERE id=$1 RETURNING id::text", id, in.EmployeeID, in.Skill, in.Certificate, date); err != nil {
					return err
				}
			} else {
				if err := save("INSERT INTO labor_qualification(employee_id,skill,certificate,expires_on) VALUES($1,$2,$3,$4) RETURNING id::text", in.EmployeeID, in.Skill, in.Certificate, date); err != nil {
					return err
				}
			}
		case "asset-details":
			if update && in.AssetID != id {
				return operationRule("Asset identifier cannot change.")
			}
			if in.AssetID == "" || len(in.Specifications) > 32 {
				return operationRule("Select an asset and provide at most 32 specifications.")
			}
			for key, value := range in.Specifications {
				if len(key) > 80 || len(value) > 500 || strings.ContainsRune(key+value, 0) {
					return operationRule("Check specification names and values.")
				}
			}
			if in.ParentID != "" {
				var cycle bool
				if err := tx.QueryRow(ctx, `WITH RECURSIVE ancestors AS (SELECT $1::uuid id UNION SELECT m.parent_asset_id FROM asset_maintenance m JOIN ancestors a ON m.asset_id=a.id WHERE m.parent_asset_id IS NOT NULL) SELECT EXISTS(SELECT 1 FROM ancestors WHERE id=$2)`, in.ParentID, in.AssetID).Scan(&cycle); err != nil {
					return err
				}
				if cycle {
					return operationRule("An asset hierarchy cannot contain a cycle.")
				}
			}
			date, valid := optionalAssetDate(in.WarrantyUntil)
			if !valid {
				return operationRule("Enter a valid warranty date.")
			}
			specs := in.Specifications
			if specs == nil {
				specs = map[string]string{}
			}
			raw, _ := json.Marshal(specs)
			if err := save(`INSERT INTO asset_maintenance(asset_id,parent_asset_id,location_id,technician_id,acquisition_cost,currency,warranty_until,specifications) VALUES($1,$2,$3,$4,$5,$6,$7,$8)
 ON CONFLICT(organization_id,asset_id) DO UPDATE SET parent_asset_id=excluded.parent_asset_id,location_id=excluded.location_id,technician_id=excluded.technician_id,acquisition_cost=excluded.acquisition_cost,currency=excluded.currency,warranty_until=excluded.warranty_until,specifications=excluded.specifications RETURNING asset_id::text`, in.AssetID, nullable(in.ParentID), nullable(in.LocationID), nullable(in.TechnicianID), in.AcquisitionCost, in.Currency, date, raw); err != nil {
				return err
			}
		case "parts":
			if in.SKU == "" || in.Name == "" {
				return operationRule("Part SKU and name are required.")
			}
			if update {
				if err := save("UPDATE spare_part SET sku=$2,name=$3,critical=$4,unit_cost=$5,currency=$6 WHERE id=$1 RETURNING id::text", id, in.SKU, in.Name, in.Critical, in.UnitCost, in.Currency); err != nil {
					return err
				}
			} else {
				if err := save("INSERT INTO spare_part(sku,name,critical,unit_cost,currency) VALUES($1,$2,$3,$4,$5) RETURNING id::text", in.SKU, in.Name, in.Critical, in.UnitCost, in.Currency); err != nil {
					return err
				}
			}
		case "stock":
			// Quantities can change only through movements.
			if in.ReorderLevel < 0 {
				return operationRule("Reorder level cannot be negative.")
			}
			if update {
				if err := save("UPDATE spare_stock SET reorder_level=$2 WHERE id=$1 RETURNING id::text", id, in.ReorderLevel); err != nil {
					return err
				}
			} else {
				var storeroom bool
				if err := tx.QueryRow(ctx, "SELECT storeroom FROM maintenance_location WHERE id=$1", in.LocationID).Scan(&storeroom); err != nil {
					return err
				}
				if !storeroom {
					return operationRule("Select a storeroom location.")
				}
				if err := save("INSERT INTO spare_stock(part_id,location_id,reorder_level) VALUES($1,$2,$3) RETURNING id::text", in.PartID, in.LocationID, in.ReorderLevel); err != nil {
					return err
				}
			}
		case "work-orders":
			if err := writeWorkOrder(ctx, tx, &id, in, update); err != nil {
				return err
			}
		case "plans":
			if in.AssetID == "" || in.Title == "" || in.IntervalHours < 1 || in.IntervalHours > 87600 || (in.Metric == "" && in.Threshold != nil) || (in.Metric != "" && (in.Threshold == nil || math.IsNaN(*in.Threshold) || math.IsInf(*in.Threshold, 0))) {
				return operationRule("Check the asset, title, interval and optional condition threshold.")
			}
			due, err := time.Parse(time.RFC3339, in.DueAt)
			if err != nil {
				return operationRule("Enter a valid next due timestamp.")
			}
			if in.Direction == "" {
				in.Direction = "above"
			}
			if in.Direction != "above" && in.Direction != "below" {
				return operationRule("Choose above or below.")
			}
			if update {
				if err := save("UPDATE maintenance_plan SET asset_id=$2,title=$3,interval_hours=$4,next_due_at=$5,required_skill=$6,metric=$7,threshold=$8,threshold_direction=$9,unit=$10,enabled=$11 WHERE id=$1 RETURNING id::text", id, in.AssetID, in.Title, in.IntervalHours, due, in.RequiredSkill, in.Metric, in.Threshold, in.Direction, in.Unit, in.Enabled); err != nil {
					return err
				}
			} else {
				if err := save("INSERT INTO maintenance_plan(asset_id,title,interval_hours,next_due_at,required_skill,metric,threshold,threshold_direction,unit,enabled) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING id::text", in.AssetID, in.Title, in.IntervalHours, due, in.RequiredSkill, in.Metric, in.Threshold, in.Direction, in.Unit, in.Enabled); err != nil {
					return err
				}
			}
		case "movements":
			if err := writeStockMovement(ctx, tx, &id, in, user.ID); err != nil {
				return err
			}
		case "readings":
			if err := writeConditionReading(ctx, tx, id, in); err != nil {
				return err
			}
		case "notifications":
			if err := save("UPDATE maintenance_notification SET read_at=coalesce(read_at,now()) WHERE id=$1 RETURNING id::text", id); err != nil {
				return err
			}
		default:
			return errors.New("unsupported maintenance operation")
		}
		_, err := tx.Exec(ctx, "INSERT INTO audit_log(actor_id,event) VALUES($1,$2)", user.ID, "maintenance."+kind+".saved:"+id)
		return err
	})
	if err != nil {
		operationFailure(w, r, err)
		return
	}
	reply(w, 200, map[string]string{"id": id, "status": "saved"})
}

func writeWorkOrder(ctx context.Context, tx pgx.Tx, id *string, in maintenanceInput, update bool) error {
	allowedKinds := map[string]bool{"planned": true, "unplanned": true, "reactive": true, "corrective": true}
	if in.Title == "" || in.AssetID == "" || !allowedKinds[in.Kind] {
		return operationRule("Select an asset, work type and title.")
	}
	if in.Priority == "" {
		in.Priority = "normal"
	}
	if in.Priority != "low" && in.Priority != "normal" && in.Priority != "high" && in.Priority != "critical" {
		return operationRule("Choose a valid priority.")
	}
	if in.Status == "" {
		in.Status = "open"
	}
	var eligible bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM asset WHERE id=$1 AND archived_at IS NULL AND lifecycle_state NOT IN ('retired','disposed'))", in.AssetID).Scan(&eligible); err != nil {
		return err
	}
	if !eligible {
		return operationRule("Select an active asset.")
	}
	if in.TechnicianID != "" {
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM employee e WHERE id=$1 AND active AND ($2='' OR EXISTS(SELECT 1 FROM labor_qualification q WHERE q.employee_id=e.id AND q.skill=$2 AND (q.expires_on IS NULL OR q.expires_on>=current_date))))`, in.TechnicianID, in.RequiredSkill).Scan(&eligible); err != nil {
			return err
		}
		if !eligible {
			return operationRule("Technician is inactive or lacks a current required qualification.")
		}
	}
	if (in.Status == "assigned" || in.Status == "in_progress" || in.Status == "completed") && in.TechnicianID == "" {
		return operationRule("Assign a qualified technician first.")
	}
	var due any
	if in.DueAt != "" {
		value, err := time.Parse(time.RFC3339, in.DueAt)
		if err != nil {
			return operationRule("Enter a valid due timestamp.")
		}
		due = value
	}
	if !update {
		if in.Status != "open" {
			return operationRule("Create the work order in open status before advancing it.")
		}
		return tx.QueryRow(ctx, `WITH number AS(UPDATE organization SET work_order_counter=work_order_counter+1 WHERE id=cryol_organization_id() RETURNING work_order_counter)
 INSERT INTO work_order(number,asset_id,title,kind,priority,technician_id,required_skill,due_at,currency)
 SELECT work_order_counter,$1,$2,$3,$4,nullif($5,'')::uuid,$6,$7,$8 FROM number RETURNING id::text`, in.AssetID, in.Title, in.Kind, in.Priority, in.TechnicianID, in.RequiredSkill, due, in.Currency).Scan(id)
	}
	var current string
	var revision int
	if err := tx.QueryRow(ctx, "SELECT status,revision FROM work_order WHERE id=$1 FOR UPDATE", *id).Scan(&current, &revision); err != nil {
		return err
	}
	if revision != in.Revision {
		return operationRule("Work order changed. Refresh before saving.")
	}
	transitions := map[string]map[string]bool{
		"open":        {"open": true, "assigned": true, "in_progress": true, "cancelled": true},
		"assigned":    {"assigned": true, "in_progress": true, "on_hold": true, "cancelled": true},
		"in_progress": {"in_progress": true, "on_hold": true, "completed": true, "cancelled": true},
		"on_hold":     {"on_hold": true, "assigned": true, "in_progress": true, "cancelled": true},
	}
	if !transitions[current][in.Status] {
		return operationRule("This status transition is unavailable. Completed and cancelled orders are retained unchanged.")
	}
	if in.Status == "completed" && strings.TrimSpace(in.Notes) == "" {
		return operationRule("Completion notes are required.")
	}
	_, err := tx.Exec(ctx, `UPDATE work_order SET asset_id=$2,title=$3,kind=$4,priority=$5,status=$6,technician_id=nullif($7,'')::uuid,required_skill=$8,due_at=$9,
 started_at=CASE WHEN $6='in_progress' THEN coalesce(started_at,now()) ELSE started_at END,
 completed_at=CASE WHEN $6='completed' THEN now() ELSE NULL END,completion_notes=$10,labor_hours=$11,actual_cost=$12,currency=$13,revision=revision+1 WHERE id=$1`,
		*id, in.AssetID, in.Title, in.Kind, in.Priority, in.Status, in.TechnicianID, in.RequiredSkill, due, in.Notes, in.LaborHours, in.ActualCost, in.Currency)
	return err
}

func writeStockMovement(ctx context.Context, tx pgx.Tx, id *string, in maintenanceInput, actor string) error {
	if !validOperationID(in.IdempotencyKey) || in.StockID == "" || in.Delta == 0 || in.Delta > 1000000 || in.Delta < -1000000 || strings.TrimSpace(in.Reason) == "" {
		return operationRule("Provide a movement UUID, stock record, nonzero quantity up to one million and a reason.")
	}
	*id = in.IdempotencyKey
	encoded, _ := json.Marshal(in)
	digest := sha256.Sum256(encoded)
	var previous []byte
	err := tx.QueryRow(ctx, "SELECT request_digest FROM stock_movement WHERE id=$1", *id).Scan(&previous)
	if err == nil {
		if bytes.Equal(previous, digest[:]) {
			return nil
		}
		return operationRule("This movement UUID was already used for different details.")
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	var quantity int
	var part, cost, currency string
	if err := tx.QueryRow(ctx, `SELECT s.quantity,p.id::text,p.unit_cost::text,p.currency FROM spare_stock s JOIN spare_part p ON p.id=s.part_id WHERE s.id=$1 FOR UPDATE OF s`, in.StockID).Scan(&quantity, &part, &cost, &currency); err != nil {
		return err
	}
	if quantity+in.Delta < 0 {
		return operationRule("Insufficient stock. Negative balances are not permitted.")
	}
	var destination any
	if in.DestinationStockID != "" {
		if in.Delta >= 0 || in.DestinationStockID == in.StockID || in.WorkOrderID != "" {
			return operationRule("Transfers require a negative source quantity and a different destination stock record.")
		}
		var same bool
		if err := tx.QueryRow(ctx, "SELECT part_id=$2::uuid FROM spare_stock WHERE id=$1 FOR UPDATE", in.DestinationStockID, part).Scan(&same); err != nil {
			return err
		}
		if !same {
			return operationRule("A transfer must use the same part at both storerooms.")
		}
		if _, err := tx.Exec(ctx, "UPDATE spare_stock SET quantity=quantity-$2 WHERE id=$1", in.DestinationStockID, in.Delta); err != nil {
			return err
		}
		destination = in.DestinationStockID
	}
	var workOrder any
	if in.WorkOrderID != "" {
		if in.Delta >= 0 {
			return operationRule("A work order can receive issued stock only.")
		}
		var eligible bool
		if err := tx.QueryRow(ctx, "SELECT status NOT IN ('completed','cancelled') AND currency=$2 FROM work_order WHERE id=$1 FOR UPDATE", in.WorkOrderID, currency).Scan(&eligible); err != nil {
			return err
		}
		if !eligible {
			return operationRule("Work order is closed or uses a different currency.")
		}
		workOrder = in.WorkOrderID
	}
	if _, err := tx.Exec(ctx, "UPDATE spare_stock SET quantity=quantity+$2 WHERE id=$1", in.StockID, in.Delta); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO stock_movement(id,stock_id,destination_stock_id,work_order_id,delta,reason,unit_cost,currency,request_digest,actor_id) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		*id, in.StockID, destination, workOrder, in.Delta, in.Reason, cost, currency, digest[:], actor)
	return err
}

func writeConditionReading(ctx context.Context, tx pgx.Tx, planID string, in maintenanceInput) error {
	if !validOperationID(in.IdempotencyKey) || in.Value == nil || math.IsNaN(*in.Value) || math.IsInf(*in.Value, 0) {
		return operationRule("Provide a reading UUID and finite measurement.")
	}
	observed, err := time.Parse(time.RFC3339, in.ObservedAt)
	if err != nil || observed.After(time.Now().Add(5*time.Minute)) || observed.Before(time.Now().Add(-24*time.Hour)) {
		return operationRule("Reading timestamp must be within the last 24 hours and at most five minutes ahead.")
	}
	var threshold *float64
	var unit, direction string
	var interval int
	var last *time.Time
	if err := tx.QueryRow(ctx, "SELECT threshold,unit,threshold_direction,interval_hours,last_triggered_at FROM maintenance_plan WHERE id=$1 AND enabled FOR UPDATE", planID).Scan(&threshold, &unit, &direction, &interval, &last); err != nil {
		return err
	}
	if threshold == nil || unit != in.Unit {
		return operationRule("Plan has no matching condition metric/unit.")
	}
	tag, err := tx.Exec(ctx, "INSERT INTO condition_reading(id,plan_id,value,unit,observed_at) VALUES($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING", in.IdempotencyKey, planID, *in.Value, in.Unit, observed)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		var same bool
		if err := tx.QueryRow(ctx, "SELECT plan_id=$2::uuid AND value=$3 AND unit=$4 AND observed_at=$5 FROM condition_reading WHERE id=$1", in.IdempotencyKey, planID, in.Value, in.Unit, observed).Scan(&same); err != nil {
			return err
		}
		if !same {
			return operationRule("Reading UUID was already used for different details.")
		}
		return nil
	}
	triggered := (direction == "above" && *in.Value >= *threshold) || (direction == "below" && *in.Value <= *threshold)
	if triggered && (last == nil || time.Since(*last) >= time.Duration(interval)*time.Hour) {
		if _, err := tx.Exec(ctx, "INSERT INTO domain_outbox(kind,target_id,source_key) VALUES('maintenance.condition',$1,$2)", planID, "condition:"+in.IdempotencyKey); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "UPDATE maintenance_plan SET last_triggered_at=now() WHERE id=$1", planID)
	}
	return err
}
