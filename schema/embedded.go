// Package schema provides the canonical schemas used by the spec parser.
package schema

import "embed"

// Files contains every schema this build ships: the spec frontmatter, lock and
// record schemas, and the project-level documents' schemas. It is the same set
// 'facet init' copies into a project, so a project's copies can be compared
// with it.
//
//go:embed *.json
var Files embed.FS
