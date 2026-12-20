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
	"net/http"
	"testing"
)

func TestStatusHandlerReportsViewDataAndSearchHorizon(t *testing.T) {
	s := newTestServer(t)
	if err := s.App.SetupView(t.Context()); err != nil {
		t.Fatalf("setup status view: %v", err)
	}

	recorder := performGet(s, "/api/v2/status", s.getStatusHandler)
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", recorder.Code, recorder.Body.String())
	}
	var response StatusResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode status response: %v", err)
	}
	if response.SearchDaysInFuture != 5 {
		t.Fatalf("expected the configured search horizon of 5 days, got %d", response.SearchDaysInFuture)
	}
	if response.ChannelCount == 0 {
		t.Fatal("the channel count must be read from the status view")
	}
}
