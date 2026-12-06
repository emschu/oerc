package fetch

import (
	"context"
	"fmt"
)

// Source pairs a Source key with its parser strategy.
type Source struct {
	Key     string
	Parser  ParserInterface
	Workers int
}

// FetchAll imports every configured Source.
func (f *Fetcher) FetchAll(ctx context.Context, sources []Source, window Window) error {
	for _, source := range sources {
		if err := ctx.Err(); err != nil {
			return err
		}
		if source.Parser == nil {
			return fmt.Errorf("fetch %s: no parser supplied", source.Key)
		}
		// The strategy methods read their dependencies from their own embedded
		// Parser, so initialize that instance instead of a separate one.
		base := source.Parser.Base()
		if base == nil {
			return fmt.Errorf("fetch %s: parser has no base", source.Key)
		}
		*base = Parser{
			ChannelFamilyKey:     source.Key,
			DB:                   f.Store.DB,
			Fetcher:              f,
			Window:               window,
			ParallelWorkersCount: source.Workers,
		}
		if err := base.Fetch(ctx, source.Parser); err != nil {
			return fmt.Errorf("fetch %s: %w", source.Key, err)
		}
	}
	return nil
}
