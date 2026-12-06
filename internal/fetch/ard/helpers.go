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
