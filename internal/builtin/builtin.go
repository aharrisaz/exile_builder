// Package builtin holds the engine that ships inside the app. Run "go run ./cmd/pack" to create it.
package builtin

import _ "embed"

//go:embed engine.zip
var Engine []byte
