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

// Package assets exposes the static files embedded into the binary.
package assets

import (
	"embed"
	"io/fs"
)

// Config holds the configuration templates shipped with OERC.
//
//go:embed config/.oerc_default.dist.yaml config/.oerc.dist.yaml config/.oerc.dist_postgres.yaml config/.oerc.docker.yaml
var Config embed.FS

// Spec holds the machine-readable API specification.
//
//go:embed spec/oerc-openapi3.json
var Spec embed.FS

// Client holds the built browser application.
//
//go:embed client
var Client embed.FS

// DefaultConfig returns the default configuration template.
func DefaultConfig() ([]byte, error) {
	return Config.ReadFile("config/.oerc_default.dist.yaml")
}

// SpecFS returns the API specification as a rooted file system.
func SpecFS() (fs.FS, error) {
	return fs.Sub(Spec, "spec")
}

// ClientFS returns the browser application as a rooted file system.
func ClientFS() (fs.FS, error) {
	return fs.Sub(Client, "client")
}
