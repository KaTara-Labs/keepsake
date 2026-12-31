// Package brand holds everything that names or pictures the product: its
// name, the company, the copyright line, the small header logo and the
// larger picture shown on the About tab and the quiet screens.
//
// It all comes from one swappable brand folder, so a fork can rebrand by
// replacing that folder and nothing else. official/ holds the official
// brand, which every normal build uses. It is all rights reserved, not
// covered by the code's GPL licence (see BRANDING.md): whoever releases
// their own version must replace it. placeholder/ holds neutral pictures
// that are free to use, built in with "-tags placeholder" instead.
//
// The Windows icon and version details are made from the same folder by
// scripts/winres.
package brand

import (
	"encoding/json"
	"errors"
	"io/fs"
)

// FileName is the brand folder's text file.
const FileName = "brand.json"

// Pictures the page can ask for, by file name.
const (
	Logo = "logo.png" // the header logo, about 80 pixels square (shown at 36)
	Art  = "art.png"  // the larger picture, about 400 pixels square
)

// Info is the brand folder's text.
type Info struct {
	Name      string `json:"name"`      // the full product name: window title, About, Explorer
	ShortName string `json:"shortName"` // the name in running text
	Company   string `json:"company"`   // Explorer's Company field
	Copyright string `json:"copyright"` // Explorer's Copyright field and the About tab
	ArtAlt    string `json:"artAlt"`    // a description of the picture, for screen readers
	MacID     string `json:"macId"`     // the name macOS knows the app by; a fork needs its own, and it must never change
}

// Parse reads a brand.json and checks every field is filled in, so a
// broken brand folder fails the build instead of showing blanks.
func Parse(b []byte) (Info, error) {
	var in Info
	if err := json.Unmarshal(b, &in); err != nil {
		return in, errors.New("brand.json: " + err.Error())
	}
	for name, v := range map[string]string{"name": in.Name, "shortName": in.ShortName, "company": in.Company, "copyright": in.Copyright, "artAlt": in.ArtAlt, "macId": in.MacID} {
		if v == "" {
			return in, errors.New("brand.json: " + name + " is empty")
		}
	}
	return in, nil
}

var info = mustLoad()

func mustLoad() Info {
	b, err := fs.ReadFile(Files(), FileName)
	if err == nil {
		var in Info
		if in, err = Parse(b); err == nil {
			return in
		}
	}
	// The folder is embedded at build time and tested, so this cannot
	// happen in a released program.
	panic(err)
}

// Get returns the brand's text.
func Get() Info { return info }

// Files is the brand folder: brand.json, Logo and Art.
func Files() fs.FS {
	sub, err := fs.Sub(embedded, root)
	if err != nil {
		panic(err) // root is a constant naming an embedded folder
	}
	return sub
}
