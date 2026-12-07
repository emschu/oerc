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

package ard

import (
	"context"
	"fmt"
	"log"

	"github.com/emschu/oerc/internal/model"
)

func (a *ARDParser) logError(ctx context.Context, msg string) {
	if err := a.Fetcher.Log(ctx, msg, true); err != nil {
		log.Printf("event log: %v", err)
	}
}

func (a *ARDParser) logInfo(ctx context.Context, msg string) {
	if err := a.Fetcher.Log(ctx, msg, false); err != nil {
		log.Printf("event log: %v", err)
	}
}

func (a *ARDParser) saveProgramEntry(ctx context.Context, entry *model.ProgramEntry) {
	created, updated, err := a.Fetcher.Store.SaveProgramEntry(ctx, entry)
	if err != nil {
		a.logError(ctx, fmt.Sprintf("error saving program entry: %v", err))
		return
	}
	if created > 0 {
		a.Fetcher.Run.IncrCreatedPE()
	}
	if updated > 0 {
		a.Fetcher.Run.IncrUpdatedPE()
	}
}

func (a *ARDParser) saveTvShow(ctx context.Context, show *model.TvShow) {
	created, updated, err := a.Fetcher.Store.SaveTvShow(ctx, show)
	if err != nil {
		a.logError(ctx, fmt.Sprintf("error saving TV show: %v", err))
		return
	}
	if created > 0 {
		a.Fetcher.Run.IncrCreatedTVS()
	}
	if updated > 0 {
		a.Fetcher.Run.IncrUpdatedTVS()
	}
}
