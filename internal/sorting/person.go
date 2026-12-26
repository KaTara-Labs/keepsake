package sorting

import (
	"regexp"
	"strings"
)

// PersonKey is a person's row key with dots read as spaces, so a log named
// by user name ("marlow.finch") and one named by legacy name ("Marlow
// Finch") give the same form. Since v0.22.5 an underscore between two
// letters or digits is read as a space too: the official Second Life
// viewer names an IM log "marlow_finch.txt". Other underscores are kept
// ("__Wren__" and "Wren" can be two people).
func PersonKey(k string) string {
	for innerUnderscore.MatchString(k) { // twice for "a_b_c": matches do not overlap
		k = innerUnderscore.ReplaceAllString(k, "$1 $2")
	}
	return strings.Join(strings.Fields(strings.ReplaceAll(k, ".", " ")), " ")
}

// innerUnderscore is an underscore with a letter or digit on each side.
var innerUnderscore = regexp.MustCompile(`([\p{L}\p{N}])_([\p{L}\p{N}])`)
