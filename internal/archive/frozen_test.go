package archive

import (
	"testing"

	"keepsake/internal/parser"
)

// These lines have had these fingerprints since v0.4.0, and lines like them
// are in people's archives. If this fails, the change that made it fail
// would archive those lines a second time: undo it. NEVER change the numbers.
func TestFingerprintIsFrozen(t *testing.T) {
	const fancy = "𝓜𝓪𝓻𝓲𝓰𝓸𝓵𝓭 𝓡𝓪𝓿𝓮𝓷𝓼𝓬𝓻𝓸𝓯𝓽 𝓔𝓿𝓮𝓻𝓶𝓸𝓻𝓮 (marigold.evermore)"
	for _, c := range []struct {
		file, log string
		want      []string
	}{
		{"Dov Ashcombe.txt", "[2026/10/04 11:00]  Dov Ashcombe: morning\n[2026/10/04 11:00]  Dov Ashcombe: morning\n[2026/10/04 11:01]  Dov Ashcombe waves\n",
			[]string{"c0fc8ac082d73556fc04100ce206bc35", "bfb0bb1bcaffa32f285cc513c88738fd", "b3fdb825dece1df3834e2c1451542da4"}},
		{"cleo.marsh.txt", "[2026/10/03 10:00]  [Cleo] ~ Night Shift ~ (cleo.marsh): hello there\n",
			[]string{"cfd3eaee20bee3323dd050cf9696bb7a"}},
		{"marigold.evermore.txt", "[2026/10/01 20:00]  " + fancy + ": good evening\n",
			[]string{"54a7f35af0144e7ad5fa8d0c3f3ff869"}},
		{"chat.txt", "[2026/10/07 21:04]  Zoë Ashgrove: café at [20:15]: see you\n",
			[]string{"0c0050cbc6d27c30135793296c18bdb7"}},
	} {
		info := parser.ClassifyFile(c.file, nil)
		es := parser.Parse([]byte(c.log), info, []string{"Wren Holloway"})
		if len(es) != len(c.want) {
			t.Errorf("%s: %d entries, want %d", c.file, len(es), len(c.want))
			continue
		}
		for i, e := range es {
			if got := Fingerprint("wren_holloway", info, e); got != c.want[i] {
				t.Errorf("%s line %d: fingerprint %s, want %s", c.file, i+1, got, c.want[i])
			}
		}
	}
}
