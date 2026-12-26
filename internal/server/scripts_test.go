package server

import (
	"io/fs"
	"regexp"
	"testing"
)

// The page's scripts share one set of names, so a function written twice
// silently replaces the first one.
func TestPageFunctionsHaveTheirOwnNames(t *testing.T) {
	files, err := fs.Glob(webFiles, "web/*.js")
	if err != nil || len(files) == 0 {
		t.Fatal("no scripts", err)
	}
	where := map[string]string{}
	for _, name := range files {
		src, err := fs.ReadFile(webFiles, name)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range regexp.MustCompile(`(?m)^(?:async )?function (\w+)\(`).FindAllStringSubmatch(string(src), -1) {
			if first := where[m[1]]; first != "" {
				t.Errorf("%s is in %s and again in %s", m[1], first, name)
			}
			where[m[1]] = name
		}
	}
}
