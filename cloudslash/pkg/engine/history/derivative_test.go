// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package history

import (
	"strings"
	"testing"
	"time"
)

func TestAnalyzeInsufficientHistoryIsNeutral(t *testing.T) {
	if got := Analyze(nil, 0).CurrentBurnRate; got != 0 {
		t.Errorf("nil history burn = %v, want 0", got)
	}
	if got := Analyze([]Snapshot{{Timestamp: 5, TotalMonthlyCost: 9}}, 0).CurrentBurnRate; got != 0 {
		t.Errorf("single-entry history burn = %v, want 0", got)
	}
}

func TestAnalyzeZeroTimeDelta(t *testing.T) {
	hist := []Snapshot{
		{Timestamp: 10, TotalMonthlyCost: 50},
		{Timestamp: 10, TotalMonthlyCost: 50},
	}
	r := Analyze(hist, 0)
	if r.CurrentBurnRate != 50 {
		t.Errorf("burn = %v, want 50", r.CurrentBurnRate)
	}
	if r.Velocity != 0 {
		t.Errorf("velocity with zero delta = %v, want 0", r.Velocity)
	}
}

func TestAnalyzeVelocity(t *testing.T) {
	// 1h apart: 1000 -> 1200, so velocity is +200/hr.
	hist := []Snapshot{
		{Timestamp: 0, TotalMonthlyCost: 1000},
		{Timestamp: 3600, TotalMonthlyCost: 1200},
	}
	r := Analyze(hist, 0)
	if r.CurrentBurnRate != 1200 {
		t.Errorf("burn = %v, want 1200", r.CurrentBurnRate)
	}
	if r.Velocity != 200 {
		t.Errorf("velocity = %v, want 200", r.Velocity)
	}
	if len(r.Alerts) != 0 {
		t.Errorf("expected no alerts for mild velocity, got %v", r.Alerts)
	}
}

func TestAnalyzeEmitsCriticalSpendSpikeAlert(t *testing.T) {
	// 0 -> 2500 in one hour: velocity well over the 1000 threshold.
	hist := []Snapshot{
		{Timestamp: 0, TotalMonthlyCost: 0},
		{Timestamp: 3600, TotalMonthlyCost: 2500},
	}
	r := Analyze(hist, 10000)
	if r.Velocity != 2500 {
		t.Errorf("velocity = %v, want 2500", r.Velocity)
	}
	if !stringInPrefix(r.Alerts, "[CRITICAL]") {
		t.Errorf("expected a CRITICAL spend-spike alert, got %v", r.Alerts)
	}
}

func TestAnalyzeAcceleration(t *testing.T) {
	// Three hourly points: 100 -> 300 -> 900.
	// v1 = 200/hr, v2 = 600/hr, a = (600-200) = 400/h^2.
	hist := []Snapshot{
		{Timestamp: 0, TotalMonthlyCost: 100},
		{Timestamp: 3600, TotalMonthlyCost: 300},
		{Timestamp: 7200, TotalMonthlyCost: 900},
	}
	r := Analyze(hist, 0)
	if r.Velocity != 600 {
		t.Errorf("velocity = %v, want 600", r.Velocity)
	}
	if r.Acceleration != 400 {
		t.Errorf("acceleration = %v, want 400", r.Acceleration)
	}
}

func TestAnalyzeTimeToBankrupt(t *testing.T) {
	// velocity +100/hr from 100 -> 200; budget 500 leaves 300 headroom => 3h.
	hist := []Snapshot{
		{Timestamp: 0, TotalMonthlyCost: 100},
		{Timestamp: 3600, TotalMonthlyCost: 200},
	}
	r := Analyze(hist, 500)
	if r.TimeToBankrupt != 3*time.Hour {
		t.Errorf("time-to-bankrupt = %v, want 3h", r.TimeToBankrupt)
	}
	if !stringInPrefix(r.Alerts, "[CRITICAL]") {
		t.Errorf("expected a budget-exhaustion alert (TTB < 24h), got %v", r.Alerts)
	}
}

// stringInPrefix reports whether any alert in al starts with prefix.
func stringInPrefix(al []string, prefix string) bool {
	for _, a := range al {
		if strings.HasPrefix(a, prefix) {
			return true
		}
	}
	return false
}
