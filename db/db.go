// Package db は、共通スキーマ（schema.sql）をGoのコードから読めるようにします。
package db

import _ "embed"

//go:embed schema.sql
var Schema string
