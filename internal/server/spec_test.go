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
// You should have received a copy of the GNU Affero General Public License
// along with this program. If not, see <https://www.gnu.org/licenses/>.

package server

import (
	"encoding/json"
	"testing"

	"github.com/emschu/oerc/internal/assets"
)

type openAPIParameter struct {
	Name     string         `json:"name"`
	In       string         `json:"in"`
	Required bool           `json:"required"`
	Schema   map[string]any `json:"schema"`
}

type openAPISpec struct {
	Paths map[string]struct {
		Get struct {
			Parameters []openAPIParameter `json:"parameters"`
		} `json:"get"`
	} `json:"paths"`
}

func TestOpenAPISpecMatchesProgramAndXMLTVValidation(t *testing.T) {
	data, err := assets.Spec.ReadFile("spec/oerc-openapi3.json")
	if err != nil {
		t.Fatalf("read embedded OpenAPI spec: %v", err)
	}
	var spec openAPISpec
	if err := json.Unmarshal(data, &spec); err != nil {
		t.Fatalf("parse embedded OpenAPI spec: %v", err)
	}

	parametersByPath := make(map[string]map[string]openAPIParameter)
	for _, path := range []string{"/program", "/xmltv"} {
		operation, ok := spec.Paths[path]
		if !ok {
			t.Fatalf("expected path %s in OpenAPI spec", path)
		}
		parameters := make(map[string]openAPIParameter)
		for _, parameter := range operation.Get.Parameters {
			parameters[parameter.Name] = parameter
		}
		parametersByPath[path] = parameters

		for _, name := range []string{"from", "to"} {
			parameter, ok := parameters[name]
			if !ok {
				t.Fatalf("expected %s parameter for %s", name, path)
			}
			if parameter.In != "query" || !parameter.Required {
				t.Fatalf("expected %s %s parameter to be required query parameter, got %+v", path, name, parameter)
			}
			if parameter.Schema["type"] != "string" || parameter.Schema["format"] != "date-time" {
				t.Fatalf("expected %s %s parameter to be a date-time string, got %+v", path, name, parameter.Schema)
			}
		}
	}

	channelID, ok := parametersByPath["/program"]["channel_id"]
	if !ok {
		t.Fatal("expected channel_id parameter for /program")
	}
	if channelID.In != "query" || channelID.Required || channelID.Schema["type"] != "integer" || channelID.Schema["format"] != "int64" {
		t.Fatalf("expected optional int64 query channel_id for /program, got %+v", channelID)
	}
}
