package inventory

import (
	"errors"
	"time"
)

type Peripheral struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Class        string `json:"class"`
	Transport    string `json:"transport"`
	Manufacturer string `json:"manufacturer"`
	Serial       string `json:"serial"`
	Health       string `json:"health"`
}

type PeripheralReport struct {
	RunID     string       `json:"runId"`
	ScannedAt time.Time    `json:"scannedAt"`
	Status    string       `json:"status"`
	Devices   []Peripheral `json:"devices"`
}

func (p PeripheralReport) Validate(now time.Time) error {
	if p.ScannedAt.IsZero() || p.ScannedAt.After(now.Add(10*time.Minute)) || p.ScannedAt.Before(now.Add(-30*24*time.Hour)) ||
		(p.Status != "complete" && p.Status != "unavailable") || len(p.Devices) > 2048 || (p.Status == "unavailable" && len(p.Devices) > 0) {
		return errors.New("invalid peripheral report")
	}
	seen := map[string]bool{}
	for _, d := range p.Devices {
		if d.ID == "" || d.Name == "" || seen[d.ID] || !textOK(d.ID, 128) || !textOK(d.Name, 512) || !textOK(d.Class, 64) || !textOK(d.Transport, 64) || !textOK(d.Manufacturer, 512) || !textOK(d.Serial, 512) ||
			(d.Health != "ok" && d.Health != "error" && d.Health != "unknown") {
			return errors.New("invalid or duplicate peripheral")
		}
		seen[d.ID] = true
	}
	return nil
}
