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

package app

import (
	"testing"

	"github.com/emschu/oerc/internal/fetch"
	"github.com/emschu/oerc/internal/fetch/ard"
	"github.com/emschu/oerc/internal/fetch/orf"
	"github.com/emschu/oerc/internal/fetch/srf"
	"github.com/emschu/oerc/internal/fetch/zdf"
)

func TestParserInterfaceCompliance(t *testing.T) {
	parsers := map[string]fetch.ParserInterface{
		"ARD": &ard.ARDParser{},
		"ZDF": &zdf.ZDFParser{},
		"ORF": &orf.ORFParser{},
		"SRF": &srf.SRFParser{},
	}
	for name, parser := range parsers {
		if parser == nil {
			t.Fatalf("%s parser is not compliant", name)
		}
	}
}
