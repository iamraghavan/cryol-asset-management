package app

import (
	"encoding/json"
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http"
)

func userPeripheralSQL(alias string, event bool) string {
	base := "(" + alias + ".class IN ('keyboard','mouse','display','audio','camera','printer') OR (" + alias + ".class='storage' AND " + alias + ".transport IN ('usb','thunderbolt','external')) OR (" + alias + ".class='hid' AND " + alias + ".name ~* '(gamepad|joystick|scanner|touch.?screen|digitizer|pen tablet)'))"
	if event {
		return "(" + base + " OR " + alias + ".severity='critical' OR coalesce(" + alias + ".context->'deviceTags','[]'::jsonb) ?| ARRAY['critical','required','priority:critical'])"
	}
	return "(" + base + " OR " + alias + ".tags && ARRAY['critical','required','priority:critical']::text[])"
}
func inventoryView(w http.ResponseWriter, r *http.Request) (string, bool) {
	view := r.URL.Query().Get("view")
	if view == "" {
		view = "all"
	}
	if view != "user" && view != "system" && view != "all" {
		fail(w, r, 400, "INVALID_DEVICE_VIEW", "Choose user peripherals, system devices, or all OS devices.")
		return "", false
	}
	return view, true
}
func inventoryViewSQL(alias, view string, event bool) string {
	if view == "user" {
		return userPeripheralSQL(alias, event)
	}
	if view == "system" {
		return "NOT " + userPeripheralSQL(alias, event)
	}
	return "TRUE"
}

func readPeripheralSummary(w http.ResponseWriter, r *http.Request, pool *pgxpool.Pool) {
	if _, ok := authorize(w, r, pool, "peripherals.read"); !ok {
		return
	}
	agent, ok := optionalAgentFilter(w, r)
	if !ok {
		return
	}
	view, ok := inventoryView(w, r)
	if !ok {
		return
	}
	var data json.RawMessage
	err := pool.QueryRow(r.Context(), `SELECT jsonb_build_object(
 'connected',(SELECT count(*) FROM peripheral_device p WHERE connected AND ($1='' OR agent_id=NULLIF($1,'')::uuid) AND (`+inventoryViewSQL("p", view, false)+`)),
 'disconnected',(SELECT count(*) FROM peripheral_device p WHERE NOT connected AND ($1='' OR agent_id=NULLIF($1,'')::uuid) AND (`+inventoryViewSQL("p", view, false)+`)),
 'unacknowledged',(SELECT count(*) FROM peripheral_event p WHERE kind<>'discovered' AND acknowledged_at IS NULL AND resolved_at IS NULL AND ($1='' OR agent_id=NULLIF($1,'')::uuid) AND (`+inventoryViewSQL("p", view, true)+`)),
 'critical',(SELECT count(*) FROM peripheral_event p WHERE severity='critical' AND acknowledged_at IS NULL AND resolved_at IS NULL AND ($1='' OR agent_id=NULLIF($1,'')::uuid) AND (`+inventoryViewSQL("p", view, true)+`)),
 'systemCount',(SELECT count(*) FROM peripheral_device p WHERE ($1='' OR agent_id=NULLIF($1,'')::uuid) AND NOT `+userPeripheralSQL("p", false)+`),
 'reportingAgents',(SELECT count(*) FROM endpoint_agent WHERE peripheral_observed_at IS NOT NULL AND revoked_at IS NULL AND ($1='' OR id=NULLIF($1,'')::uuid)),
 'lastObservedAt',(SELECT max(peripheral_observed_at) FROM endpoint_agent WHERE ($1='' OR id=NULLIF($1,'')::uuid)))`, agent).Scan(&data)
	if err != nil {
		agentUnavailable(w, r)
		return
	}
	reply(w, 200, data)
}
