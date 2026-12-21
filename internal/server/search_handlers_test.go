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

package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/emschu/oerc/internal/model"
)

func firstChannel(t *testing.T, s *Server) model.Channel {
	t.Helper()
	channels, err := s.Store.GetChannels(t.Context())
	if err != nil || len(*channels) == 0 {
		t.Fatalf("no channels present: %v", err)
	}
	return (*channels)[0]
}

func allChannels(t *testing.T, s *Server) *[]model.Channel {
	t.Helper()
	channels, err := s.Store.GetChannels(t.Context())
	if err != nil {
		t.Fatalf("get channels: %v", err)
	}
	return channels
}

func createSearchEntry(t *testing.T, s *Server, channel *model.Channel, title string, start time.Time, duration time.Duration) model.ProgramEntry {
	t.Helper()
	end := start.Add(duration)
	entry := model.ProgramEntry{
		ManagedRecord: model.ManagedRecord{
			Title: title,
			Hash:  model.BuildHash([]string{"search-test", title, start.Format(time.RFC3339)}),
		},
		StartDateTime: &start, EndDateTime: &end, ChannelID: channel.ID,
	}
	if err := s.Store.DB.Create(&entry).Error; err != nil {
		t.Fatalf("create program item: %v", err)
	}
	return entry
}

func decodeSearchEntries(t *testing.T, recorder *httptest.ResponseRecorder) []model.ProgramEntry {
	t.Helper()
	var entries []model.ProgramEntry
	if err := json.Unmarshal(recorder.Body.Bytes(), &entries); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return entries
}

// searchResultIDs returns the ids of the given program entries in order of appearance
func searchResultIDs(entries []model.ProgramEntry) []uint {
	ids := make([]uint, 0, len(entries))
	for _, entry := range entries {
		ids = append(ids, entry.ID)
	}
	return ids
}

func containsAllIDs(ids []uint, expected ...model.ProgramEntry) bool {
	for _, entry := range expected {
		found := false
		for _, id := range ids {
			if id == entry.ID {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func TestGetSearchHandlerTimeRangeFiltering(t *testing.T) {
	s := newTestServer(t)
	channel := firstChannel(t, s)

	// the requested range starts 24 and ends 48 hours from now
	now := time.Now().UTC().Truncate(time.Minute)
	from := now.Add(24 * time.Hour)
	to := now.Add(48 * time.Hour)

	inside := createSearchEntry(t, s, &channel, "searchtest inside", now.Add(30*time.Hour), time.Hour)
	overlappingStart := createSearchEntry(t, s, &channel, "searchtest overlapping start", now.Add(23*time.Hour+30*time.Minute), time.Hour)
	overlappingEnd := createSearchEntry(t, s, &channel, "searchtest overlapping end", now.Add(47*time.Hour+30*time.Minute), time.Hour)
	before := createSearchEntry(t, s, &channel, "searchtest before", now.Add(22*time.Hour), time.Hour)
	after := createSearchEntry(t, s, &channel, "searchtest after", now.Add(49*time.Hour), time.Hour)

	query := fmt.Sprintf("?query=searchtest&from=%s&to=%s", from.Format(time.RFC3339), to.Format(time.RFC3339))
	recorder := performGet(s, "/api/v2/search"+query, s.getSearchHandler)
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", recorder.Code, recorder.Body.String())
	}

	entries := decodeSearchEntries(t, recorder)
	ids := searchResultIDs(entries)
	if len(ids) != 3 {
		t.Fatalf("expected 3 entries (inside, overlapping the range boundaries), got %d: %v", len(ids), ids)
	}
	if !containsAllIDs(ids, inside, overlappingStart, overlappingEnd) {
		t.Fatalf("expected the entries inside and overlapping the range, got %v", ids)
	}
	if containsAllIDs(ids, before, after) {
		t.Fatalf("the entries before and after the range must not be returned, got %v", ids)
	}
	// the results must be ordered ascending by start date time
	if !(entries[0].ID == overlappingStart.ID && entries[1].ID == inside.ID && entries[2].ID == overlappingEnd.ID) {
		t.Fatalf("expected the entries ordered by start date time ascending, got %v", ids)
	}
}

func TestGetSearchHandlerChannelFilter(t *testing.T) {
	s := newTestServer(t)
	channels := *allChannels(t, s)
	if len(channels) < 2 {
		t.Fatalf("expected at least two channels for this test, got %d", len(channels))
	}
	firstChannel, secondChannel := channels[0], channels[1]

	now := time.Now().UTC().Truncate(time.Minute)
	from := now.Add(-time.Hour)
	to := now.Add(24 * time.Hour)

	firstEntry := createSearchEntry(t, s, &firstChannel, "searchtest first channel", now, time.Hour)
	secondEntry := createSearchEntry(t, s, &secondChannel, "searchtest second channel", now.Add(2*time.Hour), time.Hour)

	// a specific channel id must restrict the results
	query := fmt.Sprintf("?query=searchtest&from=%s&to=%s&channel_id=%d", from.Format(time.RFC3339), to.Format(time.RFC3339), secondChannel.ID)
	recorder := performGet(s, "/api/v2/search"+query, s.getSearchHandler)
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", recorder.Code, recorder.Body.String())
	}
	entries := decodeSearchEntries(t, recorder)
	ids := searchResultIDs(entries)
	if len(ids) != 1 || ids[0] != secondEntry.ID {
		t.Fatalf("expected only the entry of channel %d, got %v", secondChannel.ID, ids)
	}

	// channel id 0 must return the entries of all channels
	queryAll := fmt.Sprintf("?query=searchtest&from=%s&to=%s&channel_id=0", from.Format(time.RFC3339), to.Format(time.RFC3339))
	recorderAll := performGet(s, "/api/v2/search"+queryAll, s.getSearchHandler)
	if recorderAll.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", recorderAll.Code, recorderAll.Body.String())
	}
	idsAll := searchResultIDs(decodeSearchEntries(t, recorderAll))
	if !containsAllIDs(idsAll, firstEntry, secondEntry) {
		t.Fatalf("expected the entries of all channels, got %v", idsAll)
	}
}

func TestGetSearchHandlerDefaultTimeRange(t *testing.T) {
	s := newTestServer(t)
	s.App.Config.SearchDaysInFuture = 5
	channel := firstChannel(t, s)
	now := time.Now().UTC().Truncate(time.Minute)

	recent := createSearchEntry(t, s, &channel, "searchtest recent", now.Add(-2*time.Hour), time.Hour)
	threeDaysAgo := createSearchEntry(t, s, &channel, "searchtest three days ago", now.Add(-72*time.Hour), time.Hour)
	inHorizon := createSearchEntry(t, s, &channel, "searchtest in horizon", now.Add(48*time.Hour), time.Hour)
	beyondHorizon := createSearchEntry(t, s, &channel, "searchtest beyond horizon", now.Add(8*24*time.Hour), time.Hour)

	recorder := performGet(s, "/api/v2/search"+"?query=searchtest", s.getSearchHandler)
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", recorder.Code, recorder.Body.String())
	}
	ids := searchResultIDs(decodeSearchEntries(t, recorder))
	if !containsAllIDs(ids, recent, inHorizon) {
		t.Fatalf("expected the recent entry and the entry within the configured horizon, got %v", ids)
	}
	if containsAllIDs(ids, threeDaysAgo) {
		t.Fatalf("the entry of three days ago must be outside the default range, got %v", ids)
	}
	if containsAllIDs(ids, beyondHorizon) {
		t.Fatalf("the entry beyond the configured horizon must not be returned, got %v", ids)
	}
}

func TestGetSearchHandlerSingleBoundaryDefaults(t *testing.T) {
	s := newTestServer(t)
	channel := firstChannel(t, s)
	now := time.Now().UTC().Truncate(time.Minute)

	// only 'from' is given, 'to' defaults to the maximum range of 21 days
	fromOnly := fmt.Sprintf("?query=searchtest&from=%s", now.Format(time.RFC3339))
	recorder := performGet(s, "/api/v2/search"+fromOnly, s.getSearchHandler)
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", recorder.Code, recorder.Body.String())
	}

	withinMaxRange := createSearchEntry(t, s, &channel, "searchtest within max range", now.Add(10*24*time.Hour), time.Hour)
	beyondMaxRange := createSearchEntry(t, s, &channel, "searchtest beyond max range", now.Add(30*24*time.Hour), time.Hour)
	beforeFrom := createSearchEntry(t, s, &channel, "searchtest before from", now.Add(-2*24*time.Hour), time.Hour)

	recorder = performGet(s, "/api/v2/search"+fromOnly, s.getSearchHandler)
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", recorder.Code, recorder.Body.String())
	}
	ids := searchResultIDs(decodeSearchEntries(t, recorder))
	if !containsAllIDs(ids, withinMaxRange) {
		t.Fatalf("expected the entry within the maximum range, got %v", ids)
	}
	if containsAllIDs(ids, beyondMaxRange, beforeFrom) {
		t.Fatalf("entries outside the defaulted range must not be returned, got %v", ids)
	}

	// only 'to' is given, 'from' defaults to the maximum range of 21 days
	toTime := now.Add(10 * 24 * time.Hour)
	insideToOnly := createSearchEntry(t, s, &channel, "searchtest inside to only", now.Add(-10*24*time.Hour), time.Hour)
	outsideToOnly := createSearchEntry(t, s, &channel, "searchtest outside to only", now.Add(-20*24*time.Hour), time.Hour)

	toOnly := fmt.Sprintf("?query=searchtest&to=%s", toTime.Format(time.RFC3339))
	recorderTo := performGet(s, "/api/v2/search"+toOnly, s.getSearchHandler)
	if recorderTo.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", recorderTo.Code, recorderTo.Body.String())
	}
	idsTo := searchResultIDs(decodeSearchEntries(t, recorderTo))
	if !containsAllIDs(idsTo, withinMaxRange, insideToOnly) {
		t.Fatalf("expected the entries within the defaulted range, got %v", idsTo)
	}
	if containsAllIDs(idsTo, outsideToOnly, beyondMaxRange, beforeFrom) {
		t.Fatalf("entries outside the defaulted range must not be returned, got %v", idsTo)
	}
}
