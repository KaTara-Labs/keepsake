// Package version holds the app's name and version.
package version

import "keepsake/internal/brand"

// Name is the product name shown to users, from the brand folder.
var Name = brand.Get().Name

// Version is bumped on every change (semantic versioning).
const Version = "1.2.10"
