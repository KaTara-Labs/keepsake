# Branding

The **code** of Keepsake is free and open source under the GNU General Public License, version 3 or later (see `LICENSE`). You may use, change and share it; a changed version you share must stay open source under the same licence.

The **brand** is not covered by that licence. This means:

- the names **"Keepsake by KaTara Labs"** and **"KaTara Labs"**,
- the **icon** (the "KS" tile, with and without the infinity mark),
- the **artwork** (the Quill and Lantern picture and any other official pictures),
- the **website's pictures** (the Keepsake seal and the screenshots, which show made-up chats only).

They belong to KaTara Labs, all rights reserved, and may not be used without permission. The app's files are in **`internal/brand/official/`** and the website's pictures in **`site/img/`**; each folder has its own notice. They are in this repository only so that the official Keepsake and its website can be made from it.

You may build Keepsake with them for your own use, and you may pass on unchanged copies of the official Keepsake downloads, with the name, icon and artwork in them. **If you release your own version, you must replace them** with your own name, icon and artwork, so nobody mistakes it for the official app.

**Forks are welcome**, and rebranding is easy: everything that names or pictures the app comes from `internal/brand/official/`. Replace `brand.json` and the pictures there, and build. `internal/brand/placeholder/` has neutral pictures that are covered by the code licence, so you may use them; `KEEPSAKE_BRAND=placeholder scripts/build.sh`, or `go build -tags placeholder`, builds with those (change the names in its `brand.json` too). The `site` folder is Keepsake's own website: leave it out, or use your own words and pictures.

The icon's lettering was made with Cormorant Garamond Bold (SIL Open Font License 1.1, from the Fontsource package 5.3.0) and turned into outlines, so no font is included. The font's licence allows this; it does not make the icon free to reuse.

Questions about using the name or artwork: ask KaTara Labs.
