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

package srf

import (
	"context"
	"fmt"
	"log"

	"github.com/emschu/oerc/internal/model"
)

func (s *SRFParser) logError(ctx context.Context, msg string) {
	if err := s.Fetcher.Log(ctx, msg, true); err != nil {
		log.Printf("event log: %v", err)
	}
}

func (s *SRFParser) logInfo(ctx context.Context, msg string) {
	if err := s.Fetcher.Log(ctx, msg, false); err != nil {
		log.Printf("event log: %v", err)
	}
}

func (s *SRFParser) saveProgramEntry(ctx context.Context, entry *model.ProgramEntry) {
	created, updated, err := s.Fetcher.Store.SaveProgramEntry(ctx, entry)
	if err != nil {
		s.logError(ctx, fmt.Sprintf("error saving program entry: %v", err))
		return
	}
	if created > 0 {
		s.Fetcher.Run.IncrCreatedPE()
	}
	if updated > 0 {
		s.Fetcher.Run.IncrUpdatedPE()
	}
}

func (s *SRFParser) saveTvShow(ctx context.Context, show *model.TvShow) {
	created, updated, err := s.Fetcher.Store.SaveTvShow(ctx, show)
	if err != nil {
		s.logError(ctx, fmt.Sprintf("error saving TV show: %v", err))
		return
	}
	if created > 0 {
		s.Fetcher.Run.IncrCreatedTVS()
	}
	if updated > 0 {
		s.Fetcher.Run.IncrUpdatedTVS()
	}
}
