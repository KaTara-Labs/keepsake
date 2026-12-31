package app

import (
	"errors"
	"slices"
	"time"

	"keepsake/internal/places"
	"keepsake/internal/textnorm"
	"keepsake/internal/update"
)

// The warning that a viewer may not be saving nearby chat for an avatar
// (update.NearbyMissing). Since v1.2.1 an avatar's folders are judged
// together, the warning names the folder, and it can be turned off for one
// avatar on this computer (settings.NearbyQuiet).

// NearbyGap is one avatar with recent IMs and no recent nearby chat in any
// of its folders.
type NearbyGap struct {
	// Avatar is its folder name, so an Aurora account's is its key: the
	// page shows its label (Status.AvatarLabels), never the key.
	Avatar string `json:"avatar"`
	// Folder is the one with its newest IMs, for the page only (which puts
	// the label in place of a key in it); never logged. On a Mac the page
	// gets the home folder as ~ (v1.2.2, places.Short), so a picture of the
	// warning does not show the user's name. Ref opens the real folder (Show
	// folder, see showfolder.go).
	Folder string `json:"folder"`
	Ref    string `json:"ref"`
	// ID is the bell's id for it.
	ID string `json:"id"`
}

// nearbyGaps are the avatars to warn about after a check. An avatar with a
// folder that could not be listed is left out: its nearby chat may be there.
func nearbyGaps(res update.Result, now time.Time) []NearbyGap {
	unsure := map[string]bool{}
	for _, n := range res.Unlisted {
		unsure[textnorm.Key(n)] = true
	}
	var out []NearbyGap
	for _, act := range update.ByAvatar(res.Activity) {
		if !unsure[textnorm.Key(act.Avatar)] && update.NearbyMissing(act, now) {
			out = append(out, NearbyGap{Avatar: act.Avatar, Folder: act.Dir, ID: bellID("nearby-", act.Avatar)})
		}
	}
	return out
}

// shownGaps leaves out the avatars whose warning is turned off, and lets
// Show folder open the others' folders.
func (a *App) shownGaps(all []NearbyGap) []NearbyGap {
	quiet := a.Config().Settings.NearbyQuiet
	var out []NearbyGap
	for _, g := range all {
		if slices.Contains(quiet, textnorm.Key(g.Avatar)) {
			continue
		}
		g.Ref = shown.remember(g.Folder)
		g.Folder = places.Short(g.Folder)
		out = append(out, g)
	}
	return out
}

// WarnNearby turns the nearby chat warning for one avatar off (Don't show
// again) or on again, on this computer, until it is changed back.
func (a *App) WarnNearby(name string, on bool) error {
	k := textnorm.Key(name)
	if k == "" || !slices.ContainsFunc(a.Avatars().Avatars, func(r AvatarRow) bool { return textnorm.Key(r.Name) == k }) {
		return errors.New("Keepsake does not know that avatar")
	}
	return a.switchTo(func(c *Config) {
		// A new list: the old one may be in use by a copy of the settings.
		quiet := slices.DeleteFunc(slices.Clone(c.Settings.NearbyQuiet), func(q string) bool { return q == k })
		if !on {
			quiet = append(quiet, k)
		}
		c.Settings.NearbyQuiet = quiet
	})
}
