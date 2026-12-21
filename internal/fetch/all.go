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
