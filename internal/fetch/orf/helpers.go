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

package orf

import (
	"context"
	"fmt"
	"log"

	"github.com/emschu/oerc/internal/model"
)

func (o *ORFParser) logError(ctx context.Context, msg string) {
	if err := o.Fetcher.Log(ctx, msg, true); err != nil {
		log.Printf("event log: %v", err)
	}
}

func (o *ORFParser) logInfo(ctx context.Context, msg string) {
	if err := o.Fetcher.Log(ctx, msg, false); err != nil {
		log.Printf("event log: %v", err)
	}
}

func (o *ORFParser) saveProgramEntry(ctx context.Context, entry *model.ProgramEntry) {
	created, updated, err := o.Fetcher.Store.SaveProgramEntry(ctx, entry)
	if err != nil {
		o.logError(ctx, fmt.Sprintf("error saving program entry: %v", err))
		return
	}
	if created > 0 {
		o.Fetcher.Run.IncrCreatedPE()
	}
	if updated > 0 {
		o.Fetcher.Run.IncrUpdatedPE()
	}
}

func (o *ORFParser) saveTvShow(ctx context.Context, show *model.TvShow) {
	created, updated, err := o.Fetcher.Store.SaveTvShow(ctx, show)
	if err != nil {
		o.logError(ctx, fmt.Sprintf("error saving TV show: %v", err))
		return
	}
	if created > 0 {
		o.Fetcher.Run.IncrCreatedTVS()
	}
	if updated > 0 {
		o.Fetcher.Run.IncrUpdatedTVS()
	}
}
