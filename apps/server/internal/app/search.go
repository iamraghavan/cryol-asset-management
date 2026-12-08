package app

import (
	"bytes"
	"encoding/json"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
	"unicode/utf8"
)

// Search uses the external index only as a source of candidate identifiers.
// Every displayed record is reloaded through the authenticated tenant's RLS pool.
func MountSearch(r chi.Router, pool *pgxpool.Pool) {
	r.Get("/api/v1/search", func(w http.ResponseWriter, r *http.Request) {
		user, ok := authorize(w, r, pool, "")
		if !ok {
			return
		}
		allowed := []string{}
		if user.Can("assets.read") {
			allowed = append(allowed, "asset")
		}
		if user.Can("agents.read") {
			allowed = append(allowed, "endpoint")
		}
		if user.Can("peripherals.read") {
			allowed = append(allowed, "peripheral")
		}
		if len(allowed) == 0 {
			fail(w, r, 403, "SEARCH_FORBIDDEN", "You do not have access to searchable records.")
			return
		}
		q := strings.TrimSpace(r.URL.Query().Get("q"))
		if utf8.RuneCountInString(q) > 120 || strings.ContainsRune(q, 0) {
			fail(w, r, 400, "INVALID_SEARCH", "Use a search of at most 120 characters.")
			return
		}
		keys := []string{}
		indexed := false
		if address := os.Getenv("CRYOL_OPENSEARCH_URL"); address != "" && q != "" {
			base, err := url.Parse(address)
			if err == nil && base.User == nil && (base.Scheme == "https" || (base.Scheme == "http" && (base.Hostname() == "localhost" || base.Hostname() == "127.0.0.1" || os.Getenv("CRYOL_INTERNAL_NETWORK") == "1"))) {
				var instance, organization string
				if pool.QueryRow(r.Context(), "SELECT i.id::text,cryol_organization_id()::text FROM installation_info i WHERE singleton").Scan(&instance, &organization) == nil {
					body, _ := json.Marshal(map[string]any{"size": 50, "_source": []string{"key"}, "query": map[string]any{"bool": map[string]any{"filter": map[string]any{"terms": map[string]any{"kind": allowed}}, "must": map[string]any{"simple_query_string": map[string]any{"query": q, "fields": []string{"name^2", "tags", "serial"}, "flags": "NONE", "default_operator": "and"}}}}})
					base.Path = "/cryol-" + strings.ReplaceAll(instance, "-", "") + "-" + strings.ReplaceAll(organization, "-", "") + "/_search"
					base.RawQuery = ""
					base.Fragment = ""
					request, _ := http.NewRequestWithContext(r.Context(), http.MethodPost, base.String(), bytes.NewReader(body))
					request.Header.Set("Content-Type", "application/json")
					request.SetBasicAuth(os.Getenv("CRYOL_OPENSEARCH_USER"), os.Getenv("CRYOL_OPENSEARCH_PASSWORD"))
					response, err := (&http.Client{Timeout: 2 * time.Second}).Do(request)
					if err == nil {
						var results struct {
							Hits struct {
								Hits []struct {
									Source struct {
										Key string `json:"key"`
									} `json:"_source"`
								} `json:"hits"`
							} `json:"hits"`
						}
						if response.StatusCode == 200 && json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&results) == nil {
							indexed = true
							for _, hit := range results.Hits.Hits {
								keys = append(keys, hit.Source.Key)
							}
						}
						response.Body.Close()
					}
				}
			}
		}
		rows, err := pool.Query(r.Context(), `WITH records AS (
    SELECT 'asset' kind,id::text key,id::text route_key,asset_number||' '||name name,tags,coalesce(serial_number,'') serial FROM asset WHERE archived_at IS NULL AND 'asset'=ANY($2::text[])
    UNION ALL SELECT 'endpoint',d.id::text,a.id::text,d.hostname,d.tags,'' FROM inventory_device d JOIN endpoint_agent a ON a.device_id=d.id WHERE 'endpoint'=ANY($2::text[])
    UNION ALL SELECT 'peripheral',agent_id::text||':'||device_key,agent_id::text||':'||device_key,name,tags,coalesce(serial,'') FROM peripheral_device p WHERE 'peripheral'=ANY($2::text[]) AND `+userPeripheralSQL("p", false)+`
   ) SELECT kind,route_key,name,tags FROM records WHERE ($3 AND key=ANY($4::text[])) OR (NOT $3 AND ($1='' OR strpos(lower(name||' '||serial||' '||array_to_string(tags,' ')),lower($1))>0)) ORDER BY kind,name,key LIMIT 50`, q, allowed, indexed, keys)
		if err != nil {
			fail(w, r, 503, "SEARCH_UNAVAILABLE", "Search is temporarily unavailable.")
			return
		}
		items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
			var kind, key, name string
			var tags []string
			err := row.Scan(&kind, &key, &name, &tags)
			return map[string]any{"kind": kind, "key": key, "name": name, "tags": tags}, err
		})
		if err != nil {
			agentUnavailable(w, r)
			return
		}
		if items == nil {
			items = []map[string]any{}
		}
		reply(w, 200, map[string]any{"items": items, "source": map[bool]string{true: "opensearch", false: "postgresql"}[indexed], "eventuallyConsistent": indexed})
	})
}
