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
