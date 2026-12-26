package pickfolder

import (
	"errors"
	"os/exec"
	"strings"
	"testing"
)

func TestMacResult(t *testing.T) {
	exit := exec.Command("false").Run() // a real *exec.ExitError
	for _, tc := range []struct {
		out, errOut string
		err         error
		want        string
		wantErr     error
	}{
		{"/Users/someone/Dropbox/Chat logs/\n", "", nil, "/Users/someone/Dropbox/Chat logs", nil},
		{"/\n", "", nil, "/", nil},
		{"", "execution error: User canceled. (-128)\n", exit, "", ErrCancelled},
		{"", "execution error: something else (-1700)\n", exit, "", ErrUnavailable},
		{"", "", exec.ErrNotFound, "", ErrUnavailable},
	} {
		got, err := macResult(tc.out, tc.errOut, tc.err)
		if got != tc.want || !errors.Is(err, tc.wantErr) {
			t.Errorf("macResult(%q, %q) = %q, %v; want %q, %v", tc.out, tc.errOut, got, err, tc.want, tc.wantErr)
		}
	}
}

// The title and start folder are passed as arguments, never put inside the
// script, so a folder name with quotes cannot change what the script does.
func TestMacScriptTakesArguments(t *testing.T) {
	if strings.Contains(macScript, "%") || !strings.Contains(macScript, "item 1 of argv") || !strings.Contains(macScript, "item 2 of argv") {
		t.Error("the script must read the title and start folder from its arguments")
	}
}
