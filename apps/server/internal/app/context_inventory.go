package app

import (
	"encoding/json"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http"
	"strings"
)

func readContextPeripherals(w http.ResponseWriter, r *http.Request, pool *pgxpool.Pool, events bool) {
	user, ok := authorize(w, r, pool, "peripherals.read")
	if !ok {
		return
	}
	page, ok := agentsPage(w, r)
	if !ok {
		return
	}
	agent, ok := optionalAgentFilter(w, r)
	if !ok {
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	state := r.URL.Query().Get("state")
	tag := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("tag")))
	class := r.URL.Query().Get("class")
	device := r.URL.Query().Get("device")
	view, ok := inventoryView(w, r)
	if !ok {
		return
	}
	validState := state == "" || state == "connected" || state == "disconnected"
	if events {
		validState = state == "" || state == "connected" || state == "disconnected" || state == "discovered" || state == "unacknowledged" || state == "reviewed" || state == "resolved"
	}
	if !validOperationText(q, 120) || !validOperationText(class, 64) || !validOperationText(device, 128) || !validState || (tag != "" && !tagFormat.MatchString(tag)) {
		fail(w, r, 400, "INVALID_FILTER", "Check the search, classification, endpoint, or event filter.")
		return
	}
	query := `SELECT jsonb_build_object('id',p.device_key,'agentId',p.agent_id,'hostname',d.hostname,'osFamily',d.os_family,
      'name',p.name,'class',p.class,'transport',p.transport,'manufacturer',p.manufacturer,'serial',p.serial,'health',p.health,
      'connected',p.connected,'firstSeen',p.first_seen,'lastSeen',p.last_seen,'changedAt',p.changed_at,'tags',p.tags,'revision',p.revision,
      'assetNumber',CASE WHEN $5 THEN coalesce(asset.asset_number,'') ELSE '' END,
      'inheritedTags',ARRAY(SELECT DISTINCT unnest(CASE WHEN $6 THEN d.tags ELSE '{}' END||CASE WHEN $5 THEN coalesce(asset.tags,'{}') ELSE '{}' END) ORDER BY 1),
      'effectiveTags',ARRAY(SELECT DISTINCT unnest(p.tags||CASE WHEN $6 THEN d.tags ELSE '{}' END||CASE WHEN $5 THEN coalesce(asset.tags,'{}') ELSE '{}' END) ORDER BY 1),
      'agentStatus',CASE WHEN a.revoked_at IS NOT NULL THEN 'revoked' WHEN a.last_seen>now()-interval '15 minutes' THEN 'online' ELSE 'offline' END,
      'collectionStatus',coalesce(latest.status,'unavailable'),'lastCollectedAt',latest.scanned_at,
      'observationFresh',coalesce(a.revoked_at IS NULL AND a.last_seen>now()-interval '15 minutes' AND latest.status='complete' AND latest.scanned_at>now()-interval '10 minutes' AND latest.received_at>now()-interval '10 minutes',false),
      'openAlerts',(SELECT count(*) FROM peripheral_event WHERE agent_id=p.agent_id AND device_key=p.device_key AND kind<>'discovered' AND acknowledged_at IS NULL AND resolved_at IS NULL))
      FROM peripheral_device p JOIN endpoint_agent a ON a.id=p.agent_id JOIN inventory_device d ON d.id=a.device_id LEFT JOIN asset ON asset.id=d.asset_id
      LEFT JOIN LATERAL(SELECT status,scanned_at,received_at FROM peripheral_report WHERE agent_id=a.id ORDER BY scanned_at DESC,received_at DESC LIMIT 1) latest ON true
      WHERE ($1='' OR strpos(lower(p.name||' '||p.class||' '||d.hostname||' '||p.serial||' '||array_to_string(p.tags,' ')),lower($1))>0)
      AND ($2='' OR ($2='connected' AND p.connected) OR ($2='disconnected' AND NOT p.connected)) AND ($3='' OR p.agent_id=NULLIF($3,'')::uuid)
      AND ($7='' OR $7=ANY(p.tags) OR ($6 AND $7=ANY(d.tags)) OR ($5 AND $7=ANY(coalesce(asset.tags,'{}'))))
      AND ($8='' OR p.class=$8) AND ($9='' OR p.device_key=$9)
      AND (` + inventoryViewSQL("p", view, false) + `) ORDER BY p.connected DESC,p.changed_at DESC,p.agent_id,p.device_key LIMIT 51 OFFSET $4`
	if events {
		query = `SELECT jsonb_build_object('id',p.id::text,'agentId',p.agent_id,'deviceId',p.device_key,'hostname',coalesce(p.context->>'hostname',d.hostname),
      'name',p.name,'kind',p.kind,'isNew',CASE WHEN p.context ? 'version' THEN p.is_new ELSE NULL END,'severity',p.severity,'class',p.class,'transport',p.transport,
      'observedAt',p.observed_at,'receivedAt',p.received_at,'acknowledgedAt',p.acknowledged_at,'acknowledgedBy',coalesce((SELECT username FROM app_user WHERE id=p.acknowledged_by),''),'acknowledgementNote',p.acknowledgement_note,'resolvedAt',p.resolved_at,
      'tags',coalesce(p.context->'deviceTags','[]'::jsonb),
      'inheritedTags',(CASE WHEN $6 THEN coalesce(p.context->'endpointTags','[]'::jsonb) ELSE '[]'::jsonb END)||(CASE WHEN $5 THEN coalesce(p.context->'assetTags','[]'::jsonb) ELSE '[]'::jsonb END))
      FROM peripheral_event p JOIN endpoint_agent a ON a.id=p.agent_id JOIN inventory_device d ON d.id=a.device_id
      WHERE ($1='' OR strpos(lower(p.name||' '||coalesce(p.context->>'hostname',d.hostname)),lower($1))>0)
      AND ($2='' OR ($2='unacknowledged' AND p.kind<>'discovered' AND p.acknowledged_at IS NULL AND p.resolved_at IS NULL)
       OR ($2='reviewed' AND p.acknowledged_at IS NOT NULL) OR ($2='resolved' AND p.resolved_at IS NOT NULL) OR p.kind=$2)
      AND ($3='' OR p.agent_id=NULLIF($3,'')::uuid)
      AND ($7='' OR coalesce(p.context->'deviceTags','[]'::jsonb) ? $7 OR ($6 AND coalesce(p.context->'endpointTags','[]'::jsonb) ? $7) OR ($5 AND coalesce(p.context->'assetTags','[]'::jsonb) ? $7))
      AND ($8='' OR p.class=$8) AND ($9='' OR p.device_key=$9) AND (` + inventoryViewSQL("p", view, true) + `) ORDER BY p.received_at DESC,p.id DESC LIMIT 51 OFFSET $4`
	}
	rows, err := pool.Query(r.Context(), query, q, state, agent, (page-1)*50, user.Can("assets.read"), user.Can("agents.read"), tag, class, device)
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
	next := len(items) > 50
	if next {
		items = items[:50]
	}
	if items == nil {
		items = []json.RawMessage{}
	}
	reply(w, 200, map[string]any{"items": items, "hasNext": next, "page": page})
}

func classificationCatalog(w http.ResponseWriter, r *http.Request, pool *pgxpool.Pool) {
	user, ok := authorize(w, r, pool, "")
	if !ok {
		return
	}
	if !user.Can("assets.read") && !user.Can("agents.read") && !user.Can("peripherals.read") {
		fail(w, r, 403, "ACCESS_DENIED", "Classification read permission is required.")
		return
	}
	var data json.RawMessage
	err := pool.QueryRow(r.Context(), `WITH scopes AS (
      SELECT tags,'asset' kind FROM asset WHERE $1 AND archived_at IS NULL
      UNION ALL SELECT ARRAY(SELECT DISTINCT unnest(d.tags||CASE WHEN $1 THEN coalesce(asset.tags,'{}') ELSE '{}' END)),'endpoint'
       FROM endpoint_agent a JOIN inventory_device d ON d.id=a.device_id LEFT JOIN asset ON asset.id=d.asset_id WHERE $2 AND a.revoked_at IS NULL
      UNION ALL SELECT ARRAY(SELECT DISTINCT unnest(p.tags||CASE WHEN $2 THEN d.tags ELSE '{}' END||CASE WHEN $1 THEN coalesce(asset.tags,'{}') ELSE '{}' END)),'peripheral'
       FROM peripheral_device p JOIN endpoint_agent a ON a.id=p.agent_id JOIN inventory_device d ON d.id=a.device_id LEFT JOIN asset ON asset.id=d.asset_id WHERE $3 AND a.revoked_at IS NULL AND `+userPeripheralSQL("p", false)+`
      ), catalog AS (SELECT tag,count(*) FILTER(WHERE kind='asset') AS "assetCount",count(*) FILTER(WHERE kind='endpoint') AS "endpointCount",count(*) FILTER(WHERE kind='peripheral') AS "peripheralCount"
       FROM scopes CROSS JOIN LATERAL unnest(tags) tag GROUP BY tag ORDER BY tag LIMIT 500)
      SELECT coalesce(jsonb_agg(to_jsonb(catalog)),'[]') FROM catalog`, user.Can("assets.read"), user.Can("agents.read"), user.Can("peripherals.read")).Scan(&data)
	if err != nil {
		agentUnavailable(w, r)
		return
	}
	reply(w, 200, map[string]any{"items": data})
}
