package app

import (
	"encoding/json"
	"fmt"
	"github.com/cryol/cryol-asset-management/apps/server/internal/auth"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http"
	"strconv"
	"time"
)

func streamPeripheralEvents(w http.ResponseWriter, r *http.Request, pool *pgxpool.Pool) {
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
	var cursor int64
	if last := r.Header.Get("Last-Event-ID"); last != "" {
		var err error
		cursor, err = strconv.ParseInt(last, 10, 64)
		if err != nil || cursor < 0 {
			fail(w, r, 400, "INVALID_CURSOR", "Invalid notification cursor.")
			return
		}
	} else {
		if err := pool.QueryRow(r.Context(), "SELECT coalesce(max(id),0) FROM peripheral_event WHERE ($1='' OR agent_id=NULLIF($1,'')::uuid)", agent).Scan(&cursor); err != nil {
			agentUnavailable(w, r)
			return
		}
	}
	controller := http.NewResponseController(w)
	if err := controller.SetWriteDeadline(time.Time{}); err != nil && err != http.ErrNotSupported {
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("X-Accel-Buffering", "no")
	if _, err := fmt.Fprintf(w, "id: %d\ndata: {\"ready\":true}\n\n", cursor); err != nil {
		return
	}
	if err := controller.Flush(); err != nil {
		return
	}
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			user, err := auth.Current(r.Context(), pool, readToken(r))
			if err != nil || !user.Can("peripherals.read") {
				return
			}
			var id int64
			var data json.RawMessage
			err = pool.QueryRow(r.Context(), `SELECT e.id,jsonb_build_object('agentId',e.agent_id,'hostname',d.hostname,'name',e.name,'kind',e.kind,'severity',e.severity,'isNew',e.is_new,'observedAt',e.observed_at)
          FROM peripheral_event e JOIN endpoint_agent a ON a.id=e.agent_id JOIN inventory_device d ON d.id=a.device_id WHERE e.id>$1 AND ($2='' OR e.agent_id=NULLIF($2,'')::uuid) AND (`+inventoryViewSQL("e", view, true)+`) ORDER BY e.id DESC LIMIT 1`, cursor, agent).Scan(&id, &data)
			if err == pgx.ErrNoRows {
				if _, err := fmt.Fprint(w, ": keepalive\n\n"); err != nil {
					return
				}
			} else if err != nil {
				return
			} else {
				cursor = id
				if _, err := fmt.Fprintf(w, "id: %d\ndata: %s\n\n", id, data); err != nil {
					return
				}
			}
			if err := controller.Flush(); err != nil {
				return
			}
		}
	}
}
