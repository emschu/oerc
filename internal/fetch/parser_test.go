// oerc, alias oer-collector
// Copyright (C) 2021-2026 emschu[aet]mailbox.org
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as
// published by the Free Software Foundation, either version 3 of the
// License, or (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
// GNU Affero General Public License for more details.
//
// You should have received a copy of the GNU Affero General Public
// License along with this program.
// If not, see <https://www.gnu.org/licenses/>.

package fetch

import (
	"testing"
	"time"

	"github.com/emschu/oerc/internal/config"
)

func TestDaysInFuture(t *testing.T) {
	p := Parser{}
	now := time.Now()
	tomorrow := now.Add(25 * time.Hour)
	yesterday := now.Add(-25 * time.Hour)

	if !p.IsMoreThanXDaysInFuture(&now, 0) || !p.IsMoreThanXDaysInPast(&now, 0) {
		t.Fatal("invalid zero-day calculation")
	}
	if p.IsMoreThanXDaysInFuture(&now, 1) || p.IsMoreThanXDaysInPast(&now, 1) {
		t.Fatal("invalid calculation for the current day")
	}
	if !p.IsMoreThanXDaysInFuture(&tomorrow, 1) || !p.IsMoreThanXDaysInPast(&yesterday, 1) {
		t.Fatal("invalid calculation for a one-day difference")
	}
	if p.IsMoreThanXDaysInFuture(&tomorrow, 2) || p.IsMoreThanXDaysInPast(&yesterday, 2) {
		t.Fatal("invalid calculation for a two-day allowance")
	}
}

func TestDefaultWindowPaddedUnderflow(t *testing.T) {
	cfg := config.AppConfig{DaysInPast: 0, DaysInFuture: 7, TimeZone: "UTC"}
	window, ok := NewDefaultWindowPadded(cfg, 1).(*DefaultWindow)
	if !ok {
		t.Fatal("unexpected window type")
	}
	if window.DaysInPast != 0 {
		t.Fatalf("days in past must be capped at 0, was %d", window.DaysInPast)
	}
	if window.DaysInFuture != 8 {
		t.Fatalf("days in future must be padded, was %d", window.DaysInFuture)
	}
	cfg.DaysInPast = 5
	window = NewDefaultWindowPadded(cfg, 1).(*DefaultWindow)
	if window.DaysInPast != 4 {
		t.Fatalf("days in past must be reduced by padding, was %d", window.DaysInPast)
	}
}

func TestSpecificWindowDates(t *testing.T) {
	start := time.Date(2026, 3, 2, 20, 0, 0, 0, time.UTC)
	end := time.Date(2026, 3, 4, 3, 0, 0, 0, time.UTC)
	dates := *NewSpecificWindow(start, end).Dates()
	if len(dates) != 3 {
		t.Fatalf("expected 3 calendar days, got %d", len(dates))
	}
	for _, day := range dates {
		if day.Hour() != 0 || day.Minute() != 0 {
			t.Fatalf("days must be normalized to midnight, got %s", day)
		}
	}
}
