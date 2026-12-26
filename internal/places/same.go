package places

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
)

// Folders by what they are, not by how their path is written (v0.23.7).
//
// Two paths can name the same folder without looking alike: a symbolic
// link, a Windows junction (mklink /J, which needs no administrator), a
// second drive letter (subst) or a different spelling all lead there. On
// Windows, Go has not followed junctions in filepath.EvalSymlinks since
// Go 1.23, so comparing paths as text, even with links followed, let
// "Delete old copy" in v0.23.6 delete a folder still in use that the
// settings reached through a junction.
//
// Examine asks the file system itself which folder a path is, following
// every link and junction the way opening it would, and which folders
// hold it: the parents of the path as given and the parents of its real
// path (with every link and junction in it resolved), so a link anywhere
// on the way is seen. Holds then compares folders by identity (the device
// and file number on macOS and Linux, as os.SameFile does; the volume and
// file index on Windows).
//
// Examine fails closed: a folder that is there but cannot be looked at
// (access denied, a loop of junctions, a real path that cannot be worked
// out) is an error, never skipped. Only "not there" is not an error: a
// folder that does not exist holds nothing, and when it is inside an old
// copy that is seen from the nearest folder above it that does exist.

// fileID is a folder's identity on its file system.
type fileID struct{ dev, ino uint64 }

// Folder is one folder as the file system knows it.
type Folder struct {
	Path   string          // as given
	there  bool            // the folder itself exists
	none   bool            // nothing of the path exists, not even its drive
	self   fileID          // the folder, or the nearest existing folder holding it
	within map[fileID]bool // self and every folder holding it
}

// CannotTell is the error Examine gives for a folder it cannot look at.
// It deliberately does not unwrap, so a failure to work out a real path
// can never be taken for "not there".
type CannotTell struct {
	Path string // the path that could not be looked at
	Err  error
}

func (e *CannotTell) Error() string { return "could not look at " + e.Path + ": " + e.Words() }

// Words are the system's own words for why, without the path.
func (e *CannotTell) Words() string {
	err := e.Err
	var pe *fs.PathError
	for errors.As(err, &pe) {
		err = pe.Err
	}
	var le *os.LinkError
	if errors.As(err, &le) {
		err = le.Err
	}
	if err == nil {
		return "the system did not say why"
	}
	return err.Error()
}

// Examine looks up the folder at path; see the package notes above.
func Examine(path string) (Folder, error) {
	f := Folder{Path: path, within: map[fileID]bool{}}
	p, err := filepath.Abs(path)
	if err != nil {
		return f, &CannotTell{Path: path, Err: err}
	}
	for q := filepath.Clean(p); ; {
		id, err := idOf(q)
		if err == nil {
			real, err := realOf(q)
			if err != nil {
				return f, &CannotTell{Path: q, Err: err}
			}
			f.there, f.self = q == filepath.Clean(p), id
			for _, start := range []string{q, real} {
				for d := start; ; {
					id, err := idOf(d)
					if err != nil {
						return f, &CannotTell{Path: d, Err: err}
					}
					f.within[id] = true
					up := filepath.Dir(d)
					if up == d {
						break
					}
					d = up
				}
			}
			return f, nil
		}
		if !absent(err) {
			return f, &CannotTell{Path: q, Err: err}
		}
		up := filepath.Dir(q)
		if up == q {
			f.none = true
			return f, nil
		}
		q = up
	}
}

// There says whether the folder itself exists.
func (f Folder) There() bool { return f.there }

// Holds reports whether g is f itself or somewhere inside it, by the
// folders themselves. A folder that is not there holds nothing; one that
// is not there is inside f when the nearest folder above it that is there
// is f or inside f.
func (f Folder) Holds(g Folder) bool { return f.there && !g.none && g.within[f.self] }

// Overlap reports whether a and b are the same folder or one holds the
// other.
func Overlap(a, b Folder) bool { return a.Holds(b) || b.Holds(a) }

// absent says whether err means the path is not there: the folder, or a
// folder on the way to it, does not exist (or is a file), or its drive
// holds no disc or card.
func absent(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) || notReady(err)
}
