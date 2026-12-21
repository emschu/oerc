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
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/emschu/oerc/internal/app"
	"github.com/emschu/oerc/internal/config"
	"github.com/emschu/oerc/internal/model"
)

func newTestServer(t *testing.T) *Server {
	t.Helper()
	cfg := config.AppConfig{
		DbType: "sqlite", DbHost: filepath.Join(t.TempDir(), "test.sqlite"),
		TimeZone: "UTC", ServerHost: "127.0.0.1", ServerPort: 8080,
		SearchDaysInFuture: 5,
	}
	a, err := app.New(cfg)
	if err != nil {
		t.Fatalf("create app: %v", err)
	}
	t.Cleanup(func() { _ = a.Close() })
	gin.SetMode(gin.TestMode)
	return New(a)
}

func createChannel(t *testing.T, s *Server) model.Channel {
	t.Helper()
	channel := model.Channel{ManagedRecord: model.ManagedRecord{
		Title: "test channel", URL: "https://example.org", Hash: model.BuildHash([]string{"test-channel"}),
	}}
	if err := s.Store.DB.Create(&channel).Error; err != nil {
		t.Fatalf("create channel: %v", err)
	}
	return channel
}

func performGet(s *Server, target string, handler gin.HandlerFunc) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodGet, target, nil)
	handler(c)
	return recorder
}

func TestDbErrorsAreReturnedInsteadOfFatal(t *testing.T) {
	s := newTestServer(t)
	sqlDB, err := s.Store.DB.DB()
	if err != nil {
		t.Fatalf("get sql db: %v", err)
	}
	if err := sqlDB.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	now, later := time.Now(), time.Now().Add(time.Hour)
	if _, err := s.getProgramOfWeb(t.Context(), &now, &later, nil); err == nil {
		t.Fatal("expected an error from getProgramOfWeb on a closed database")
	}
	if _, err := s.Store.GetChannels(t.Context()); err == nil {
		t.Fatal("expected an error from GetChannels on a closed database")
	}
}

func TestGetLogEntriesHandlerPagination(t *testing.T) {
	s := newTestServer(t)
	for i := range 251 {
		if err := s.Store.DB.Create(&model.LogEntry{Message: fmt.Sprintf("entry %d", i)}).Error; err != nil {
			t.Fatalf("create log entry: %v", err)
		}
	}
	first := performGet(s, "/api/v2/log?page=0", s.getLogEntriesHandler)
	if first.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", first.Code)
	}
	var page LogEntriesResponse
	if err := json.Unmarshal(first.Body.Bytes(), &page); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if page.PageCount != 2 || page.PageSize != 250 || page.Size != 250 || page.EntryCount != 251 {
		t.Fatalf("unexpected pagination: %+v", page)
	}
	last := performGet(s, "/api/v2/log?page=1", s.getLogEntriesHandler)
	var lastPage LogEntriesResponse
	if err := json.Unmarshal(last.Body.Bytes(), &lastPage); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if lastPage.Size != 1 {
		t.Fatalf("expected 1 element on the last page, got %d", lastPage.Size)
	}
}

func TestGetSearchHandlerRejectsInvalidQueryText(t *testing.T) {
	s := newTestServer(t)
	for _, query := range []string{"?query=00%00", "?query=abc%FF"} {
		response := performGet(s, "/api/v2/search"+query, s.getSearchHandler)
		if response.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for '%s', got %d: %s", query, response.Code, response.Body.String())
		}
	}
	valid := performGet(s, "/api/v2/search?query=%C3%A4%C3%B6%C3%BC", s.getSearchHandler)
	if valid.Code != http.StatusOK || valid.Body.String() != "[]" {
		t.Fatalf("expected a three-character unicode query to be accepted, got %d: %s", valid.Code, valid.Body.String())
	}
}

func TestGetLogEntriesHandlerRejectsInvalidFilterText(t *testing.T) {
	s := newTestServer(t)
	for _, query := range []string{
		"?level=info%00",
		"?component=abc%FF",
		"?source=ARD%00",
		"?fetch_run_id=run%00",
	} {
		response := performGet(s, "/api/v2/log"+query, s.getLogEntriesHandler)
		if response.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for '%s', got %d: %s", query, response.Code, response.Body.String())
		}
	}
}

func TestGetLogEntriesHandlerEmptyResultIsEmptyArray(t *testing.T) {
	s := newTestServer(t)
	response := performGet(s, "/api/v2/log?component=does-not-exist", s.getLogEntriesHandler)
	if response.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", response.Code, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), `"elements":[]`) {
		t.Fatalf("expected elements to be an empty array, got %s", response.Body.String())
	}
	var page LogEntriesResponse
	if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if page.Elements == nil || len(*page.Elements) != 0 {
		t.Fatalf("expected non-nil empty elements, got %+v", page.Elements)
	}
}

func TestGetLogEntriesHandlerReturnsServerErrorOnDatabaseFailure(t *testing.T) {
	s := newTestServer(t)
	sqlDB, err := s.Store.DB.DB()
	if err != nil {
		t.Fatalf("get sql db: %v", err)
	}
	if err := sqlDB.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	response := performGet(s, "/api/v2/log", s.getLogEntriesHandler)
	if response.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 on database failure, got %d: %s", response.Code, response.Body.String())
	}
}

func TestGetLogEntriesHandlerOutOfRangePage(t *testing.T) {
	s := newTestServer(t)
	if err := s.Store.DB.Create(&model.LogEntry{Level: "info", Message: "entry"}).Error; err != nil {
		t.Fatalf("create log entry: %v", err)
	}
	response := performGet(s, "/api/v2/log?page=9223372036854775807", s.getLogEntriesHandler)
	if response.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", response.Code, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), `"elements":[]`) {
		t.Fatalf("expected empty elements for an out-of-range page, got %s", response.Body.String())
	}
	var page LogEntriesResponse
	if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if page.Elements == nil || len(*page.Elements) != 0 || page.Size != 0 || page.EntryCount != 1 || page.Page != 9223372036854775807 {
		t.Fatalf("unexpected out-of-range page response: %+v", page)
	}
}

func TestGetXMLTvHandlerRangeLimits(t *testing.T) {
	s := newTestServer(t)
	tooLarge := performGet(s, "/api/v2/xmltv?from=2026-01-01T00:00:00Z&to=2026-03-01T00:00:00Z", s.getXMLTvHandler)
	if tooLarge.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for a too large range, got %d", tooLarge.Code)
	}
	small := performGet(s, "/api/v2/xmltv?from=2026-01-01T00:00:00Z&to=2026-01-02T00:00:00Z", s.getXMLTvHandler)
	if small.Code != http.StatusOK {
		t.Fatalf("expected 200 for a small range, got %d: %s", small.Code, small.Body.String())
	}
	if !strings.Contains(small.Body.String(), "ORF Sport +") {
		t.Fatalf("expected an XMLTV document containing the channel catalog, got: %.80s", small.Body.String())
	}
}

func TestGetXMLTvHandlerValidationErrors(t *testing.T) {
	s := newTestServer(t)
	invalid := []string{
		"",
		"?from=2026-01-01T00:00:00Z",
		"?to=2026-01-02T00:00:00Z",
		"?from=nodate&to=2026-01-02T00:00:00Z",
		"?from=2026-01-01T00:00:00Z&to=nodate",
		"?from=2026-01-10T00:00:00Z&to=2026-01-01T00:00:00Z",
		"?from=2026-01-01T00:00:00Z&to=2026-01-01T00:00:00Z",
	}
	for _, query := range invalid {
		recorder := performGet(s, "/api/v2/xmltv"+query, s.getXMLTvHandler)
		if recorder.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for '%s', got %d: %s", query, recorder.Code, recorder.Body.String())
		}
	}
}

func TestGetProgramHandlerValidationErrors(t *testing.T) {
	s := newTestServer(t)
	invalid := []string{
		"",
		"?from=2026-01-01T00:00:00Z",
		"?to=2026-01-02T00:00:00Z",
		"?from=nodate&to=2026-01-02T00:00:00Z",
		"?from=2026-01-01T00:00:00Z&to=nodate",
		"?from=2026-01-10T00:00:00Z&to=2026-01-01T00:00:00Z",
		"?from=2026-01-01T00:00:00Z&to=2026-01-01T00:00:00Z",
		"?from=2026-01-01T00:00:00Z&to=2026-01-23T00:00:00Z",
		"?from=2026-01-01T00:00:00Z&to=2026-01-02T00:00:00Z&channel_id=abc",
	}
	for _, query := range invalid {
		recorder := performGet(s, "/api/v2/program"+query, s.getProgramHandler)
		if recorder.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for '%s', got %d: %s", query, recorder.Code, recorder.Body.String())
		}
	}
	unknown := performGet(s, "/api/v2/program?from=2026-01-01T00:00:00Z&to=2026-01-02T00:00:00Z&channel_id=999999", s.getProgramHandler)
	if unknown.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for an unknown channel, got %d: %s", unknown.Code, unknown.Body.String())
	}
	for _, query := range []string{
		"?from=2026-01-01T00:00:00Z&to=2026-01-02T00:00:00Z",
		"?from=2026-01-01T00:00:00Z&to=2026-01-02T00:00:00Z&channel_id=0",
		"?from=2026-01-01T00:00:00Z&to=2026-01-22T00:00:00Z",
	} {
		recorder := performGet(s, "/api/v2/program"+query, s.getProgramHandler)
		if recorder.Code != http.StatusOK {
			t.Fatalf("expected 200 for '%s', got %d: %s", query, recorder.Code, recorder.Body.String())
		}
	}
}

func TestGetSearchHandlerValidationErrors(t *testing.T) {
	s := newTestServer(t)
	invalid := []string{
		"?", "?query=ab", "?query=searchtest&from=nodate", "?query=searchtest&to=nodate",
		"?query=searchtest&from=2026-01-10T00:00:00Z&to=2026-01-01T00:00:00Z",
		"?query=searchtest&from=2026-01-01T00:00:00Z&to=2026-03-01T00:00:00Z",
		"?query=searchtest&limit=abc", "?query=searchtest&offset=abc", "?query=searchtest&channel_id=abc",
	}
	for _, query := range invalid {
		recorder := performGet(s, "/api/v2/search"+query, s.getSearchHandler)
		if recorder.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for '%s', got %d: %s", query, recorder.Code, recorder.Body.String())
		}
	}
	unknown := performGet(s, "/api/v2/search?query=searchtest&channel_id=999999", s.getSearchHandler)
	if unknown.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for an unknown channel, got %d", unknown.Code)
	}
	boundary := performGet(s, "/api/v2/search?query=searchtest&from=2026-01-01T00:00:00Z&to=2026-01-22T00:00:00Z", s.getSearchHandler)
	if boundary.Code != http.StatusOK || boundary.Body.String() != "[]" {
		t.Fatalf("expected an empty array for a maximum-length range, got %d: %s", boundary.Code, boundary.Body.String())
	}
}

func TestParseSearchTimeRangeCappedDefault(t *testing.T) {
	s := newTestServer(t)
	s.App.Config.SearchDaysInFuture = 100
	from, to, err := s.parseSearchTimeRange("", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !from.Before(to) || to.Sub(from) > searchMaxTimeRangeDays*24*time.Hour {
		t.Fatalf("default range must be capped at %d days, got %s - %s", searchMaxTimeRangeDays, from, to)
	}
}

func TestGetLogEntriesHandlerFiltersContext(t *testing.T) {
	s := newTestServer(t)
	entries := []model.LogEntry{
		{Level: "info", Component: "fetch", Source: "ARD", FetchRunID: "run-1", Message: "ard started"},
		{Level: "error", Component: "fetch", Source: "ZDF", FetchRunID: "run-1", Message: "zdf failed"},
		{Level: "info", Component: "overlap", Source: "", FetchRunID: "run-1", Message: "overlap finished"},
		{Level: "info", Component: "fetch", Source: "ARD", FetchRunID: "run-2", Message: "second run"},
		{Message: "legacy entry"},
	}
	for i := range entries {
		if err := s.Store.DB.Create(&entries[i]).Error; err != nil {
			t.Fatalf("create log entry: %v", err)
		}
	}
	cases := []struct {
		query string
		want  int
	}{
		{"?level=error", 1},
		{"?component=overlap", 1},
		{"?source=ARD", 2},
		{"?fetch_run_id=run-1", 3},
		{"?component=fetch&source=ARD&fetch_run_id=run-1", 1},
	}
	for _, tc := range cases {
		response := performGet(s, "/api/v2/log"+tc.query, s.getLogEntriesHandler)
		if response.Code != http.StatusOK {
			t.Fatalf("%s: expected 200, got %d", tc.query, response.Code)
		}
		var page LogEntriesResponse
		if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
			t.Fatalf("%s: decode response: %v", tc.query, err)
		}
		if page.EntryCount != int64(tc.want) || page.Size != int64(tc.want) {
			t.Fatalf("%s: expected %d filtered entries, got count=%d size=%d", tc.query, tc.want, page.EntryCount, page.Size)
		}
	}
	response := performGet(s, "/api/v2/log?level=info&source=ARD", s.getLogEntriesHandler)
	var page LogEntriesResponse
	if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(*page.Elements) != 2 || (*page.Elements)[0].FetchRunID != "run-2" {
		t.Fatalf("expected filtered entries newest first with context fields, got %+v", page.Elements)
	}
}
