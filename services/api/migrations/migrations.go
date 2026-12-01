// Package migrations embeds the schema scripts shipped with the API.
package migrations

import "embed"

// Files are applied explicitly by cmd/migrate, never at API startup.
//
//go:embed *.sql
var Files embed.FS
