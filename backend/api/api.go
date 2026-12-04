// Package api embeds the OpenAPI specification served at /api/v1/openapi.yaml.
package api

import _ "embed"

//go:embed openapi.yaml
var OpenAPI []byte
