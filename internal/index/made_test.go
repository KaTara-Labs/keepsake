package index

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"keepsake/internal/parser"
)

// builtAt is a filled, closed index for the old archive, and the archive.
func builtAt(t *testing.T) (path, data string) {
	t.Helper()
	l := upgraded(t)
	path, data = l.ix.Path(), l.data
	if err := errors.Join(l.ix.MarkBuilt(), l.ix.Close()); err != nil {
		t.Fatal(err)
	}
	l.ix = &Index{db: l.ix.db} // upgraded closes it again, which is fine
	return path, data
}

// set changes what an index says about who made it.
func set(t *testing.T, path, sql string) {
	t.Helper()
	ix, err := open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ix.db.Exec(sql); err != nil {
		t.Fatal(err)
	}
	if err := ix.Close(); err != nil {
		t.Fatal(err)
	}
}

// Every index an app start can find, and what it is taken for. Whatever it
// is, looking at it and trying to open it deletes nothing.
func TestLookAt(t *testing.T) {
	for _, c := range []struct {
		name, sql string
		want      Made
		open      error
	}{
		{"this version's", ``, Made{AgeCurrent, parser.ReaderVersion, true, 37}, nil},
		{"v1.2.9's, without a number", `DELETE FROM meta WHERE key='reader'; UPDATE meta SET value='7' WHERE key='schema'`, Made{AgeOlder, 1, true, 37}, nil},
		{"no number, today's tables", `DELETE FROM meta WHERE key='reader'`, Made{AgeOlder, 1, true, 37}, nil},
		{"an older reader's", `UPDATE meta SET value='1' WHERE key='reader'`, Made{AgeOlder, 1, true, 37}, nil},
		{"tables too old", `DELETE FROM meta WHERE key='reader'; UPDATE meta SET value='6' WHERE key='schema'`, Made{AgeOlder, 1, false, 37}, ErrOlder},
		{"a newer reader's", `UPDATE meta SET value='99' WHERE key='reader'`, Made{AgeNewer, 99, false, 37}, ErrNewer},
		{"newer tables", `UPDATE meta SET value='9' WHERE key='schema'`, Made{AgeNewer, parser.ReaderVersion, false, 37}, ErrNewer},
	} {
		t.Run(c.name, func(t *testing.T) {
			path, _ := builtAt(t)
			if c.sql != "" {
				set(t, path, c.sql)
			}
			before, _ := os.ReadFile(path)
			if got, err := LookAt(path); err != nil || got != c.want {
				t.Errorf("got %+v, want %+v (%v)", got, c.want, err)
			}
			if left, _ := os.ReadDir(filepath.Dir(path)); len(left) != 1 {
				t.Errorf("looking left %d files", len(left))
			}
			ix, err := Open(path)
			if !errors.Is(err, c.open) {
				t.Fatalf("Open: %v, want %v", err, c.open)
			}
			if err != nil {
				if after, _ := os.ReadFile(path); !bytes.Equal(before, after) {
					t.Error("the index was changed")
				}
				return
			}
			defer ix.Close()
			if st, err := ix.Stats(); err != nil || st.Lines != 37 || ix.Created {
				t.Errorf("%d lines, created %v (%v)", st.Lines, ix.Created, err)
			}
			if m, err := ix.Made(); err != nil || m != c.want {
				t.Errorf("open it says %+v (%v)", m, err)
			}
		})
	}
	if got, err := LookAt(filepath.Join(t.TempDir(), FileName)); err != nil || got.Age != AgeMissing {
		t.Errorf("no index: %+v (%v)", got, err)
	}
}

// Keepsake was stopped while it made the very first file: it starts again.
func TestOpenHalfMadeIndex(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	old, err := open(path)
	if err != nil {
		t.Fatal(err)
	}
	old.db.Exec(`CREATE TABLE something(x)`)
	old.db.Close()
	ix, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer ix.Close()
	if m, _ := ix.Made(); !ix.Created || m.Age != AgeCurrent {
		t.Errorf("created %v, %+v", ix.Created, m)
	}
}

// rebuildBeside builds a new index beside path and closes it.
func rebuildBeside(t *testing.T, path, data string) {
	t.Helper()
	ix, err := OpenBeside(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ix.Sync(context.Background(), data, nil); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(ix.MarkBuilt(), ix.Check(context.Background()), ix.Close()); err != nil {
		t.Fatal(err)
	}
}

// oldReader makes the index at path one by v1.2.9.
const oldReader = `DELETE FROM meta WHERE key='reader'; UPDATE meta SET value='7' WHERE key='schema'`

func TestSwitch(t *testing.T) {
	path, data := builtAt(t)
	set(t, path, oldReader)
	rebuildBeside(t, path, data)
	if m, _ := LookAt(path); m.Age != AgeOlder {
		t.Fatalf("the index in use changed before the switch: %+v", m)
	}
	if err := errors.Join(Switch(path), RemoveOld(path)); err != nil {
		t.Fatal(err)
	}
	if m, err := LookAt(path); err != nil || m != (Made{AgeCurrent, parser.ReaderVersion, true, 37}) {
		t.Errorf("after the switch: %+v (%v)", m, err)
	}
	if left, _ := os.ReadDir(filepath.Dir(path)); len(left) != 1 {
		t.Errorf("%d files left", len(left))
	}
}

// Keepsake is killed at every step of a rebuild: the next start always has a
// whole index, and knows whether the rebuild is still to do.
func TestRecover(t *testing.T) {
	for _, c := range []struct {
		name        string
		at          func(t *testing.T, path string)
		want        Age
		interrupted bool
	}{
		{"nothing was going on", func(t *testing.T, path string) { Abandon(path, false) }, AgeOlder, false},
		{"while building", func(t *testing.T, path string) { os.Truncate(besidePath(path), 5000) }, AgeOlder, true},
		{"before the first file", func(t *testing.T, path string) { removeIndex(besidePath(path)) }, AgeOlder, true},
		{"marked ready", func(t *testing.T, path string) { setMark(path, markReady) }, AgeOlder, true},
		{"between the two renames", func(t *testing.T, path string) {
			setMark(path, markReady)
			os.Rename(path, oldPath(path))
		}, AgeCurrent, false},
		{"the same, and the new one is gone", func(t *testing.T, path string) {
			setMark(path, markReady)
			os.Rename(path, oldPath(path))
			removeIndex(besidePath(path))
		}, AgeOlder, true},
		{"after the renames", func(t *testing.T, path string) {
			setMark(path, markReady)
			os.Rename(path, oldPath(path))
			os.Rename(besidePath(path), path)
		}, AgeCurrent, true}, // the mark says so, but the index is a current one: nobody is asked
		{"before the old one went", func(t *testing.T, path string) { Switch(path) }, AgeCurrent, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			path, data := builtAt(t)
			set(t, path, oldReader)
			rebuildBeside(t, path, data)
			c.at(t, path)
			os.WriteFile(samplePath(path), []byte("x"), 0o600)
			interrupted, err := Recover(path)
			if err != nil || interrupted != c.interrupted {
				t.Errorf("interrupted %v, want %v (%v)", interrupted, c.interrupted, err)
			}
			if m, err := LookAt(path); err != nil || m.Age != c.want || m.Lines != 37 {
				t.Errorf("%+v, want age %d (%v)", m, c.want, err)
			}
			Unmark(path)
			if left, _ := os.ReadDir(filepath.Dir(path)); len(left) != 1 {
				t.Errorf("%d files left", len(left))
			}
		})
	}
}

// Another program has the index open: nothing is switched.
func TestSwitchInUse(t *testing.T) {
	path, data := builtAt(t)
	set(t, path, oldReader)
	rebuildBeside(t, path, data)
	os.WriteFile(path+"-wal", []byte("in use"), 0o600)
	if err := Switch(path); err == nil {
		t.Error("switched under another program")
	}
	os.Remove(path + "-wal")
	if m, _ := LookAt(path); m.Age != AgeOlder || m.Lines != 37 {
		t.Errorf("the old index is not as it was: %+v", m)
	}
}

func TestTimeSample(t *testing.T) {
	path, data := builtAt(t)
	s, err := TimeSample(context.Background(), data, path)
	if err != nil || s.Lines != 37 || s.Bytes == 0 || s.Bytes != s.Total || s.Took <= 0 {
		t.Errorf("%+v (%v)", s, err)
	}
	if s, err := TimeSample(context.Background(), t.TempDir(), path); err != nil || s.Total != 0 {
		t.Errorf("an empty archive: %+v (%v)", s, err)
	}
	if left, _ := os.ReadDir(filepath.Dir(path)); len(left) != 1 {
		t.Errorf("%d files left", len(left))
	}
}
