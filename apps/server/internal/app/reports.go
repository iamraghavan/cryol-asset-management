package app

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func mountReports(r chi.Router, pool *pgxpool.Pool) {
	r.Get("/api/v1/reports/{kind}", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := authorize(w, r, pool, "reports.read"); !ok {
			return
		}
		kind := chi.URLParam(r, "kind")
		permission := "hardware.read"
		if kind == "software" {
			permission = "software.read"
		}
		if _, ok := authorize(w, r, pool, permission); !ok {
			return
		}
		if kind == "changes" {
			if _, ok := authorize(w, r, pool, "software.read"); !ok {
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
			"hardware": `SELECT jsonb_build_object('agentId',a.id,'hostname',d.hostname,'osFamily',d.os_family,'manufacturer',s.payload->>'manufacturer','model',s.payload->>'model','serial',s.payload->>'serial','cpu',s.payload->>'cpuModel','memoryBytes',s.payload->'memoryBytes','volumes',s.payload->'volumes','network',s.payload->'network','scannedAt',s.scanned_at)
FROM endpoint_agent a JOIN inventory_device d ON d.id=a.device_id
JOIN LATERAL(SELECT payload,scanned_at FROM inventory_snapshot WHERE agent_id=a.id ORDER BY scanned_at DESC,received_at DESC,run_id DESC LIMIT 1)s ON true
WHERE strpos(lower(d.hostname),lower($1))>0 ORDER BY d.hostname,a.id LIMIT 51 OFFSET $2`,
			"software": `SELECT jsonb_build_object('agentId',a.id,'hostname',d.hostname,'name',p->>'name','version',p->>'version','publisher',p->>'publisher','source',p->>'source','scannedAt',s.scanned_at)
FROM endpoint_agent a JOIN inventory_device d ON d.id=a.device_id
JOIN LATERAL(SELECT payload,scanned_at FROM inventory_snapshot WHERE agent_id=a.id AND payload->>'softwareStatus'='complete' ORDER BY scanned_at DESC,received_at DESC,run_id DESC LIMIT 1)s ON true
CROSS JOIN LATERAL jsonb_array_elements(coalesce(s.payload->'software','[]'::jsonb))p
WHERE strpos(lower(d.hostname||' '||coalesce(p->>'name','')),lower($1))>0 ORDER BY d.hostname,p->>'name',p->>'source',p->>'id',a.id LIMIT 51 OFFSET $2`,
			"changes": `WITH normalized AS (
SELECT agent_id,scanned_at,received_at,run_id,
jsonb_build_object('cpu',payload->'cpuModel','cpus',payload->'logicalCpus','memory',payload->'memoryBytes','manufacturer',payload->'manufacturer','model',payload->'model','serial',payload->'serial','firmware',payload->'firmwareVersion',
'volumes',(SELECT jsonb_agg(jsonb_build_object('mount',v->'mount','capacity',v->'capacityBytes') ORDER BY v->>'mount') FROM jsonb_array_elements(coalesce(payload->'volumes','[]'::jsonb))v),
'network',(SELECT jsonb_agg(jsonb_build_object('name',n->'name','mac',n->'mac','addresses',coalesce((SELECT jsonb_agg(addr ORDER BY addr) FROM jsonb_array_elements(coalesce(n->'addresses','[]'::jsonb))addr),'[]'::jsonb)) ORDER BY n->>'name',n->>'mac') FROM jsonb_array_elements(coalesce(payload->'network','[]'::jsonb))n)) hardware,
CASE WHEN payload->>'softwareStatus'='complete' THEN coalesce((SELECT jsonb_agg(p ORDER BY p->>'source',p->>'id',p->>'name',p->>'version') FROM jsonb_array_elements(coalesce(payload->'software','[]'::jsonb))p),'[]'::jsonb) END software
FROM inventory_snapshot
), hardware_history AS (
SELECT *,lag(hardware) OVER(PARTITION BY agent_id ORDER BY scanned_at,received_at,run_id) previous_hardware FROM normalized
), software_history AS (
SELECT agent_id,run_id,software,lag(software) OVER(PARTITION BY agent_id ORDER BY scanned_at,received_at,run_id) previous_software FROM normalized WHERE software IS NOT NULL
)
SELECT jsonb_build_object('agentId',a.id,'hostname',d.hostname,'scannedAt',h.scanned_at,
'hardwareChanged',h.previous_hardware IS NOT NULL AND h.hardware IS DISTINCT FROM h.previous_hardware,
'softwareChanged',coalesce(s.previous_software IS NOT NULL AND s.software IS DISTINCT FROM s.previous_software,false))
FROM hardware_history h JOIN endpoint_agent a ON a.id=h.agent_id JOIN inventory_device d ON d.id=a.device_id
LEFT JOIN software_history s ON s.agent_id=h.agent_id AND s.run_id=h.run_id
WHERE strpos(lower(d.hostname),lower($1))>0 AND
((h.previous_hardware IS NOT NULL AND h.hardware IS DISTINCT FROM h.previous_hardware) OR
(s.previous_software IS NOT NULL AND s.software IS DISTINCT FROM s.previous_software))
ORDER BY h.scanned_at DESC,h.received_at DESC,h.run_id,a.id LIMIT 51 OFFSET $2`,
		}
		query, exists := queries[kind]
		if !exists {
			fail(w, r, 404, "REPORT_NOT_FOUND", "Choose hardware, software or changes.")
			return
		}
		serveOperationRows(w, r, pool, query, q, (page-1)*50)
	})
}
