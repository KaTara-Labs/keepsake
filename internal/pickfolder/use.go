package pickfolder

// Use makes Pick try f first (v1.1.0): on a Mac, Keepsake's own window
// shows the folder window itself, so it belongs to Keepsake and choosing a
// folder there is all the permission macOS needs. f answers "" for Cancel,
// and an error when it can't show one (Keepsake is in the browser): then
// the usual way is taken. Call it before anything can be picked.
func Use(f func(title, start string) (string, error)) {
	usual := native
	native = func(title, start string) (string, error) {
		path, err := f(title, start)
		switch {
		case err != nil:
			return usual(title, start)
		case path == "":
			return "", ErrCancelled
		}
		return path, nil
	}
}
