// Package agent embute o agent.js injetado nas páginas.
package agent

import _ "embed"

// JS é o conteúdo do agent.js.
//
//go:embed agent.js
var JS []byte
