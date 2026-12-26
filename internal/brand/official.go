//go:build !placeholder

package brand

import "embed"

// Every normal build carries the official brand. Its files are not covered
// by the code's GPL licence: see official/NOTICE.md.
//
//go:embed official/brand.json official/logo.png official/art.png
var embedded embed.FS

const root = "official"

// Official says whether this build carries the official brand pictures.
const Official = true
