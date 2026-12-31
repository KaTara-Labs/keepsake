//go:build !(darwin && cgo)

package places

func askICloud(path string) bool { return false }
