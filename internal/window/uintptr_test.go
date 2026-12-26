package window

// Tests for v0.6.1's fix of the garbled WebView2 profile folder (fix list
// item 15). They run on every system, the Mac included: the Windows files
// are read as source, not built.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"
)

// The packages that call Windows directly.
var windowsCallers = []string{".", "../pickfolder"}

// stdKeepsAlive are callees from the standard library that already keep
// uintptr(unsafe.Pointer(...)) arguments alive: syscall.SyscallN (the
// compiler handles it) and (*syscall.LazyProc).Call and (*syscall.Proc).Call
// (marked go:uintptrescapes in the standard library).
var stdKeepsAlive = map[string]bool{"SyscallN": true, "Call": true}

// TestPointersPassedToWindowsStayAlive checks every place Go memory is
// handed to Windows as uintptr(unsafe.Pointer(...)): the conversion must sit
// directly in the call's argument list (never kept in a variable, where
// nothing keeps the memory alive), and the function called must keep it
// alive until it returns, either the standard library's own or one of ours
// marked go:uintptrescapes. v0.6.0's call wrappers had no such mark, so the
// WebView2 profile folder's name could be freed while WebView2 read it.
func TestPointersPassedToWindowsStayAlive(t *testing.T) {
	checked := 0
	for _, dir := range windowsCallers {
		files, marked := parseDir(t, dir)
		for _, f := range files {
			ast.Inspect(f, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				for _, arg := range call.Args {
					if !isPointerToUintptr(arg) {
						continue
					}
					checked++
					callee := calleeName(call)
					if !stdKeepsAlive[callee] && !marked[callee] {
						t.Errorf("%s: %s is passed to %s, which does not keep it alive (mark it go:uintptrescapes)",
							pos(f, arg), "uintptr(unsafe.Pointer(...))", callee)
					}
				}
				return true
			})
			// Any conversion not directly inside a call's arguments is held
			// as a bare number.
			for _, e := range loneConversions(f) {
				t.Errorf("%s: uintptr(unsafe.Pointer(...)) is kept outside a call; nothing keeps that memory alive", pos(f, e))
			}
		}
	}
	if checked < 50 {
		t.Fatalf("only %d conversions found; is the source scan still finding the Windows files?", checked)
	}
}

// TestCallWrappersAreMarked lists the wrappers that must carry the mark, so
// removing it from any of them fails even if the scan above found no use.
func TestCallWrappersAreMarked(t *testing.T) {
	for _, dir := range windowsCallers {
		if _, marked := parseDir(t, dir); !marked["call"] {
			t.Errorf("%s: call is not marked go:uintptrescapes", dir)
		}
	}
	// In this package all three: (*proc).call, (*loaderProc).call and the
	// COM call.
	files, _ := parseDir(t, ".")
	n := 0
	for _, f := range files {
		for _, d := range f.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && fd.Name.Name == "call" {
				if !hasEscapesMark(fd) {
					t.Errorf("a function named call in package window is not marked go:uintptrescapes")
				}
				n++
			}
		}
	}
	if n != 3 {
		t.Errorf("found %d functions named call in package window, want 3", n)
	}
}

// TestProfilePathOutlivesTheCall checks that Run keeps the profile path it
// hands to WebView2 in run.profile (referenced until the window is gone),
// not in a local variable that is dead as soon as the call returns.
func TestProfilePathOutlivesTheCall(t *testing.T) {
	b, err := os.ReadFile("webview_windows_amd64.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	for _, want := range []string{
		"createEnv.call(0, uintptr(unsafe.Pointer(run.profile))",
		"runtime.KeepAlive(run.profile)",
		"CheckProfile(run.profileDir)",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("webview_windows_amd64.go no longer contains %q", want)
		}
	}
}

// The garbage collector test: the same slip, shown on any system. A
// wrapper that takes ...uintptr and is not marked lets the memory behind a
// uintptr(unsafe.Pointer(p)) argument be freed during the call; a marked
// one keeps it until the call returns.

// finalised is set by the finaliser of the string made last; each string
// has its own flag, so an earlier one being freed late is not counted.
var finalised atomic.Pointer[atomic.Bool]

// collectDuring forces garbage collections and reports whether the
// string's memory was freed meanwhile.
func collectDuring() bool {
	for range 20 {
		runtime.GC()
		time.Sleep(time.Millisecond)
		if finalised.Load().Load() {
			return true
		}
	}
	return false
}

//go:noinline
func unmarkedWrapper(args ...uintptr) bool { return collectDuring() }

//go:uintptrescapes
//go:noinline
func markedWrapper(args ...uintptr) bool { return collectDuring() }

// newPath makes a UTF-16 path like the one handed to WebView2, with a
// finaliser that notes when the collector frees it.
func newPath() *[64]uint16 {
	freed := new(atomic.Bool)
	finalised.Store(freed)
	p := new([64]uint16)
	copy(p[:], []uint16{'C', ':', '\\', 'K', 'e', 'e', 'p'})
	runtime.SetFinalizer(p, func(*[64]uint16) { freed.Store(true) })
	return p
}

func TestMarkedWrapperKeepsMemoryAlive(t *testing.T) {
	for range 5 {
		if markedWrapper(uintptr(unsafe.Pointer(newPath()))) {
			t.Fatal("memory passed to a go:uintptrescapes wrapper was freed during the call")
		}
	}
}

// TestUnmarkedWrapperLosesMemory reproduces v0.6.0's slip. It only logs, as
// it depends on the collector's timing; it is here to show the cause.
func TestUnmarkedWrapperLosesMemory(t *testing.T) {
	freed := 0
	for range 5 {
		if unmarkedWrapper(uintptr(unsafe.Pointer(newPath()))) {
			freed++
		}
	}
	t.Logf("unmarked wrapper: memory freed during the call in %d of 5 tries", freed)
}

// ---------- source helpers ----------

// parseDir reads every Go file in dir, whatever system it is for, and the
// names of the functions marked go:uintptrescapes.
func parseDir(t *testing.T, dir string) (map[string]*ast.File, map[string]bool) {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	files := map[string]*ast.File{}
	marked := map[string]bool{}
	unmarked := map[string]bool{}
	for _, p := range paths {
		if strings.HasSuffix(p, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, p, nil, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		files[p] = f
		fileSets[f] = fset
		for _, d := range f.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok {
				continue
			}
			if hasEscapesMark(fd) {
				marked[fd.Name.Name] = true
			} else {
				unmarked[fd.Name.Name] = true
			}
		}
	}
	// A name counts as marked only if every function of that name is
	// marked, so an unmarked method cannot hide behind a marked one.
	for k := range unmarked {
		delete(marked, k)
	}
	return files, marked
}

var fileSets = map[*ast.File]*token.FileSet{}

func pos(f *ast.File, n ast.Node) string {
	return fileSets[f].Position(n.Pos()).String()
}

func hasEscapesMark(fd *ast.FuncDecl) bool {
	if fd.Doc == nil {
		return false
	}
	for _, c := range fd.Doc.List {
		if strings.TrimSpace(c.Text) == "//go:uintptrescapes" {
			return true
		}
	}
	return false
}

// isPointerToUintptr reports whether e is uintptr(unsafe.Pointer(...)).
func isPointerToUintptr(e ast.Expr) bool {
	c, ok := e.(*ast.CallExpr)
	if !ok || len(c.Args) != 1 {
		return false
	}
	if id, ok := c.Fun.(*ast.Ident); !ok || id.Name != "uintptr" {
		return false
	}
	inner, ok := c.Args[0].(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := inner.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Pointer" {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && pkg.Name == "unsafe"
}

func calleeName(c *ast.CallExpr) string {
	switch f := c.Fun.(type) {
	case *ast.Ident:
		return f.Name
	case *ast.SelectorExpr:
		return f.Sel.Name
	}
	return ""
}

// loneConversions finds uintptr(unsafe.Pointer(...)) that are not directly
// an argument of a call.
func loneConversions(f *ast.File) []ast.Expr {
	inCall := map[ast.Expr]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		if c, ok := n.(*ast.CallExpr); ok {
			for _, a := range c.Args {
				inCall[a] = true
			}
		}
		return true
	})
	var out []ast.Expr
	ast.Inspect(f, func(n ast.Node) bool {
		if e, ok := n.(ast.Expr); ok && isPointerToUintptr(e) && !inCall[e] {
			out = append(out, e)
		}
		return true
	})
	return out
}
