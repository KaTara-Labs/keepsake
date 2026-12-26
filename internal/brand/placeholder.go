//go:build placeholder

package brand

import "embed"

// A build with -tags placeholder shows the neutral placeholder pictures,
// which are covered by the GPL like the code: a start for a fork.
//
//go:embed placeholder/brand.json placeholder/logo.png placeholder/art.png
var embedded embed.FS

const root = "placeholder"

// Official says whether this build carries the official brand pictures.
const Official = false
