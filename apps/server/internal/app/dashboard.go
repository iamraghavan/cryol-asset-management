package app

import (
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func dashboardSummary(w http.ResponseWriter, r *http.Request, pool *pgxpool.Pool) {
	user, ok := authorize(w, r, pool, "assets.read")
	if !ok {
		return
	}
	var total, archived, unclassified, missingSerial int64
	err := pool.QueryRow(r.Context(), `SELECT count(*),count(archived_at),
count(*) FILTER (WHERE archived_at IS NULL AND cardinality(tags)=0),
count(*) FILTER (WHERE archived_at IS NULL AND serial_number='')
FROM asset`).Scan(&total, &archived, &unclassified, &missingSerial)
	if err != nil {
		fail(w, r, 503, "DASHBOARD_UNAVAILABLE", "The asset summary is temporarily unavailable.")
		return
	}
	type classification struct {
		Tag           string `json:"tag"`
		AssetCount    int64  `json:"assetCount"`
		EndpointCount *int64 `json:"endpointCount,omitempty"`
	}
	rows, err := pool.Query(r.Context(), `SELECT t.tag,count(DISTINCT a.id),count(DISTINCT e.id)
FROM asset a CROSS JOIN LATERAL unnest(a.tags) t(tag)
LEFT JOIN inventory_device d ON d.asset_id=a.id
LEFT JOIN endpoint_agent e ON e.device_id=d.id AND e.revoked_at IS NULL
WHERE a.archived_at IS NULL
GROUP BY t.tag ORDER BY count(DISTINCT a.id) DESC,t.tag LIMIT 24`)
	if err != nil {
		fail(w, r, 503, "DASHBOARD_UNAVAILABLE", "Tag classification is temporarily unavailable.")
		return
	}
	tags, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (classification, error) {
		var item classification
		var endpoints int64
		err := row.Scan(&item.Tag, &item.AssetCount, &endpoints)
		if user.Can("agents.read") {
			item.EndpointCount = &endpoints
		}
		return item, err
	})
	if err != nil {
		fail(w, r, 503, "DASHBOARD_UNAVAILABLE", "Tag classification is temporarily unavailable.")
		return
	}
	if tags == nil {
		tags = []classification{}
	}
	reply(w, 200, map[string]any{
		"totalAssets": total, "activeAssets": total - archived, "archivedAssets": archived,
		"unclassifiedAssets": unclassified, "missingSerialAssets": missingSerial, "tags": tags,
	})
}

func endpointSummary(w http.ResponseWriter, r *http.Request, pool *pgxpool.Pool) {
	user, ok := authorize(w, r, pool, "agents.read")
	if !ok {
		return
	}
	var total, online, offline, revoked, neverScanned, stale, unlinked int64
	err := pool.QueryRow(r.Context(), `SELECT count(*),
count(*) FILTER (WHERE a.revoked_at IS NULL AND a.last_seen>now()-interval '15 minutes'),
count(*) FILTER (WHERE a.revoked_at IS NULL AND a.last_seen<=now()-interval '15 minutes'),
count(*) FILTER (WHERE a.revoked_at IS NOT NULL),
count(*) FILTER (WHERE a.revoked_at IS NULL AND a.last_inventory_at IS NULL),
count(*) FILTER (WHERE a.revoked_at IS NULL AND a.last_inventory_at<now()-interval '24 hours'),
count(*) FILTER (WHERE a.revoked_at IS NULL AND d.asset_id IS NULL)
FROM endpoint_agent a JOIN inventory_device d ON d.id=a.device_id`).
		Scan(&total, &online, &offline, &revoked, &neverScanned, &stale, &unlinked)
	if err != nil {
		agentUnavailable(w, r)
		return
	}
	counts := map[string]int64{"windows": 0, "linux": 0, "darwin": 0, "other": 0}
	rows, err := pool.Query(r.Context(), `SELECT d.os_family,count(*) FROM endpoint_agent a
JOIN inventory_device d ON d.id=a.device_id WHERE a.revoked_at IS NULL GROUP BY d.os_family`)
	if err != nil {
		agentUnavailable(w, r)
		return
	}
	for rows.Next() {
		var family string
		var count int64
		if err := rows.Scan(&family, &count); err != nil {
			rows.Close()
			agentUnavailable(w, r)
			return
		}
		if _, known := counts[family]; !known {
			family = "other"
		}
		counts[family] += count
	}
	rows.Close()
	if rows.Err() != nil {
		agentUnavailable(w, r)
		return
	}
	result := map[string]any{"total": total, "online": online, "offline": offline,
		"revoked": revoked, "neverScanned": neverScanned, "staleInventory": stale, "osCounts": counts}
	if user.Can("assets.read") {
		result["unlinked"] = unlinked
	}
	if user.Can("agents.enroll") {
		var pending int64
		if err := pool.QueryRow(r.Context(), "SELECT count(*) FROM agent_enrollment WHERE consumed_at IS NULL AND revoked_at IS NULL AND expires_at>now()").Scan(&pending); err != nil {
			agentUnavailable(w, r)
			return
		}
		result["pendingTokens"] = pending
	}
	reply(w, 200, result)
}
