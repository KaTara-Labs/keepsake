package app

import (
	"errors"

	"keepsake/internal/settings"
)

// When the search box looks (v1.2.7): as the user types, or only when they
// press Enter, which feels lighter with a very long history. The choice is
// this computer's.

// ManyLines is how many lines an archive may hold before pressing Enter is
// recommended, and before Keepsake starts that way for somebody who has not
// chosen. Lines, not chats: they are what a search goes through.
const ManyLines = 1_000_000

// SearchMode is the switch as the page shows it.
type SearchMode struct {
	// Mode is how it is now: settings.SearchAsType or SearchOnEnter.
	Mode string `json:"mode"`
	// Recommend puts the small "Recommended setting" tag on pressing
	// Enter. It follows the archive as it grows and changes nothing else.
	Recommend bool `json:"recommend,omitempty"`
	// Switched says that Keepsake started with pressing Enter by itself,
	// for the note beside the switch.
	Switched bool `json:"switched,omitempty"`
}

// searchMode works out the switch for an archive of this many lines. The
// user's own choice always counts. Without one, the number of lines at the
// first look after a start decides, and holds until Keepsake is closed: an
// archive growing past ManyLines never changes how the box works under
// somebody's hands.
func (a *App) searchMode(lines int) SearchMode {
	a.mu.Lock()
	defer a.mu.Unlock()
	m := SearchMode{Mode: a.cfg.Settings.SearchChoice(), Recommend: lines > ManyLines}
	if a.searchStart == "" {
		a.searchStart = settings.SearchAsType
		if m.Recommend {
			a.searchStart = settings.SearchOnEnter
		}
	}
	if m.Mode == "" {
		m.Mode, m.Switched = a.searchStart, a.searchStart == settings.SearchOnEnter
	}
	return m
}

// SetSearchMode keeps the user's choice.
func (a *App) SetSearchMode(mode string) error {
	if mode != settings.SearchAsType && mode != settings.SearchOnEnter {
		return errors.New("unknown choice for searching")
	}
	if a.Config().Settings.SearchMode == mode {
		return nil
	}
	return a.switchTo(func(c *Config) { c.Settings.SearchMode = mode })
}
