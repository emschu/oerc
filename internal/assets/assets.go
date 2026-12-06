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
