package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/cryol/cryol-asset-management/apps/server/internal/auth"
	"github.com/cryol/cryol-asset-management/apps/server/internal/database/dbsql"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func testMaintenanceOperations(t *testing.T, a, b *pgxpool.Pool) {
	t.Helper()
	ctx := context.Background()
	token, err := auth.Login(ctx, a, "same-admin", "temporary integration passphrase", "")
	if err != nil {
		t.Fatal(err)
	}
	router := chi.NewRouter()
	MountMaintenance(router, a)
	call := func(method, path string, input maintenanceInput, want int) string {
		body, _ := json.Marshal(input)
		r := httptest.NewRequest(method, "https://cryol.test/api/v1/maintenance/"+path, strings.NewReader(string(body)))
		r.Header.Set("Content-Type", "application/json")
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s got %d want %d: %s", method, path, w.Code, want, w.Body)
		}
		var result struct{ ID string }
		_ = json.Unmarshal(w.Body.Bytes(), &result)
		return result.ID
	}
	var asset, employee string
	if err := a.QueryRow(ctx, "INSERT INTO asset(asset_number,name) VALUES('MAINT-1','Maintenance laptop') RETURNING id::text").Scan(&asset); err != nil {
		t.Fatal(err)
	}
	if err := a.QueryRow(ctx, "INSERT INTO employee(employee_number,name) VALUES('TECH-1','Qualified technician') RETURNING id::text").Scan(&employee); err != nil {
		t.Fatal(err)
	}
	room := call("POST", "locations", maintenanceInput{Code: "STORE-A", Name: "Store A", Storeroom: true}, 200)
	roomB := call("POST", "locations", maintenanceInput{Code: "STORE-B", Name: "Store B", Storeroom: true, ParentID: room}, 200)
	call("PUT", "locations/"+room, maintenanceInput{Code: "STORE-A", Name: "Store A", Storeroom: true, ParentID: roomB}, 409)
	part := call("POST", "parts", maintenanceInput{SKU: "MEM-1", Name: "Memory module", UnitCost: "25.50", Currency: "USD", Critical: true}, 200)
	stock := call("POST", "stock", maintenanceInput{PartID: part, LocationID: room, ReorderLevel: 2}, 200)
	stockB := call("POST", "stock", maintenanceInput{PartID: part, LocationID: roomB, ReorderLevel: 0}, 200)
	movementID := func() string {
		var id string
		if err := a.QueryRow(ctx, "SELECT gen_random_uuid()::text").Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	receipt := maintenanceInput{IdempotencyKey: movementID(), StockID: stock, Delta: 5, Reason: "Initial receipt"}
	call("POST", "movements", receipt, 200)
	call("POST", "movements", receipt, 200)
	receipt.Delta = 6
	call("POST", "movements", receipt, 409)
	call("POST", "movements", maintenanceInput{IdempotencyKey: movementID(), StockID: stock, Delta: -6, Reason: "Too much"}, 409)
	call("POST", "movements", maintenanceInput{IdempotencyKey: movementID(), StockID: stock, DestinationStockID: stockB, Delta: -4, Reason: "Transfer"}, 200)
	var quantityA, quantityB int
	if err := a.QueryRow(ctx, "SELECT quantity FROM spare_stock WHERE id=$1", stock).Scan(&quantityA); err != nil {
		t.Fatal(err)
	}
	if err := a.QueryRow(ctx, "SELECT quantity FROM spare_stock WHERE id=$1", stockB).Scan(&quantityB); err != nil {
		t.Fatal(err)
	}
	if quantityA != 1 || quantityB != 4 {
		t.Fatalf("stock imbalance %d %d", quantityA, quantityB)
	}
	var lowEvent string
	if err := a.QueryRow(ctx, "SELECT low_episode::text FROM spare_stock WHERE id=$1", stock).Scan(&lowEvent); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		var done bool
		if err := a.QueryRow(ctx, "SELECT cryol_process_event($1)", lowEvent).Scan(&done); err != nil || !done {
			t.Fatalf("stock event processing: %v", err)
		}
	}
	var count int
	if err := a.QueryRow(ctx, "SELECT count(*) FROM maintenance_notification WHERE event_id=$1", lowEvent).Scan(&count); err != nil || count != 1 {
		t.Fatalf("duplicate low stock notifications: %d %v", count, err)
	}
	qualification := call("POST", "qualifications", maintenanceInput{EmployeeID: employee, Skill: "hardware.memory", Certificate: "Memory safety", ExpiresOn: "2000-01-01"}, 200)
	wo := maintenanceInput{AssetID: asset, Title: "Replace memory", Kind: "corrective", RequiredSkill: "hardware.memory", Currency: "USD"}
	order := call("POST", "work-orders", wo, 200)
	wo.TechnicianID = employee
	wo.Status = "assigned"
	wo.Revision = 1
	call("PUT", "work-orders/"+order, wo, 409)
	call("PUT", "qualifications/"+qualification, maintenanceInput{EmployeeID: employee, Skill: "hardware.memory", ExpiresOn: "2099-01-01"}, 200)
	call("PUT", "work-orders/"+order, wo, 200)
	wo.Status = "completed"
	wo.Revision = 2
	wo.Notes = "Done"
	call("PUT", "work-orders/"+order, wo, 409)
	wo.Status = "in_progress"
	call("PUT", "work-orders/"+order, wo, 200)
	wo.Status = "completed"
	wo.Revision = 3
	wo.Notes = ""
	call("PUT", "work-orders/"+order, wo, 409)
	wo.Notes = "Replaced and tested memory"
	wo.ActualCost = "12.50"
	wo.LaborHours = "1.25"
	call("PUT", "work-orders/"+order, wo, 200)
	var historyCount, actorCount int
	if err := a.QueryRow(ctx, "SELECT count(*),count(actor_id) FROM work_order_event WHERE work_order_id=$1", order).Scan(&historyCount, &actorCount); err != nil || historyCount != 4 || actorCount != 4 {
		t.Fatalf("incomplete status evidence: %d %d %v", historyCount, actorCount, err)
	}
	wo.Revision = 4
	call("PUT", "work-orders/"+order, wo, 409)
	call("POST", "movements", maintenanceInput{IdempotencyKey: movementID(), StockID: stockB, WorkOrderID: order, Delta: -1, Reason: "Closed work order"}, 409)
	threshold := 80.0
	plan := call("POST", "plans", maintenanceInput{AssetID: asset, Title: "Inspect temperature", IntervalHours: 1, DueAt: time.Now().Add(-time.Minute).UTC().Format(time.RFC3339), Enabled: true, Metric: "temperature", Threshold: &threshold, Direction: "above", Unit: "C"}, 200)
	for i, want := range []int{1, 0} {
		var got int
		if err := a.QueryRow(ctx, "SELECT cryol_schedule_maintenance()").Scan(&got); err != nil || got != want {
			t.Fatalf("schedule %d: %d %v", i, got, err)
		}
	}
	var dueEvent string
	if err := a.QueryRow(ctx, "SELECT id::text FROM domain_outbox WHERE target_id=$1 AND kind='maintenance.due'", plan).Scan(&dueEvent); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		var done bool
		if err := a.QueryRow(ctx, "SELECT cryol_process_event($1)", dueEvent).Scan(&done); err != nil || !done {
			t.Fatal(err)
		}
	}
	if err := a.QueryRow(ctx, "SELECT count(*) FROM work_order WHERE source_event_id=$1", dueEvent).Scan(&count); err != nil || count != 1 {
		t.Fatalf("duplicate scheduled work orders: %d %v", count, err)
	}
	readingValue := 90.0
	reading := maintenanceInput{IdempotencyKey: movementID(), Value: &readingValue, Unit: "C", ObservedAt: time.Now().UTC().Format(time.RFC3339)}
	call("POST", "plans/"+plan+"/readings", reading, 200)
	call("POST", "plans/"+plan+"/readings", reading, 200)
	*reading.Value = 100
	call("POST", "plans/"+plan+"/readings", reading, 409)
	reading.IdempotencyKey = movementID()
	call("POST", "plans/"+plan+"/readings", reading, 200)
	if err := a.QueryRow(ctx, "SELECT count(*) FROM domain_outbox WHERE kind='maintenance.condition' AND target_id=$1", plan).Scan(&count); err != nil || count != 1 {
		t.Fatalf("condition cooldown failed: %d %v", count, err)
	}
	var adminID string
	if err := a.QueryRow(ctx, "SELECT id::text FROM app_user WHERE username='same-admin'").Scan(&adminID); err != nil {
		t.Fatal(err)
	}
	if _, err := auth.CreateAccount(ctx, a, "sensor-integration", []byte("temporary sensor passphrase"), "condition-integration", adminID); err != nil {
		t.Fatal(err)
	}
	adminToken := token
	token, err = auth.Login(ctx, a, "sensor-integration", "temporary sensor passphrase", "")
	if err != nil {
		t.Fatal(err)
	}
	call("GET", "plans", maintenanceInput{}, 403)
	call("POST", "parts", maintenanceInput{SKU: "FORBIDDEN", Name: "Forbidden"}, 403)
	reading.IdempotencyKey = movementID()
	call("POST", "plans/"+plan+"/readings", reading, 200)
	reading.Value = nil
	call("POST", "plans/"+plan+"/readings", reading, 409)
	token = adminToken
	if _, err := b.Exec(ctx, "INSERT INTO spare_stock(part_id,location_id) VALUES($1,$2)", part, room); err == nil {
		t.Fatal("cross-organization stock references accepted")
	}
	call("GET", "summary", maintenanceInput{}, 200)
	var summary struct {
		Costs []struct{ Currency, Amount string }
	}
	raw, err := dbsql.New(a).MaintenanceSummary(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &summary); err != nil || len(summary.Costs) != 1 || summary.Costs[0].Amount != "12.50" {
		t.Fatalf("maintenance costs: %s %v", raw, err)
	}
	otherRaw, err := dbsql.New(b).MaintenanceSummary(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var other struct {
		OpenWorkOrders int
		Costs          []json.RawMessage
	}
	if err := json.Unmarshal(otherRaw, &other); err != nil || other.OpenWorkOrders != 0 || len(other.Costs) != 0 {
		t.Fatalf("maintenance summary crossed organizations: %s %v", otherRaw, err)
	}
	var foreign bool
	if err := b.QueryRow(ctx, "SELECT cryol_process_event($1)", dueEvent).Scan(&foreign); err != nil || foreign {
		t.Fatalf("foreign event processed: %v", err)
	}
}
