package app

import (
	"keepsake/internal/index"
	"keepsake/internal/sorting"
	"keepsake/internal/viewers"
)

// The user's own lines (v0.24.1: "your own messages should be in a
// contrasting colour so you can quickly find them"). A line is the user's
// when its speaker is the avatar whose log it is (the same rule as
// Travel's selfName), or any other avatar the archive knows: all of
// them, turned off ones too, since those are still the user's lines. A
// system line, or one with no speaker, is never "mine". It only reads.

// Mine returns a quick test for a line's avatar (folder name), speaker and
// kind. Names are worked out once per avatar and speaker, so a page of
// thousands of lines costs a map look-up each.
func (a *App) Mine() func(avatar, speaker, kind string) bool {
	own := map[string]bool{}
	names := a.ownNames()
	// The names given to accounts named with a key, and the names any
	// avatar had before, are names their lines are written under (v1.2.3).
	for k, n := range names.Given {
		if l := sorting.Loose(n); l != "" && viewers.IsAccount(k) {
			own[l] = true
		}
	}
	for _, l := range names.Also {
		for _, n := range l {
			own[sorting.Loose(n)], own[index.OwnNameKey(n)] = true, true
		}
	}
	if ix := a.Index(); ix != nil {
		if names, err := ix.AvatarNames(); err == nil {
			for _, n := range names {
				if l := sorting.Loose(n); l != "" {
					own[l] = true
				}
			}
		}
	}
	return mineTest(own, names)
}

func mineTest(own map[string]bool, names index.Names) func(avatar, speaker, kind string) bool {
	selfs := map[string]func(string) bool{}
	seen := map[[2]string]bool{}
	return func(avatar, speaker, kind string) bool {
		if kind == "system" || speaker == "" {
			return false
		}
		k := [2]string{avatar, speaker}
		if v, ok := seen[k]; ok {
			return v
		}
		self := selfs[avatar]
		if self == nil {
			self = selfTest(names.Self(avatar))
			selfs[avatar] = self
		}
		v := self(speaker) || own[sorting.Loose(speaker)]
		seen[k] = v
		return v
	}
}
