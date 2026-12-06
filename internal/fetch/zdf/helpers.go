package zdf

import (
	"context"
	"fmt"
	"log"

	"github.com/emschu/oerc/internal/model"
)

func (z *ZDFParser) logError(ctx context.Context, msg string) {
	if err := z.Fetcher.Log(ctx, msg, true); err != nil {
		log.Printf("event log: %v", err)
	}
}

func (z *ZDFParser) logInfo(ctx context.Context, msg string) {
	if err := z.Fetcher.Log(ctx, msg, false); err != nil {
		log.Printf("event log: %v", err)
	}
}

func (z *ZDFParser) saveProgramEntry(ctx context.Context, entry *model.ProgramEntry) {
	created, updated, err := z.Fetcher.Store.SaveProgramEntry(ctx, entry)
	if err != nil {
		z.logError(ctx, fmt.Sprintf("error saving program entry: %v", err))
		return
	}
	if created > 0 {
		z.Fetcher.Run.IncrCreatedPE()
	}
	if updated > 0 {
		z.Fetcher.Run.IncrUpdatedPE()
	}
}

func (z *ZDFParser) saveTvShow(ctx context.Context, show *model.TvShow) {
	created, updated, err := z.Fetcher.Store.SaveTvShow(ctx, show)
	if err != nil {
		z.logError(ctx, fmt.Sprintf("error saving TV show: %v", err))
		return
	}
	if created > 0 {
		z.Fetcher.Run.IncrCreatedTVS()
	}
	if updated > 0 {
		z.Fetcher.Run.IncrUpdatedTVS()
	}
}
