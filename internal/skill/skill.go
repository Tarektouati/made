// Package skill holds the agent skill printed by `made --skill`: a hand-written
// SKILL.md that teaches AI coding agents how to use made.
//
// The file is embedded with a placeholder for the made version in its frontmatter
// (metadata.version), so an installed copy says which made it was printed by and a
// stale one can be spotted by comparing it with `made --version`.
package skill

import (
	_ "embed"
	"strconv"
	"strings"
)

//go:embed SKILL.md
var source string

// placeholder marks where Render puts the version, quoted as a YAML string.
const placeholder = "{{MADE_VERSION}}"

// Render returns the skill with version (as `made --version` prints it, such as
// "v1.2.3" or "dev") in its frontmatter.
func Render(version string) []byte {
	return render(source, version)
}

// render fills in src's placeholder with LF line endings. .gitattributes keeps
// SKILL.md LF, but a checkout that ignores it (git on Windows with core.autocrlf)
// would embed CRLF, and skill loaders expect the frontmatter to open with "---\n".
func render(src, version string) []byte {
	src = strings.ReplaceAll(src, "\r\n", "\n")
	return []byte(strings.Replace(src, placeholder, strconv.Quote(version), 1))
}
