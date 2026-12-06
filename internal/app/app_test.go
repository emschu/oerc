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
