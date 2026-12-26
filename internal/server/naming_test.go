package server

// v0.15.1: the page of every change the user made is called Change History.
// v0.17.0: the button that reads new chat lines is called Check for new
// chats. Their old names must not come back in anything the user can see.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// oldPageName matches the old name, also when a line break, a comment
// marker or a different case splits or changes it.
var oldPageName = regexp.MustCompile(`(?i)inbox(\s|//|\*|<!--|-->)+archive`)

// oldButtonName matches the button's old label, "Update now", the same way.
var oldButtonName = regexp.MustCompile(`(?i)update(\s|//|\*|<!--|-->)+now`)

// oldName says which old name b holds, if any, and where.
func oldName(b []byte) (loc []int, now string) {
	if loc := oldPageName.FindIndex(b); loc != nil {
		return loc, "the page is called Change History"
	}
	if loc := oldButtonName.FindIndex(b); loc != nil {
		return loc, "the button is called Check for new chats"
	}
	return nil, ""
}

// TestNoOldPageNameInWebFiles checks every embedded web file, comments
// included, since they are shipped to the user's computer.
func TestNoOldNamesInWebFiles(t *testing.T) {
	checked := 0
	err := fs.WalkDir(webFiles, "web", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := webFiles.ReadFile(path)
		if err != nil {
			return err
		}
		checked++
		if loc, now := oldName(b); loc != nil {
			line := 1 + strings.Count(string(b[:loc[0]]), "\n")
			t.Errorf("%s:%d still says %q; %s", path, line, b[loc[0]:loc[1]], now)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked < 3 {
		t.Fatalf("only %d web files checked", checked)
	}
}

// TestNoOldPageNameInStrings checks every Go string in the module (error
// messages, self-test details, Reset and Delete everything lists, test
// messages) and the README and docs. Go comments may keep the old name.
func TestNoOldNamesInStrings(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("module root not found: %v", err)
	}
	self, _ := filepath.Abs("naming_test.go")
	goFiles, docs := 0, 0
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if path != root && (strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || name == "dist" || name == "build" || name == "testdata") {
				return filepath.SkipDir
			}
			return nil
		}
		switch {
		case strings.HasSuffix(name, ".go"):
			if path == self {
				return nil
			}
			goFiles++
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			ast.Inspect(f, func(n ast.Node) bool {
				lit, ok := n.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				s, err := strconv.Unquote(lit.Value)
				if err != nil {
					s = lit.Value
				}
				if loc, now := oldName([]byte(s)); loc != nil {
					rel, _ := filepath.Rel(root, path)
					t.Errorf("%s:%d: a string still says an old name; %s", rel, fset.Position(lit.Pos()).Line, now)
				}
				return true
			})
		case strings.HasSuffix(name, ".md"):
			docs++
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if loc, now := oldName(b); loc != nil {
				rel, _ := filepath.Rel(root, path)
				t.Errorf("%s still says an old name; %s", rel, now)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if goFiles < 50 || docs < 1 {
		t.Fatalf("only %d Go files and %d docs checked", goFiles, docs)
	}
}
