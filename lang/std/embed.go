// Package std embeds the Alloy sources of the prelude and the standard library.
package std

import "embed"

//go:embed *
var FS embed.FS
