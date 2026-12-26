//go:build !windows

package runfrom

// here: other systems have no such habit to warn about.
func here(string) string { return OK }
