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
package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

// createSearchTestEntry creates a program entry with the given title and broadcast time
func createSearchTestEntry(t *testing.T, channel *Channel, title string, start time.Time, duration time.Duration) ProgramEntry {
	t.Helper()
	end := start.Add(duration)
	entry := ProgramEntry{
		ManagedRecord: ManagedRecord{
			Title: title,
			Hash:  buildHash([]string{"search-test", title, start.Format(time.RFC3339)}),
		},
		StartDateTime: &start,
		EndDateTime:   &end,
		ChannelID:     channel.ID,
	}
	if err := getDb().Create(&entry).Error; err != nil {
		t.Fatalf("could not create program entry '%s': %v", title, err)
	}
	return entry
}

// performSearchRequest executes the search handler with the given query string
// and returns the recorder containing the response
func performSearchRequest(t *testing.T, queryString string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v2/search"+queryString, nil)
	getSearchHandler(c)
	return recorder
}

// decodeSearchResponse decodes a successful search response into a list of program entries
func decodeSearchResponse(t *testing.T, recorder *httptest.ResponseRecorder) []ProgramEntry {
	t.Helper()
	var entries []ProgramEntry
	if err := json.Unmarshal(recorder.Body.Bytes(), &entries); err != nil {
		t.Fatalf("could not decode the response as a json array: %v\nresponse: %.200s", err, recorder.Body.String())
	}
	return entries
}

// searchResultIDs returns the ids of the given program entries in order of appearance
func searchResultIDs(entries []ProgramEntry) []uint {
	ids := make([]uint, 0, len(entries))
	for _, entry := range entries {
		ids = append(ids, entry.ID)
	}
	return ids
}

func containsAllIDs(ids []uint, expected ...ProgramEntry) bool {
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
	setupIsolatedSqliteForTesting(t)
	channel := getOverlapTestChannel(t)

	// the requested range starts 24 and ends 48 hours from now
	now := time.Now().UTC().Truncate(time.Minute)
	from := now.Add(24 * time.Hour)
	to := now.Add(48 * time.Hour)

	inside := createSearchTestEntry(t, &channel, "searchtest inside", now.Add(30*time.Hour), time.Hour)
	overlappingStart := createSearchTestEntry(t, &channel, "searchtest overlapping start", now.Add(23*time.Hour+30*time.Minute), time.Hour)
	overlappingEnd := createSearchTestEntry(t, &channel, "searchtest overlapping end", now.Add(47*time.Hour+30*time.Minute), time.Hour)
	before := createSearchTestEntry(t, &channel, "searchtest before", now.Add(22*time.Hour), time.Hour)
	after := createSearchTestEntry(t, &channel, "searchtest after", now.Add(49*time.Hour), time.Hour)

	query := fmt.Sprintf("?query=searchtest&from=%s&to=%s", from.Format(time.RFC3339), to.Format(time.RFC3339))
	recorder := performSearchRequest(t, query)
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", recorder.Code, recorder.Body.String())
	}

	entries := decodeSearchResponse(t, recorder)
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
	setupIsolatedSqliteForTesting(t)
	channels := *mustGetChannels(t)
	if len(channels) < 2 {
		t.Fatalf("expected at least two channels for this test, got %d", len(channels))
	}
	firstChannel, secondChannel := channels[0], channels[1]

	now := time.Now().UTC().Truncate(time.Minute)
	from := now.Add(-time.Hour)
	to := now.Add(24 * time.Hour)

	firstEntry := createSearchTestEntry(t, &firstChannel, "searchtest first channel", now, time.Hour)
	secondEntry := createSearchTestEntry(t, &secondChannel, "searchtest second channel", now.Add(2*time.Hour), time.Hour)

	// a specific channel id must restrict the results
	query := fmt.Sprintf("?query=searchtest&from=%s&to=%s&channel_id=%d", from.Format(time.RFC3339), to.Format(time.RFC3339), secondChannel.ID)
	recorder := performSearchRequest(t, query)
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", recorder.Code, recorder.Body.String())
	}
	entries := decodeSearchResponse(t, recorder)
	ids := searchResultIDs(entries)
	if len(ids) != 1 || ids[0] != secondEntry.ID {
		t.Fatalf("expected only the entry of channel %d, got %v", secondChannel.ID, ids)
	}

	// channel id 0 must return the entries of all channels
	queryAll := fmt.Sprintf("?query=searchtest&from=%s&to=%s&channel_id=0", from.Format(time.RFC3339), to.Format(time.RFC3339))
	recorderAll := performSearchRequest(t, queryAll)
	if recorderAll.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", recorderAll.Code, recorderAll.Body.String())
	}
	idsAll := searchResultIDs(decodeSearchResponse(t, recorderAll))
	if !containsAllIDs(idsAll, firstEntry, secondEntry) {
		t.Fatalf("expected the entries of all channels, got %v", idsAll)
	}
}

func TestGetSearchHandlerDefaultTimeRange(t *testing.T) {
	setupIsolatedSqliteForTesting(t)
	appConf.SearchDaysInFuture = 5
	channel := getOverlapTestChannel(t)
	now := time.Now().UTC().Truncate(time.Minute)

	recent := createSearchTestEntry(t, &channel, "searchtest recent", now.Add(-2*time.Hour), time.Hour)
	threeDaysAgo := createSearchTestEntry(t, &channel, "searchtest three days ago", now.Add(-72*time.Hour), time.Hour)
	inHorizon := createSearchTestEntry(t, &channel, "searchtest in horizon", now.Add(48*time.Hour), time.Hour)
	beyondHorizon := createSearchTestEntry(t, &channel, "searchtest beyond horizon", now.Add(8*24*time.Hour), time.Hour)

	recorder := performSearchRequest(t, "?query=searchtest")
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", recorder.Code, recorder.Body.String())
	}
	ids := searchResultIDs(decodeSearchResponse(t, recorder))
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
	setupIsolatedSqliteForTesting(t)
	channel := getOverlapTestChannel(t)
	now := time.Now().UTC().Truncate(time.Minute)

	// only 'from' is given, 'to' defaults to the maximum range of 21 days
	fromOnly := fmt.Sprintf("?query=searchtest&from=%s", now.Format(time.RFC3339))
	recorder := performSearchRequest(t, fromOnly)
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", recorder.Code, recorder.Body.String())
	}

	withinMaxRange := createSearchTestEntry(t, &channel, "searchtest within max range", now.Add(10*24*time.Hour), time.Hour)
	beyondMaxRange := createSearchTestEntry(t, &channel, "searchtest beyond max range", now.Add(30*24*time.Hour), time.Hour)
	beforeFrom := createSearchTestEntry(t, &channel, "searchtest before from", now.Add(-2*24*time.Hour), time.Hour)

	recorder = performSearchRequest(t, fromOnly)
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", recorder.Code, recorder.Body.String())
	}
	ids := searchResultIDs(decodeSearchResponse(t, recorder))
	if !containsAllIDs(ids, withinMaxRange) {
		t.Fatalf("expected the entry within the maximum range, got %v", ids)
	}
	if containsAllIDs(ids, beyondMaxRange, beforeFrom) {
		t.Fatalf("entries outside the defaulted range must not be returned, got %v", ids)
	}

	// only 'to' is given, 'from' defaults to the maximum range of 21 days
	toTime := now.Add(10 * 24 * time.Hour)
	insideToOnly := createSearchTestEntry(t, &channel, "searchtest inside to only", now.Add(-10*24*time.Hour), time.Hour)
	outsideToOnly := createSearchTestEntry(t, &channel, "searchtest outside to only", now.Add(-20*24*time.Hour), time.Hour)

	toOnly := fmt.Sprintf("?query=searchtest&to=%s", toTime.Format(time.RFC3339))
	recorderTo := performSearchRequest(t, toOnly)
	if recorderTo.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", recorderTo.Code, recorderTo.Body.String())
	}
	idsTo := searchResultIDs(decodeSearchResponse(t, recorderTo))
	if !containsAllIDs(idsTo, withinMaxRange, insideToOnly) {
		t.Fatalf("expected the entries within the defaulted range, got %v", idsTo)
	}
	if containsAllIDs(idsTo, outsideToOnly, beyondMaxRange, beforeFrom) {
		t.Fatalf("entries outside the defaulted range must not be returned, got %v", idsTo)
	}
}

func TestGetSearchHandlerValidationErrors(t *testing.T) {
	setupIsolatedSqliteForTesting(t)

	invalidRequests := []string{
		"?",
		"?query=ab",
		"?query=searchtest&from=nodate",
		"?query=searchtest&to=nodate",
		"?query=searchtest&from=2026-01-10T00:00:00Z&to=2026-01-01T00:00:00Z",
		"?query=searchtest&from=2026-01-01T00:00:00Z&to=2026-03-01T00:00:00Z",
		"?query=searchtest&limit=abc",
		"?query=searchtest&offset=abc",
		"?query=searchtest&channel_id=abc",
	}
	for _, queryString := range invalidRequests {
		recorder := performSearchRequest(t, queryString)
		if recorder.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for '%s', got %d: %s", queryString, recorder.Code, recorder.Body.String())
		}
	}

	// an unknown channel id must be answered with 404
	recorder := performSearchRequest(t, "?query=searchtest&channel_id=999999")
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for an unknown channel id, got %d: %s", recorder.Code, recorder.Body.String())
	}

	// a range of exactly the maximum length must be accepted
	recorderBoundary := performSearchRequest(t, "?query=searchtest&from=2026-01-01T00:00:00Z&to=2026-01-22T00:00:00Z")
	if recorderBoundary.Code != http.StatusOK {
		t.Fatalf("expected 200 for a range of exactly %d days, got %d: %s", searchMaxTimeRangeDays, recorderBoundary.Code, recorderBoundary.Body.String())
	}
	if recorderBoundary.Body.String() != "[]" {
		t.Fatalf("expected an empty json array, got: %s", recorderBoundary.Body.String())
	}
}

func TestParseSearchTimeRangeCappedDefault(t *testing.T) {
	setupIsolatedSqliteForTesting(t)
	// an exaggerated configuration value must not extend the default range
	// beyond the maximum range length
	appConf.SearchDaysInFuture = 100

	from, to, err := parseSearchTimeRange("", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !from.Before(to) {
		t.Fatalf("expected a valid default range, got %s - %s", from, to)
	}
	if diff := to.Sub(from); diff > searchMaxTimeRangeDays*24*time.Hour {
		t.Fatalf("the default range must be capped at %d days, got %v", searchMaxTimeRangeDays, diff)
	}
}

func TestGetSearchResultsReturnsErrorOnClosedDb(t *testing.T) {
	setupIsolatedSqliteForTesting(t)
	channel := getOverlapTestChannel(t)
	now := time.Now().UTC().Truncate(time.Minute)

	createSearchTestEntry(t, &channel, "searchtest db error", now, time.Hour)

	sqlDB, err := getDb().DB()
	if err != nil {
		t.Fatalf("could not get the sql db: %v", err)
	}
	sqlDB.Close()

	if _, err := getSearchResults("searchtest", now.Add(-time.Hour), now.Add(time.Hour), nil, 250, 0); err == nil {
		t.Fatalf("expected an error from getSearchResults for a closed database connection")
	}
}
