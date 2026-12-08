package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

func recordPeripheralEvent(ctx context.Context, tx pgx.Tx, agent, key, kind string, at time.Time, isNew bool) error {
	// Only the latest physical-state incident stays open. Older incidents remain
	// in history with their original observation and review metadata.
	if kind != "discovered" {
		if _, err := tx.Exec(ctx, `UPDATE peripheral_event SET resolved_at=$4 WHERE agent_id=$1 AND device_key=$2 AND kind<>$3 AND kind<>'discovered' AND resolved_at IS NULL`, agent, key, kind, at); err != nil {
			return err
		}
	}
	_, err := tx.Exec(ctx, `INSERT INTO peripheral_event(agent_id,device_key,name,kind,observed_at,is_new,class,transport,severity,context)
     SELECT p.agent_id,p.device_key,p.name,$3,$4,$5,p.class,p.transport,
       CASE WHEN $3='disconnected' AND `+userPeripheralSQL("p", false)+` AND (ARRAY['critical','required','priority:critical']::text[] && (p.tags||d.tags||coalesce(asset.tags,'{}'))) THEN 'critical'
            WHEN $3='disconnected' THEN 'warning' ELSE 'info' END,
       jsonb_build_object('version',1,'hostname',d.hostname,'assetId',asset.id,'assetNumber',coalesce(asset.asset_number,''),
        'deviceTags',p.tags,'endpointTags',d.tags,'assetTags',coalesce(asset.tags,'{}'))
     FROM peripheral_device p JOIN endpoint_agent a ON a.id=p.agent_id JOIN inventory_device d ON d.id=a.device_id
     LEFT JOIN asset ON asset.id=d.asset_id WHERE p.agent_id=$1 AND p.device_key=$2`, agent, key, kind, at, isNew)
	return err
}

func optionalAgentFilter(w http.ResponseWriter, r *http.Request) (string, bool) {
	agent := r.URL.Query().Get("agent")
	if agent != "" {
		var id pgtype.UUID
		if id.Scan(agent) != nil || !id.Valid {
			fail(w, r, 400, "INVALID_AGENT_ID", "Choose a valid endpoint.")
			return "", false
		}
	}
	return agent, true
}

func MountEndpointContext(r chi.Router, pool *pgxpool.Pool) {
	MountClassificationOptions(r, pool)
	r.Group(func(r chi.Router) {
		r.Use(http.NewCrossOriginProtection().Handler)
		r.Get("/api/v1/classification-tags", func(w http.ResponseWriter, r *http.Request) { classificationCatalog(w, r, pool) })
		r.Get("/api/v1/assets/{id}/endpoints", func(w http.ResponseWriter, r *http.Request) {
			user, ok := authorize(w, r, pool, "assets.read")
			if !ok {
				return
			}
			if !user.Can("agents.read") {
				fail(w, r, 403, "ACCESS_DENIED", "Endpoint read permission is required.")
				return
			}
			id, ok := readAssetID(w, r)
			if !ok {
				return
			}
			var data json.RawMessage
			err := pool.QueryRow(r.Context(), `SELECT coalesce(jsonb_agg(value),'[]') FROM (SELECT jsonb_build_object('id',a.id,'hostname',d.hostname,
			 'status',CASE WHEN a.revoked_at IS NOT NULL THEN 'revoked' WHEN a.last_seen>now()-interval '15 minutes' THEN 'online' ELSE 'offline' END,
			 'connectedCount',CASE WHEN $2 THEN (SELECT count(*) FROM peripheral_device p WHERE agent_id=a.id AND connected AND `+userPeripheralSQL("p", false)+`) ELSE 0 END,
			 'alertCount',CASE WHEN $2 THEN (SELECT count(*) FROM peripheral_event p WHERE agent_id=a.id AND kind<>'discovered' AND acknowledged_at IS NULL AND resolved_at IS NULL AND `+userPeripheralSQL("p", true)+`) ELSE 0 END) value
			 FROM endpoint_agent a JOIN inventory_device d ON d.id=a.device_id WHERE d.asset_id=$1 ORDER BY a.last_seen DESC) linked`, id, user.Can("peripherals.read")).Scan(&data)
			if err != nil {
				agentUnavailable(w, r)
				return
			}
			reply(w, 200, map[string]any{"items": data})
		})
		r.Get("/api/v1/agents/{id}", func(w http.ResponseWriter, r *http.Request) {
			user, ok := authorize(w, r, pool, "agents.read")
			if !ok {
				return
			}
			id, ok := readAgentID(w, r)
			if !ok {
				return
			}
			value, _ := id.Value()
			listEndpointOverview(w, r, pool, user.Can("assets.read"), user.Can("hardware.read"), user.Can("peripherals.read"), value.(string), true)
		})
		r.Patch("/api/v1/agents/{id}/tags", func(w http.ResponseWriter, r *http.Request) { writeContextTags(w, r, pool, false) })
		r.Patch("/api/v1/agents/{id}/peripherals/{key}/tags", func(w http.ResponseWriter, r *http.Request) { writeContextTags(w, r, pool, true) })
		r.Post("/api/v1/peripheral-events/acknowledge", func(w http.ResponseWriter, r *http.Request) {
			user, ok := authorize(w, r, pool, "peripherals.manage")
			if !ok {
				return
			}
			var input struct {
				IDs  []string `json:"ids"`
				Note string   `json:"note"`
			}
			if !decode(w, r, &input) {
				return
			}
			if len(input.IDs) < 1 || len(input.IDs) > 100 || !validOperationText(input.Note, 1000) {
				fail(w, r, 422, "INVALID_REVIEW", "Choose 1–100 alerts and keep the review note within 1,000 characters.")
				return
			}
			ids := []int64{}
			seen := map[int64]bool{}
			for _, raw := range input.IDs {
				id, err := strconv.ParseInt(raw, 10, 64)
				if err != nil || id < 1 || seen[id] {
					fail(w, r, 422, "INVALID_REVIEW", "Choose distinct valid alerts.")
					return
				}
				ids = append(ids, id)
				seen[id] = true
			}
			var count int
			err := pool.QueryRow(r.Context(), `WITH changed AS (UPDATE peripheral_event SET acknowledged_at=now(),acknowledged_by=$2,acknowledgement_note=$3
             WHERE id=ANY($1::bigint[]) AND kind<>'discovered' AND acknowledged_at IS NULL AND resolved_at IS NULL RETURNING id),
             audited AS (INSERT INTO audit_log(actor_id,event) SELECT $2,'peripheral.acknowledged:'||id::text FROM changed) SELECT count(*) FROM changed`, ids, user.ID, strings.TrimSpace(input.Note)).Scan(&count)
			if err != nil {
				agentUnavailable(w, r)
				return
			}
			reply(w, 200, map[string]int{"updated": count})
		})
		r.Get("/api/v1/peripheral-events/stream", func(w http.ResponseWriter, r *http.Request) { streamPeripheralEvents(w, r, pool) })
	})
}

func writeContextTags(w http.ResponseWriter, r *http.Request, pool *pgxpool.Pool, peripheral bool) {
	permission := "devices.manage"
	if peripheral {
		permission = "peripherals.manage"
	}
	user, ok := authorize(w, r, pool, permission)
	if !ok {
		return
	}
	if (!peripheral && !user.Can("agents.read")) || (peripheral && !user.Can("peripherals.read")) {
		fail(w, r, 403, "ACCESS_DENIED", "Read permission is required to classify this record.")
		return
	}
	id, ok := readAgentID(w, r)
	if !ok {
		return
	}
	var input struct {
		Tags     []string `json:"tags"`
		Revision int      `json:"revision"`
	}
	if !decode(w, r, &input) {
		return
	}
	tags, err := normalizeTags(input.Tags)
	if err != nil || input.Revision < 1 {
		fail(w, r, 422, "INVALID_TAGS", "Use up to 32 valid labels and the current record revision.")
		return
	}
	var revision int
	query := `WITH changed AS (UPDATE inventory_device d SET tags=$2,revision=revision+1 FROM endpoint_agent a WHERE a.id=$1 AND a.device_id=d.id AND d.revision=$3 AND a.revoked_at IS NULL RETURNING d.revision),
       audited AS (INSERT INTO audit_log(actor_id,event) SELECT $4,'endpoint.tags.updated:'||$1::text FROM changed) SELECT revision FROM changed`
	args := []any{id, tags, input.Revision, user.ID}
	if peripheral {
		key, decodeErr := url.PathUnescape(chi.URLParam(r, "key"))
		if decodeErr != nil || key == "" || !validOperationText(key, 128) {
			fail(w, r, 400, "INVALID_DEVICE", "Invalid peripheral identifier.")
			return
		}
		query = `WITH changed AS (UPDATE peripheral_device p SET tags=$2,revision=revision+1 FROM endpoint_agent a WHERE a.id=$1 AND p.agent_id=a.id AND p.device_key=$5 AND p.revision=$3 AND a.revoked_at IS NULL RETURNING p.revision),
          audited AS (INSERT INTO audit_log(actor_id,event) SELECT $4,'peripheral.tags.updated:'||$1::text||':'||$5 FROM changed) SELECT revision FROM changed`
		args = append(args, key)
	}
	err = pool.QueryRow(r.Context(), query, args...).Scan(&revision)
	if err == pgx.ErrNoRows {
		fail(w, r, 409, "CLASSIFICATION_CHANGED", "The record changed or the endpoint is revoked. Refresh before editing again.")
		return
	}
	if err != nil {
		agentUnavailable(w, r)
		return
	}
	reply(w, 200, map[string]any{"tags": tags, "revision": revision})
}

func listEndpointOverview(w http.ResponseWriter, r *http.Request, pool *pgxpool.Pool, seeAssets, seeHardware, seePeripherals bool, id string, detail bool) {
	page, ok := agentsPage(w, r)
	if !ok {
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	state := r.URL.Query().Get("state")
	if legacy := r.URL.Query().Get("status"); legacy != "" {
		if state != "" && state != legacy {
			fail(w, r, 400, "INVALID_FILTER", "Choose one endpoint status.")
			return
		}
		state = legacy
	}
	tag := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("tag")))
	if !validOperationText(q, 120) || (tag != "" && !tagFormat.MatchString(tag)) || (state != "" && state != "online" && state != "offline" && state != "revoked" && state != "alerts") {
		fail(w, r, 400, "INVALID_FILTER", "Check endpoint search, classification, or status.")
		return
	}
	rows, err := pool.Query(r.Context(), `SELECT jsonb_build_object('id',a.id,'deviceId',d.id,'hostname',d.hostname,'osFamily',d.os_family,'architecture',d.architecture,
     'version',a.version,'lastSeen',a.last_seen,'lastInventoryAt',a.last_inventory_at,
     'assetId',CASE WHEN $2 THEN coalesce(asset.id::text,'') ELSE '' END,'assetNumber',CASE WHEN $2 THEN coalesce(asset.asset_number,'') ELSE '' END,
     'osName',coalesce(latest.os_name,''),'serial',coalesce(latest.serial,''),
     'status',CASE WHEN a.revoked_at IS NOT NULL THEN 'revoked' WHEN a.last_seen>now()-interval '15 minutes' THEN 'online' ELSE 'offline' END,
     'tags',d.tags,'revision',d.revision,'inheritedTags',CASE WHEN $2 THEN coalesce(asset.tags,'{}') ELSE '{}' END,
     'effectiveTags',ARRAY(SELECT DISTINCT unnest(d.tags||CASE WHEN $2 THEN coalesce(asset.tags,'{}') ELSE '{}' END) ORDER BY 1),
     'connectedCount',CASE WHEN $4 THEN (SELECT count(*) FROM peripheral_device p WHERE agent_id=a.id AND connected AND `+userPeripheralSQL("p", false)+`) ELSE 0 END,
     'alertCount',CASE WHEN $4 THEN (SELECT count(*) FROM peripheral_event p WHERE agent_id=a.id AND kind<>'discovered' AND acknowledged_at IS NULL AND resolved_at IS NULL AND `+userPeripheralSQL("p", true)+`) ELSE 0 END,
     'lastPeripheralAt',CASE WHEN $4 THEN a.peripheral_observed_at ELSE NULL END)
     FROM endpoint_agent a JOIN inventory_device d ON d.id=a.device_id LEFT JOIN asset ON asset.id=d.asset_id
     LEFT JOIN LATERAL (SELECT payload->>'osName' os_name,payload->>'serial' serial FROM inventory_snapshot WHERE $3 AND agent_id=a.id ORDER BY scanned_at DESC,received_at DESC,run_id DESC LIMIT 1) latest ON true
     WHERE ($5='' OR a.id=NULLIF($5,'')::uuid) AND ($6='' OR strpos(lower(d.hostname||' '||d.os_family||' '||coalesce(latest.serial,'')||' '||array_to_string(d.tags,' ')||CASE WHEN $2 THEN ' '||coalesce(asset.asset_number,'')||' '||array_to_string(coalesce(asset.tags,'{}'),' ') ELSE '' END),lower($6))>0)
     AND (($7='' AND (a.revoked_at IS NULL OR $5<>'')) OR ($7='revoked' AND a.revoked_at IS NOT NULL) OR ($7='online' AND a.revoked_at IS NULL AND a.last_seen>now()-interval '15 minutes')
       OR ($7='offline' AND a.revoked_at IS NULL AND a.last_seen<=now()-interval '15 minutes') OR ($7='alerts' AND $4 AND EXISTS(SELECT 1 FROM peripheral_event p WHERE agent_id=a.id AND kind<>'discovered' AND acknowledged_at IS NULL AND resolved_at IS NULL AND `+userPeripheralSQL("p", true)+`)))
     AND ($8='' OR $8=ANY(d.tags) OR ($2 AND $8=ANY(coalesce(asset.tags,'{}'))))
     ORDER BY a.last_seen DESC,a.id LIMIT 51 OFFSET $1`, (page-1)*50, seeAssets, seeHardware, seePeripherals, id, q, state, tag)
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
	if detail {
		if len(items) == 0 {
			fail(w, r, 404, "ENDPOINT_NOT_FOUND", "This endpoint could not be found.")
			return
		}
		reply(w, 200, items[0])
		return
	}
	next := len(items) > 50
	if next {
		items = items[:50]
	}
	if items == nil {
		items = []json.RawMessage{}
	}
	reply(w, 200, map[string]any{"items": items, "hasNext": next})
}
