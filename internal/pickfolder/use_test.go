package pickfolder

import (
	"errors"
	"testing"
)

func TestUse(t *testing.T) {
	defer func(f func(string, string) (string, error)) { native = f }(native)
	usual := 0
	native = func(string, string) (string, error) { usual++; return "/usual", nil }
	answer, fail := "/picked/", error(nil)
	Use(func(title, start string) (string, error) { return answer, fail })

	if p, err := Pick("t", ""); err != nil || p != "/picked" || usual != 0 {
		t.Errorf("own window: %q %v, usual %d", p, err, usual)
	}
	answer = ""
	if _, err := Pick("t", ""); !errors.Is(err, ErrCancelled) || usual != 0 {
		t.Errorf("Cancel: %v, usual %d", err, usual)
	}
	fail = errors.New("no window")
	if p, err := Pick("t", ""); err != nil || p != "/usual" || usual != 1 {
		t.Errorf("no window: %q %v, usual %d", p, err, usual)
	}
}
