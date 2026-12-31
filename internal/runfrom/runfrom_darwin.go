package runfrom

import "os"

func here(exe string) string {
	home, _ := os.UserHomeDir()
	return WhereMac(exe, home)
}
