package debugreport

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// FileName is the report's file.
const FileName = "keepsake-debug.txt"

// Top are the first lines of the report.
const Top = `Keepsake debug report

This holds only numbers and masked shapes. No chat text, names, file names or paths. You can read all of it before you send it.
Do not edit any lines below this line, or the debug report may read as corrupt and become useless.
If anything in it looks private to you, don't send it, and tell us instead.
Keepsake never sends this file. It goes nowhere unless you send it yourself.
The last line lets us check the report was not changed by accident.
`

// Marker is the line above the fingerprint.
const Marker = "===== End of the report. The next line is its fingerprint (SHA-256). ====="

// Seal adds the marker line and, as the last line, the SHA-256 of
// everything above it. It shows a change made by accident, and nothing
// more: anyone can work it out again.
func Seal(body string) string {
	body = strings.TrimRight(strings.ReplaceAll(body, "\r", ""), "\n") + "\n\n" + Marker + "\n"
	return body + fingerprint(body) + "\n"
}

// Check says whether a report is as it was made. Line ends do not count,
// because mail and chat programs change them.
func Check(report string) bool {
	report = strings.ReplaceAll(report, "\r", "")
	s, ok := strings.CutSuffix(report, "\n")
	if !ok {
		s = report
	}
	i := strings.LastIndexByte(s, '\n') + 1
	return strings.HasSuffix(s[:i], "\n"+Marker+"\n") && s[i:] == fingerprint(s[:i])
}

func fingerprint(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}
