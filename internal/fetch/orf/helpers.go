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
