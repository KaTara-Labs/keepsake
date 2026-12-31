package runfrom

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWhere(t *testing.T) {
	usual := []string{`C:\Users\Sam\Downloads`}
	moved := []string{`D:\My Files\Fetched`}
	temps := []string{`C:\Users\Sam\AppData\Local\Temp`, `C:\Windows\Temp`}
	for _, c := range []struct {
		name, exe string
		downloads []string
		want      string
	}{
		{"straight in Downloads", `C:\Users\Sam\Downloads\keepsake.exe`, usual, Downloads},
		{"in its folder in Downloads", `C:\Users\Sam\Downloads\keepsake-0.99.3\keepsake.exe`, usual, Downloads},
		{"deeper still", `C:\Users\Sam\Downloads\a\b\c\keepsake.exe`, usual, Downloads},
		{"other letter case", `c:\users\SAM\DOWNLOADS\Keepsake\Keepsake.EXE`, usual, Downloads},
		{"forward slashes", `C:/Users/Sam/Downloads/Keepsake/keepsake.exe`, usual, Downloads},
		{"the long-path spelling", `\\?\C:\Users\Sam\Downloads\Keepsake\keepsake.exe`, usual, Downloads},
		{"Downloads given with a slash at the end", `C:\Users\Sam\Downloads\keepsake.exe`, []string{`C:\Users\Sam\Downloads\`}, Downloads},
		{"a moved Downloads folder", `D:\My Files\Fetched\Keepsake\keepsake.exe`, moved, Downloads},
		{"the old place once Downloads moved", `C:\Users\Sam\Downloads\Keepsake\keepsake.exe`, moved, OK},
		{"Downloads on a network share", `\\server\home\sam\Downloads\keepsake.exe`, []string{`\\server\home\sam\Downloads`}, Downloads},

		{"Downloads2", `C:\Users\Sam\Downloads2\keepsake.exe`, usual, OK},
		{"Downloads - Copy", `C:\Users\Sam\Downloads - Copy\keepsake.exe`, usual, OK},
		{"My Downloads", `C:\Users\Sam\My Downloads\keepsake.exe`, usual, OK},
		{"a folder called Downloads elsewhere", `C:\Keepsake\Downloads\keepsake.exe`, usual, OK},
		{"someone else's Downloads", `C:\Users\Wren\Downloads\keepsake.exe`, usual, OK},
		{"a folder to keep", `C:\Keepsake\keepsake.exe`, usual, OK},
		{"stepping out of Downloads", `C:\Users\Sam\Downloads\..\Keepsake\keepsake.exe`, usual, OK},
		{"Downloads is a whole drive", `D:\Keepsake\keepsake.exe`, []string{`D:\`}, OK},
		{"Downloads is a whole share", `\\server\home\Keepsake\keepsake.exe`, []string{`\\server\home`}, OK},
		{"Downloads not known", `C:\Users\Sam\Downloads\keepsake.exe`, nil, OK},
		{"an empty folder name", `C:\Keepsake\keepsake.exe`, []string{""}, OK},

		{"opened inside the zip", `C:\Users\Sam\AppData\Local\Temp\Temp1_keepsake-0.99.3.zip\keepsake.exe`, usual, Temp},
		{"opened inside the zip by another program", `C:\Users\Sam\AppData\Local\Temp\7zO4C1A2B3D\keepsake.exe`, usual, Temp},
		{"Windows' own temporary folder", `C:\WINDOWS\TEMP\x\keepsake.exe`, usual, Temp},
		{"Temp2", `C:\Users\Sam\AppData\Local\Temp2\keepsake.exe`, usual, OK},
		{"both at once", `C:\Users\Sam\AppData\Local\Temp\keepsake.exe`, []string{`C:\Users\Sam\AppData`}, Temp},

		// Where the builds are made and tested: never a warning.
		{"the build folder", `C:\Work\keepsake\dist\keepsake-0.99.3-windows-amd64.exe`, usual, OK},
		{"the test folder", `C:\KeepsakeTest\run\keepsake-0.99.3-windows-amd64.exe`, usual, OK},
	} {
		if got := Where(c.exe, c.downloads, temps); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// The real answer for this test's own program: "go test" builds it in a
// temporary folder, so on Windows that is what it must say (which also
// proves the temporary folder is really found there); nothing elsewhere.
func TestHere(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Skip(err)
	}
	if got := here(exe); !Valid(got) {
		t.Errorf("here gave %q", got)
	}
	if got := here(filepath.Join(filepath.VolumeName(exe)+string(filepath.Separator), "Keepsake", "keepsake.exe")); got != OK {
		t.Errorf("a folder to keep gave %q", got)
	}
}

func TestWhereMac(t *testing.T) {
	const home = "/Users/sam"
	for exe, want := range map[string]string{
		"/Applications/Keepsake.app/Contents/MacOS/Keepsake":                                             OK,
		"/Users/sam/Applications/Keepsake.app/Contents/MacOS/Keepsake":                                   OK,
		"/Users/sam/Downloads/Keepsake.app/Contents/MacOS/Keepsake":                                      Downloads,
		"/users/SAM/downloads/new/Keepsake.app/Contents/MacOS/Keepsake":                                  Downloads,
		"/Users/sam/Downloads2/Keepsake.app/Contents/MacOS/Keepsake":                                     OK,
		"/Users/someone/Downloads/Keepsake.app/Contents/MacOS/Keepsake":                                  OK,
		"/private/var/folders/ab/cd/T/AppTranslocation/0A1B-2C3D/d/Keepsake.app/Contents/MacOS/Keepsake": Temp,
		"/private/var/folders/ab/cd/T/go-build123/b001/exe/keepsake":                                     OK,
	} {
		if got := WhereMac(exe, home); got != want {
			t.Errorf("%s: %q, want %q", exe, got, want)
		}
	}
	if got := WhereMac("/downloads/Keepsake", ""); got != OK {
		t.Errorf("no home folder: %q", got)
	}
}
