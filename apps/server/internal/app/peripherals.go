package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/cryol/cryol-asset-management/apps/server/internal/inventory"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// The caller holds the endpoint_agent row lock. Only newer complete observations
// may change connection state; unavailable collectors never imply disconnection.
func applyPeripheralReport(ctx context.Context, tx pgx.Tx, agent string, report inventory.PeripheralReport) error {
	body, err := json.Marshal(report)
	if err != nil {
		return err
	}
	digest := sha256.Sum256(body)
	tag, err := tx.Exec(ctx, `INSERT INTO peripheral_report(agent_id,run_id,scanned_at,status,digest) VALUES($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`, agent, report.RunID, report.ScannedAt, report.Status, digest[:])
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		var same bool
		if err := tx.QueryRow(ctx, "SELECT digest=$3 FROM peripheral_report WHERE agent_id=$1 AND run_id=$2", agent, report.RunID, digest[:]).Scan(&same); err != nil {
			return err
		}
		if !same {
			return errAgentConflict
		}
		return nil
	}
	if report.Status != "complete" {
		return nil
	}
	var last *time.Time
	if err := tx.QueryRow(ctx, "SELECT peripheral_observed_at FROM endpoint_agent WHERE id=$1", agent).Scan(&last); err != nil {
		return err
	}
	if last != nil && !report.ScannedAt.After(*last) {
		return nil
	}
	keys := []string{}
	for _, d := range report.Devices {
		keys = append(keys, d.ID)
		var connected bool
		err := tx.QueryRow(ctx, "SELECT connected FROM peripheral_device WHERE agent_id=$1 AND device_key=$2", agent, d.ID).Scan(&connected)
		kind := ""
		isNew := false
		if errors.Is(err, pgx.ErrNoRows) {
			isNew = true
			if last == nil {
				kind = "discovered"
			} else {
				kind = "connected"
			}
		} else if err != nil {
			return err
		} else if !connected {
			kind = "connected"
		}
		_, err = tx.Exec(ctx, `INSERT INTO peripheral_device(agent_id,device_key,name,class,transport,manufacturer,serial,health,connected,first_seen,last_seen,changed_at)
         VALUES($1,$2,$3,$4,$5,$6,$7,$8,true,$9,$9,$9) ON CONFLICT(organization_id,agent_id,device_key) DO UPDATE SET
         name=excluded.name,class=excluded.class,transport=excluded.transport,manufacturer=excluded.manufacturer,serial=excluded.serial,health=excluded.health,
         connected=true,last_seen=excluded.last_seen,changed_at=CASE WHEN NOT peripheral_device.connected THEN excluded.changed_at ELSE peripheral_device.changed_at END`, agent, d.ID, d.Name, d.Class, d.Transport, d.Manufacturer, d.Serial, d.Health, report.ScannedAt)
		if err != nil {
			return err
		}
		if kind != "" {
			if err := recordPeripheralEvent(ctx, tx, agent, d.ID, kind, report.ScannedAt, isNew); err != nil {
				return err
			}
		}
	}
	rows, err := tx.Query(ctx, `UPDATE peripheral_device SET connected=false,changed_at=$3 WHERE agent_id=$1 AND connected AND NOT(device_key=ANY($2::text[])) RETURNING device_key`, agent, keys, report.ScannedAt)
	if err != nil {
		return err
	}
	removed, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (string, error) { var key string; err := row.Scan(&key); return key, err })
	if err != nil {
		return err
	}
	for _, key := range removed {
		if err := recordPeripheralEvent(ctx, tx, agent, key, "disconnected", report.ScannedAt, false); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, "UPDATE endpoint_agent SET peripheral_observed_at=$2 WHERE id=$1", agent, report.ScannedAt)
	return err
}

func writePeripherals(w http.ResponseWriter, r *http.Request, pool *pgxpool.Pool) {
	hash, ok := bearerDigest(r)
	if !ok {
		invalidAgent(w, r)
		return
	}
	// Bound the report separately from full software inventory.
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	var report inventory.PeripheralReport
	if !decodePeripheral(w, r, &report) {
		return
	}
	var run pgtype.UUID
	if report.Validate(time.Now()) != nil || run.Scan(report.RunID) != nil || !run.Valid || run.Bytes == [16]byte{} {
		fail(w, r, 422, "INVALID_PERIPHERALS", "The peripheral report is invalid.")
		return
	}
	err := pgx.BeginFunc(r.Context(), pool, func(tx pgx.Tx) error {
		var agent string
		if err := tx.QueryRow(r.Context(), "SELECT id::text FROM endpoint_agent WHERE token_digest=$1 AND revoked_at IS NULL FOR UPDATE", hash[:]).Scan(&agent); err != nil {
			return err
		}
		if err := applyPeripheralReport(r.Context(), tx, agent, report); err != nil {
			return err
		}
		_, err := tx.Exec(r.Context(), "UPDATE endpoint_agent SET last_seen=now() WHERE id=$1", agent)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		invalidAgent(w, r)
		return
	}
	if errors.Is(err, errAgentConflict) {
		fail(w, r, 409, "RUN_CONFLICT", "Report ID already used with different data.")
		return
	}
	if err != nil {
		agentUnavailable(w, r)
		return
	}
	reply(w, 200, map[string]string{"status": "accepted"})
}

func decodePeripheral(w http.ResponseWriter, r *http.Request, p *inventory.PeripheralReport) bool {
	if strings.Split(r.Header.Get("Content-Type"), ";")[0] != "application/json" {
		fail(w, r, 415, "JSON_REQUIRED", "Send an application/json request.")
		return false
	}
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if decoder.Decode(p) != nil {
		fail(w, r, 400, "INVALID_REQUEST", "Invalid peripheral report JSON.")
		return false
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		fail(w, r, 400, "INVALID_REQUEST", "Invalid trailing JSON.")
		return false
	}
	return true
}

func MountPeripherals(r chi.Router, pool *pgxpool.Pool) {
	MountEndpointContext(r, pool)
	r.Group(func(r chi.Router) {
		r.Use(http.NewCrossOriginProtection().Handler)
		r.Get("/api/v1/peripherals", func(w http.ResponseWriter, r *http.Request) { listPeripherals(w, r, pool, false) })
		r.Get("/api/v1/peripheral-events", func(w http.ResponseWriter, r *http.Request) { listPeripherals(w, r, pool, true) })
		r.Get("/api/v1/peripherals/summary", func(w http.ResponseWriter, r *http.Request) { readPeripheralSummary(w, r, pool) })
		r.Post("/api/v1/peripheral-events/{event}/acknowledge", func(w http.ResponseWriter, r *http.Request) {
			user, ok := authorize(w, r, pool, "peripherals.manage")
			if !ok {
				return
			}
			id, err := strconv.ParseInt(chi.URLParam(r, "event"), 10, 64)
			if err != nil || id < 1 {
				fail(w, r, 400, "INVALID_EVENT", "Invalid event identifier.")
				return
			}
			tag, err := pool.Exec(r.Context(), `WITH changed AS (UPDATE peripheral_event SET acknowledged_at=now(),acknowledged_by=$2 WHERE id=$1 AND acknowledged_at IS NULL AND resolved_at IS NULL AND kind<>'discovered' RETURNING id)
             INSERT INTO audit_log(actor_id,event) SELECT $2,'peripheral.acknowledged:'||id::text FROM changed`, id, user.ID)
			if err != nil {
				agentUnavailable(w, r)
				return
			}
			if tag.RowsAffected() == 0 {
				fail(w, r, 409, "EVENT_CHANGED", "This event is missing or already acknowledged.")
				return
			}
			reply(w, 200, map[string]string{"status": "acknowledged"})
		})
	})
}
func listPeripherals(w http.ResponseWriter, r *http.Request, pool *pgxpool.Pool, events bool) {
	readContextPeripherals(w, r, pool, events)
}
