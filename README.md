# Keepsake by KaTara Labs

Keep, search and reread your Second Life chat logs, entirely on your own computer.

**New here? Start at the [Keepsake page](https://katara-labs.github.io/keepsake/).**

Keepsake reads the chat logs your Second Life viewer saves, copies every line into its own archive, and gives you a search page with a reading pane. There is no account and no telemetry. Keepsake only goes online to check for a new version of the app, and only with your say-so. Press "Check for app update" to check once, or turn on "Auto check on app launch" to give Keepsake permission to check each time it starts. It is off until you turn it on, and you can turn it off again at any time. Your chats are never sent anywhere.

The code is free and open source under the GNU General Public License, version 3 or later (GPL-3.0-or-later); the name, icon and artwork are not covered by it (see [BRANDING.md](BRANDING.md)).

> **Status:** Keepsake runs on 64-bit Windows 10 and 11, as one program file with nothing to install. Mac coming soon. The Windows program is not code-signed, so Windows may show a warning the first time you open it: see [Opening Keepsake for the first time](UNSIGNED-APP-HELP.md).

## Why no AI?

**Why Keepsake is so careful**

These are real conversations with real people. They trusted you with their words, often privately, and they can't speak up about where those words go.

That's why Keepsake has no AI search. An online AI would mean sending pieces of your chats to another company. Keepsake searches them right here on your computer instead. It may not guess what you meant, but it doesn't share their words either.

Keeping them safe is partly up to you, too. Keepsake's saved copies are not encrypted, so look after your computer and your backups.

## What it does

- **Keeps everything.** Every chat line is copied into the archive in full, including the exact original text. Keepsake never deletes or shortens anything because a log file was deleted, moved or rewritten. Your original logs are only ever read, never changed.
- **Shows where each line came from.** Every search result and the reading pane name the original log file and line number, show whether the original is still on disk, and list any duplicate copies the line was found in.
- **Searches properly.** `AND`, `OR`, `NOT`, brackets, "exact phrases", wildcards, `NEAR`, filters for person, chat, avatar, chat type and dates, and regular expressions. A plain word also matches inside longer ones; words in quotes match whole words only. Case and accents are ignored.
- **Finds names and lines as you type, or when you press Enter.** The search box counts the matching friends, groups, conferences, System and Nearby chats, by any name they have had, and lists them; click one and the next search looks only in that chat. Lines from your chats are found at the same time, behind **Search lines for …**. A small box under the tabs finds a name in the list in view. The line under the search box lets you choose: search **as I type** (names that match appear while you type; pick one, or press Enter to search every line), or **when I press Enter**, which might feel less laggy on large chat histories. Keepsake starts with Enter by itself when your archive holds more than 1,000,000 lines; once you choose, your choice stays. The same switch is in Settings › Chats › Searching.
- **Reads like a chat.** The left panel lists your **Friends** (the people your avatar has sent instant messages to; Keepsake reads logs, not the Second Life friends list), **Conferences**, **Groups**, **System** (notices nobody typed) and **Nearby** (what was said around you, one row for each of your avatars). Pick one to read the whole chat, newest at the bottom, and jump to any date. Type a name and press Search to see every line in that chat that mentions it. Your own lines stand out. Side by side, the lists and the chat scroll separately.
- **Looks everywhere for a friend.** With a friend picked, **Everywhere** shows your chat with them, what they said in groups, conferences and nearby chat, and lines that name them, before you type a word. Clicking a name clears the words and filters of the last search, and **Clear all** starts over.
- **Shows names, not numbers.** Where a log holds only Second Life's link to a person, Keepsake shows the name it learnt from the teleport offers in your own IMs. For someone it cannot know, **Who is this?** names every line of theirs at once. The raw log view stays exactly as written.
- **Sorts the lists your way.** Move, hide, merge, split or name rows. Keepsake suggests names that might be the same friend or group (“Same chat?”) and never merges an unsure one by itself. **Change History** can undo every one of these changes.
- **Knows your friends by every name.** Friends show under the display name they have now, with the account name underneath, and any display name they ever had finds them, typed in plain letters too. A friend's page lists those names with the days they were first and last seen. Click a name on a chat line to see the profile, search what they said, give them another name to find them by, or copy the name. **Also called…** takes any name: a nickname, or a plain spelling of a name in letters Keepsake can't read. It finds them in the lists, in the search box and with `from:`, and where a chat mentions them. It never renames or joins anybody.
- **Remembers your friends.** A friend's page has room for a picture and your own notes: rezday, how you met, tags.
- **Calendar.** Your friends' rezdays and the anniversaries of your first chat, month by month. A date worked out from chat is marked as a guess.
- **Travel.** Where your avatars teleported, from Firestorm's own teleport list, with your notes, tags and pictures, simple statistics, and guesses from your logs at who was with you, always marked as guesses.
- **Export.** Save part of a chat, search results or your trips as Markdown, a spreadsheet (CSV) or a printable page, with **Initials only** if you want names shortened.
- **Import.** Copy in chats from another computer, an old backup or a USB stick. Keepsake shows what it found before it adds anything, and never adds the same line twice.
- **Avatars.** Choose which of your avatars Keepsake reads, and give any of them a name of your own. For an Aurora account, that name also tells Keepsake which lines are yours. If you changed an avatar's name, list its old names under **Also known as…**, so its older lines count as yours too.
- **Looks after the archive.** Check archive health, backups to a folder you choose, Tidy archive, and a Danger zone in Settings that deletes your data when you want it gone.
- **Works on two computers.** With the **parcel drop** each computer keeps its own archive and they swap copies through a folder both can see: a folder in Dropbox or another sync service, a shared drive or a USB stick. Keepsake drops off what is new when it closes and picks up when it opens. Keepsake asks once whether you want it; in the setup guide you can choose the folder right there. It is off until you choose the folder, and asks before it takes anything from a computer it does not know. See [How it stores your chats](#how-it-stores-your-chats).
- **Or on one shared archive.** Point Keepsake on each computer at the same archive folder, on a drive they can all open, and each adds its own logs. No two computers ever write the same file. Do not use a cloud folder (Dropbox, OneDrive, iCloud, Google Drive) for the archive or for backups: the sync service can hold a file while Keepsake writes it. If you want a copy in the cloud, back up to a local folder and copy that there yourself.
- **Shows where everything lives.** Settings lists each folder Keepsake uses (archive, search index, computer ID, settings) with its size, lets you move any of them safely, warns if any of them, or your backups, are or would end up in a cloud folder (in pink for the archive and the backups), and keeps an eye on the archive's size.
- **Never looks frozen.** Long jobs show a progress bar with the step, counts, percentage, time so far and time left, and a Stop button that loses nothing. You can search while the index is being built. Results appear as soon as the first page is found; the counts follow a moment later, and a new search cancels the old one.

Older versions are in the [changelog](docs/CHANGELOG.md).

### Viewers it reads

| Viewer | Chats |
|---|---|
| Firestorm | yes |
| Second Life Viewer (the official one) | yes |
| Aurora | **Beta**: its logs have the same shape as Firestorm's, but this has not been tested on a live Aurora install |
| Another viewer that saves plain-text logs of the same shape | yes, with **Other** in the setup guide, or **Find my chat logs myself** in Settings › Chats |

Travel is made for Firestorm's teleport list; it does not read Aurora's.

Your viewer has to be saving chats: Keepsake can only find what the viewer wrote down.

## Running it

If you downloaded the Windows zip: **extract the zip first**, to a folder you will keep, such as `C:\Keepsake`, **not** your Downloads folder. Then open `keepsake.exe` in that folder. [Opening Keepsake for the first time](UNSIGNED-APP-HELP.md) shows how to check your download and what to do if Windows shows a warning. We can only vouch for downloads that come straight from our own GitHub page.

**On a Mac (coming soon):** the Mac app is for Macs with Apple's own chip (M1 or later) and macOS 13 or later. Drag `Keepsake.app` from the zip to your Applications folder and open it there. It is not signed by a registered Apple developer, so macOS stops it the first time: [On a Mac](UNSIGNED-APP-HELP.md#on-a-mac) shows how to check the download and use **Open Anyway**.

To build it yourself, run this in the top folder of this repository (needs Go 1.27.5 or later; the first build downloads the modules listed under [Dependencies](#dependencies)):

```bash
go build -o keepsake ./cmd/keepsake
```

On Windows, name the program `keepsake.exe` instead: `go build -o keepsake.exe ./cmd/keepsake`. A plain build like this has no icon and also opens a console window; the release build below has the icon and opens no console.

Run it. The first time, a short setup guide helps you find your chat logs, and reads none of them until you press **Start**. Unless you choose another folder, the archive goes in `Documents/Keepsake` (or, if your Documents folder is inside a cloud folder, the guide suggests `Keepsake` in your user folder). On a Mac it is always `Keepsake` in your home folder, so Keepsake needs no permission for your Documents:

```bash
./keepsake
```

Or point it at a log folder (repeat `-logs` for several):

```bash
./keepsake -logs "/path/to/Firestorm_x64" -data "/path/to/Keepsake data"
```

On Windows, Keepsake opens in its own app window (title bar, taskbar icon, normal close button), using the Microsoft Edge WebView2 runtime, which is part of Windows 11 and already on most Windows 10 PCs. Closing the window quits Keepsake; a running update stops safely first. The window remembers its size and position on each computer, and starting Keepsake again while it is open brings the open window to the front. If WebView2 is missing or not working, Keepsake says so in one line and opens in the browser instead. A build for Linux opens in the browser, which has a **Quit** button at the top.

On a Mac, Keepsake also has its own window, made with the web view that is part of macOS, with the usual menus (Keepsake, Edit, Window, Help) and an icon in the Dock. **Closing the window quits Keepsake**, as on Windows: it has one window, and nothing keeps reading or running where you can't see it. A running update stops safely first. A Mac build made without Apple's command line tools (`CGO_ENABLED=0`) opens in the browser.

The Windows release exe is a window program, so double-clicking it shows no console. Start-up problems appear in a plain message box and in `keepsake.log` in the settings folder.

For everyday use, choose folders in **Settings** instead; they are saved in `settings.json` in this computer's own app folder. The options still work and win for that run (Settings then shows the folder as set by the option): `-logs`, `-data`, `-state` (this computer's own folder for settings, and the identity and index unless moved), `-no-browser` (open neither the window nor the browser, and show no messages on screen: for tests), `-no-window` (use the browser instead of Keepsake's own window), `-console` (for developers: print to the Command Prompt it was started from, and allow the window's developer tools), `-no-update` (skip reading new chat logs at launch and while open, for this run; the search index still loads the archive and Check for new chats still works), `-rebuild` (throw away the search index and rebuild it from the archive, the same as Settings › Troubleshooting › Rebuild search index), `-speedcheck` (make a debug report, below, and exit), `-port`, `-version`, `-selftest <empty folder>` (the headless self-test, below). Two options are for tests only and not listed by `-help`: `-viewers <folder>` (look for viewers' chat folders there instead of the usual places; repeat for several) and `-welcome` (open the first-run guide even when settings exist). A run with `-logs` and no `-viewers` never looks for viewers.

Try it with the made-up sample logs (the setup guide opens first here too):

```bash
go run ./cmd/keepsake -logs testdata/logs -data /tmp/keepsake-demo/data -state /tmp/keepsake-demo/state
```

Windows build from a Mac or Linux machine: `scripts/build.sh` (produces `dist/keepsake-<version>-windows-amd64.exe`, unsigned). It first runs `scripts/winres`, which scales the icon and writes it, the manifest (sharp high-DPI scaling) and the version details into `cmd/keepsake/rsrc_windows_amd64.syso` for the linker, using only the standard library. `scripts/package.sh` then makes the download from that exe: the zip and `SHA256SUMS.txt`.

Mac build, on a Mac with Apple's command line tools (`xcode-select --install`): `scripts/build-mac.sh` makes `dist/keepsake-<version>-macos-arm64/Keepsake.app`, with its icon and details from the brand folder. It is not signed by an Apple developer; it gets an "ad-hoc" signature, which names nobody and only seals the files, because without one macOS calls a downloaded app damaged. `scripts/package-mac.sh` then makes the download: the zip and `SHA256SUMS-macos.txt`.

Releases are built on GitHub by `.github/workflows/release.yml`, which a maintainer starts by hand. It tests the code, builds the Windows exe and the Mac app and their zips, runs the self-test of each on its own system and makes one draft release with both.

The [Keepsake page](https://katara-labs.github.io/keepsake/) is the `site` folder. `.github/workflows/pages.yml`, also started by hand, puts it on GitHub Pages. If you change a script in a page, change its hash in that page's Content-Security-Policy too: `go test ./internal/website` checks it, and every link and picture. The pictures in `site/img` are all rights reserved, not covered by the code licence.

### Removing Keepsake

There is no installer, so nothing to uninstall. In Settings › Storage and backup, note the folders shown, then use **Danger zone: delete data › Delete everything…** and press **Quit**. Then delete the `Keepsake` folder in `%LOCALAPPDATA%`, your archive folder, any old copies or backups you don't want, and the folder you extracted Keepsake to. [The removal steps](https://katara-labs.github.io/keepsake/windows-warning/index.html#remove) go through it one by one. Leave your viewer's chat log folder alone: those are your original chats. For a Mac, see [Removing Keepsake from a Mac](UNSIGNED-APP-HELP.md#5-removing-keepsake-from-a-mac).

### Debug report and speed check

**Settings › About › Debug report › Make a debug report** writes one plain text file, `keepsake-debug.txt`, for finding out why Keepsake is slow or reads something wrongly. It times the slow parts on the archive in use, and adds counts, how it found which lines are yours, the last checks for new chats and where the time of each went, how many lines are there under more than one avatar, the kinds of problems seen, and the shapes of the log lines with every letter and digit hidden. It holds no chat text, names, file names or paths, and is never sent anywhere. It only reads.

`keepsake -speedcheck` makes the same report without a window: it prints it and saves it in the settings folder. Use the same `-data`, `-state` and `-logs` as usual. Keepsake must be closed, and closed properly the last time. The last line of the file is a SHA-256 of everything above it, so a report changed by accident can be noticed.

### Headless self-test

`keepsake -selftest <folder>` runs the risky features end to end with no window, no message boxes and no real data. It writes made-up chat logs into that folder, then checks archiving, search, sorting, Calendar, Export, Travel, Import, avatars, backups, Tidy archive and deleting data on them, including that the chat logs themselves are never changed.

It prints a PASS or FAIL line per step, writes them to `selftest-report.txt` in that folder (counts only: no chat text, names or paths) and exits with 0 when every step passed, 1 when one failed and 2 when it could not run. The folder must be empty or not exist yet, so the self-test can never touch anything else. Keepsake's own log lines go to `selftest-keepsake.log` there. On Windows run it as `start /wait "" keepsake.exe -selftest <folder>` so a `.bat` gets the exit code.

### Brand folder

Everything that names or pictures the app (the name, company and copyright line, the icon, the header logo and the larger picture) comes from one brand folder, so a fork can rebrand by replacing it (see `internal/brand` and [BRANDING.md](BRANDING.md)):

| File | Used for |
|---|---|
| `brand.json` | the name, short name, company, copyright line, and a description of the picture |
| `icon-large.png`, `icon-small.png` | the Windows and Mac icon (large and small sizes), square, transparent corners |
| `logo.png` (80 px) | the header logo, made from `icon-small.png` |
| `art.png` (400 px) | the About tab, the first-run welcome, "nothing found" and the rebuild progress, made from a larger original that is not in the repository |

The official files are in `internal/brand/official`, and every normal build uses them. They are **all rights reserved, not covered by the code licence**: if you release your own version, replace them. Neutral placeholders you may use are in `internal/brand/placeholder`; `KEEPSAKE_BRAND=placeholder scripts/build.sh` or `go build -tags placeholder` builds with those.

### Measuring speed and size

`scripts/makestress` writes any amount of made-up logs with all the messy shapes real logs have, the same every time:

```bash
go run ./scripts/makestress -out /tmp/stress -mb 100
```

`scripts/measure` archives and indexes a log folder in a throwaway folder and prints sizes, timings, search hit counts and a SHA-256 digest of every search's results. It prints no chat text, names or paths, so it is safe to run on real logs, and two versions giving the same digests find exactly the same lines in the same order:

```bash
go run ./scripts/measure -logs /tmp/stress > numbers.json
```

The speed guard (`internal/speedguard`) is a test that fails when something people wait for begins to do much more work than it did. `scripts/checkspeed` runs the same on a history as large as a real one. See [Speed rules](CONTRIBUTING.md#speed-rules).

## Search language

| Type | Finds |
|---|---|
| `lighthouse boots` or `lighthouse AND boots` | lines with both words |
| `boots OR coat` | either word |
| `NOT bot` | leaves out lines with the word |
| `lighthouse AND (boots OR coat)` | brackets group parts |
| `"new boots"` | these exact words, in this order, not parts of longer ones |
| `light*`, `b?ots` | `*` is any letters, `?` one letter, within one word |
| `boots NEAR lighthouse`, `boots NEAR/3 lighthouse` | both within 10 (or 3) words in one line |
| `/b[o0]{2}ts/` | a regular expression (case is ignored) |
| `from:Maple`, `from:"Maple Fairweather"` | who said it |
| `in:"Midnight Market"`, `avatar:wren` | which chat, which of your avatars |
| `type:group` | `im`, `group`, `conference`, `nearby` |
| `before:2026-11-14`, `after:2026-10`, `after:2025` | dates by day, month or year |

Dates leave out the whole period you name: `after:2026-11` means from December 1, `before:2026-11` means up to October 31, and `after:2026-11-14` means from November 15.

Operators are written in capitals, so everyday "and", "or" and "not" are searched as words. Without quotes, a word also matches as part of a longer one, so `boot` finds `boots`; in quotes it matches whole words only, so `"boot"` does not. Words and typed names ignore case and accents: `cafe` finds `café`, `from:Zoe` finds `Zoë`, and `from:Zoë` finds `Zoe`. Typed names also match fancy lookalike letters often used in display names (`from:Zoe` finds `𝓩𝓸𝓮` and `ᴢᴏᴇ`) and the usual plain spellings of letters such as `ø`, `ß` and `æ` (`from:Soren` finds `Søren`). A name you gave a friend in **Also called…** works too (`from:Nicky`).

## How it stores your chats

```
<data folder>/
  notebooks/
    <computer-id>/              one folder per computer; only that computer writes here
      chunk-000001.jsonl.gz     archived lines, compressed; written once, never changed
      chunk-000002.jsonl.gz
      manifest.json             size and time of every log file this computer archived,
                                and how far it has read each one
      checksums.json            size, SHA-256 and record count of every chunk this computer
                                wrote, for Check archive health
      merged.json               which small chunks Tidy archive merged into which
      sorting.json              your own sorting of the Friends, Conferences, Groups, System and Nearby tabs:
                                every move, hide, merge and name, and your avatars'
                                old names (Also known as…), as a history;
                                .bak beside it is the last good copy
      profiles.json             your own pictures and notes for friends: every
                                save, picture change and removal, as a history, with
                                Undo in Change History; .bak beside it is the last good copy
      travel.json               every trip read from Firestorm's teleport_history.txt,
                                kept even when Firestorm trims its list, and
                                your names, notes, tags, people, pictures, pins and hides
                                for them, as a history with Undo in Change History; .bak
                                beside it is the last good copy
      avatar-names.json         the names you gave your own avatars, for your other computers
      pictures/                 the small copies of those pictures (at most 256 by 256,
                                PNG or JPEG), and trip pictures (whole, longest
                                side 1280), each named by the SHA-256 of its contents
      merged-originals/         the small chunks a tidy merged, moved here unchanged;
                                no longer read; Clean up… in Settings deletes them
                                after checking every merged chunk again
```

- **Notebooks are the archive.** Each chunk holds full records: chat, speaker, time, text, the raw original bytes, and the file and line they came from.
- **The search index is a cache.** It lives on each computer (never in the data folder), is built from all notebooks, and can be deleted at any time (`-rebuild`). It holds the text to search and where each line came from, but not a second copy of the raw bytes: "Open the whole raw log" reads those from the notebooks. Names are stored once in small lookup tables, so the index is about four to five times the size of the chat logs. When a new version reads chats better than the one that made the index, Keepsake asks before it builds it again: it says about how long that takes on this computer, and the answer can be **Not now**. The new index is built beside the old one, which stays in use until the new one is finished and checked, so a cancelled or interrupted rebuild loses nothing. The archive is only read. An index made by a newer Keepsake is left alone unless the user chooses to rebuild it.
- **Duplicates collapse by fingerprint**: avatar, chat, date, timestamp, speaker, text and an occurrence count. So the same line in a sync-conflict copy, a per-device copy or another computer's logs is stored once, while two genuinely identical lines in the same minute are both kept.
- **Where things live by default.** The archive goes in `Documents/Keepsake`; a new user whose Documents folder is in a cloud folder is offered `Keepsake` in their user folder instead, and on a Mac a new archive always goes there. An archive already in use is never moved. The search index, the computer ID (`computer.json`), `settings.json`, `avatars.json` (which avatars are read) and a few other small files go in this computer's own app folder, `Keepsake` in Local AppData on Windows and in `~/Library/Application Support` on a Mac, which is never synced. All but the settings file can be moved in Settings.
- **Moving a folder never risks the archive.** Keepsake copies everything to the new place, reads every copy back and compares its SHA-256 with the original, and only then saves the new place in the settings. Cancelling, or any error, removes only the unfinished copy. The old archive folder is left in place, with a small `.keepsake-old-archive` marker, and listed in Settings › Storage and backup with **Show me this folder** and **Clean up…** (type Delete to confirm; refused if the folder is the archive, a backup, a chat log folder or any folder Keepsake uses, compared through links and junctions, or one Keepsake cannot look at, has no marker, or changed after the move); the old index files are deleted, because the index is only a cache. Jobs run one at a time, so nothing writes while a move runs.
- **Check archive health** (Settings › Troubleshooting) reads every archive file and only reads: it never fixes, moves or deletes anything. It uses everything the archive knows about itself: gzip's own CRC-32 in every chunk, every record decoding, the size, SHA-256 and record count in `checksums.json`, the chunk numbers (1, 2, 3 … with no gaps), and the list of chunks the search index has read. It names every damaged or missing file and says what that means, and lists any file that is not part of the archive (a stray or a leftover temporary file) as harmless. `keepsake.log` gets the counts only. `checksums.json` is a separate file, so no chunk, record or fingerprint changes; chunks written before v0.8.0 get their checksums once, during an update, and only after being read back in full without an error. A chunk number is never used twice.
- **Several computers, one picture.** Each computer writes only its own folder in `notebooks`, and Keepsake shows them together. Sorting decisions, trip changes and avatar names from every computer form one history, newest last; an undo works on another computer's change too, and is written in this computer's own file. Notes and pictures for a friend work the same way, except that notes written on both computers without either having seen the other's are both shown. Which avatars are read, and day or month first, stay per computer. A `sorting.json`, `profiles.json` or `travel.json` that refers to another computer's change gets a higher version number, which older versions show but do not write to; others stay as they were.
- **Parcel drop** (Settings › Storage and backup) carries a computer's own notebook, and the imports made on it, to the user's other computers through a drop-off folder. Each computer has its own folder there, `Keepsake parcels/<computer-id>`, and writes nowhere else: the same files as in the archive, then `parcel.json`, the list of all of them with size and SHA-256, last. Every file is written under a temporary name and then renamed. Before a drop-off Keepsake looks once more for new chat. A pick-up reads only files in the list, checks each one, and adds it to the archive under that computer's ID, exactly as if the two shared one archive; the files that say what the chunks hold go in only once every chunk is there. A file that is missing, not whole or only online waits for the next time; a “conflicted copy” is never read. A computer not seen before, or one whose Keepsake was set up again, is asked about first; a parcel with this computer's own ID that it did not write stops everything; a parcel of a newer format waits for an update. Nothing in the drop-off folder is ever deleted, so after a Tidy archive it holds both the small chunks and the merged ones. The drop-off folder must be apart from the archive, the backups and the chat logs. Closing the window waits for the drop-off, with **Skip for now**; closing again, logging off or shutting down does not wait.
- **Backups** (Settings › Storage and backup) copy the archive into a folder you choose, best on another drive. Only the archive: the index is a rebuildable cache and is never backed up. The backup is plain files in the same layout (a `notebooks` folder), with `keepsake-backup.json` marking it and `How to restore.txt`. The first backup copies everything; later ones copy only new chunks and the two small files that change (chunks never change, so one already there with the same size and time is skipped). Every file is copied under a temporary name, read back and compared with the archive's copy (size and SHA-256), and only then given its real name, so a backup cut short (Stop, a crash, a full drive) leaves nothing half done and the next one carries on. A chunk is only copied if it is intact in the archive. Nothing is ever deleted from the backup folder, and a chunk that differs between the archive and the backup is reported and left alone. The backup folder must be apart from the archive and the chat log folders, and empty or an earlier Keepsake backup; a synced folder gets a warning first. A reminder shows when the last backup is over 30 days old (or there is none), and Keepsake can back up by itself every 7, 14 or 30 days while it is open (off by default; there is no background service).
- **Restoring by hand.** Quit Keepsake (on every computer sharing the archive). Make a new, empty folder, copy the backup's `notebooks` folder into it, start Keepsake and choose that folder as the archive (Settings › Storage and backup › Your archive › Change…, or `-data`). Keep your current archive as it is until you are happy with the restored one. To bring back one damaged file, quit Keepsake and copy just that file from the backup to the same place in the archive. Then run Check archive health. There is no restore button yet. After a tidy the backup holds both the old small chunks and the merged ones: copy them all. `merged.json` says which small ones were merged, so they are not read, and every line is counted once by its fingerprint anyway; the next tidy moves the small ones aside again.
- **Tidy archive** (Settings › Storage and backup) merges this computer's many small chunks into a few larger ones (recommended weekly; at most once a day; a gentle reminder after 30 days, only when there is enough to merge; never automatic). Only chunks of this computer's own notebook, more than 7 days old, next to each other in number order and from the same calendar week are merged, at most 20,000 records and 4 MB per merged chunk, and only when that saves at least 10 files. A tidy first saves any waiting live lines and runs Check archive health (any problem and it stops, changing nothing), and needs a backup (one over 7 days old, or another computer that last ran an older Keepsake, needs a yes). For each group it writes down what it is about to do in `merged.json`; copies the records byte for byte, in order, into a new chunk under a temporary name; reads it back and compares it with the sources (bytes, count, SHA-256); only then gives it a new number (numbers are never reused); records its checksum and marks the merge done; and finally moves the small chunks, unchanged, into `merged-originals`. No chunk is ever edited or deleted. At every step the archive is complete: until the merge is marked done the small chunks are read, afterwards the merged one, and the next tidy finishes or forgets whatever a crash left half done. A merged chunk sorts where its first small chunk did, so the records come out in the same order and a rebuilt index finds exactly the same; an index that read the small chunks points its lines at the merged one without reading anything twice. Check archive health runs again at the end. Other computers read the merged chunk once and forget the small ones; until `merged.json` reaches them, they read the merged chunk as duplicates. Sync services see the move as deletes plus adds. Update Keepsake on every computer before tidying: older versions still find every chat, but their Check archive health calls the moved files missing.
- **Deleting data** (Settings › Storage and backup › Danger zone: delete data) has three levels: **Reset settings** (the settings file; imported chats stay; where the archive, search index and computer ID are is kept, so Keepsake still finds them, and so are the list of old archive copies and the fact that you were asked about the parcel drop), **Delete search index** (rebuilt from the archive at once) and **Delete everything** (this computer's notebook folder's own files: its chunks, `manifest.json`, `checksums.json`, `merged.json`, `sorting.json` and its copies (the box shows how many sorting decisions go), `profiles.json`, its copies and the `pictures` folder (the box shows how many saves and pictures go), the chunks in `merged-originals` and leftover temporary files; the imported chats this computer added (each import's notebook folder, listed in the box with its date and lines; imports made by another computer stay); the search index; the archive size history; the computer ID; the list of avatars turned on and off and the names you gave them; the copies picked up from other computers' parcels, and the record of parcels; the settings). Each opens a box that says in bold that the original chat logs are never touched, lists every place it would delete from with its file count and size, offers a backup first with the date of the last one, and warns when the archive is in a synced folder that the delete reaches the other computers too. The red button stays locked until `Delete` is typed exactly; Cancel has the focus, and neither Enter nor a double click presses it. Deleting is permanent, not the Recycle Bin. Only files Keepsake made are deleted, each by its known name; a folder is removed only when Keepsake made it and it is then truly empty, and the archive folder itself always stays. Other computers' notebooks, files of the user's own (an old backup folder inside the archive folder, say), the chat log folders, the backup folder, `keepsake.log` and `dateorder.json` (your choices of day or month first) are never touched, and a delete that would reach into a chat log or backup folder is refused. It runs as a job (refused while another runs), cannot be stopped halfway, stops at the first file it cannot delete and says which (the settings file goes last, so pressing it again finishes), and logs counts only. After Delete everything Keepsake starts as on a first launch (new computer ID, default folders unless set with an option) and reads nothing until Check for new chats.
- **Only chat logs are read.** A folder counts as an avatar only if it holds files named the way Firestorm names chat logs (`chat.txt`, `Name.txt`, `Name (group).txt`, `Conference ….txt`, with or without a date). Firestorm's own files are skipped: its viewer debug logs (the `logs` folder), its settings, its conversation list (`conversation.log`) and its other lists. Lines earlier versions archived from such files stay in the archive but are left out of search.
- **Live while open.** Keepsake looks for new lines by itself every 30 seconds while it is open (Settings: every 30 seconds, every minute, every 5 minutes, or off). Each look only opens files that changed, never overlaps a running update, rebuild or move, and pauses after you press Stop until you press Check for new chats. The status pill counts up on its own ("Checked 4 min ago"), with the exact time in the hint behind its small "i". While a check runs the pill only turns a small spinner and nothing on the page moves; press it for the step, files, time left and Stop.
- **Live chat is saved a few minutes at a time.** Writing every 30-second look as its own chunk made about 70 tiny chunk files an hour while chatting. So an automatic update that finds only a few new lines (under 2,000) leaves them unwritten, and the first automatic update that would otherwise let them wait more than 5 minutes writes them all as one chunk. Check for new chats, the update at launch, adding a chat log folder and quitting Keepsake write at once; with updates 5 minutes or more apart nothing waits. An update that waits writes nothing at all (no chunk, no manifest), so if Keepsake is killed the lines are simply read again from Firestorm's logs at the next launch. The hint behind the status pill's small "i" (and Settings › Checking for new chats by itself) says how many new lines are waiting. The archive format, records and fingerprints are unchanged.
- **Picking a folder is one step.** A folder picked in the folder window (Browse…) is used at once, with the same checks as a typed path: a chat log folder is added, the backup folder is set, and a Change… move goes straight to its "Move?" question (the only one that asks, because it copies data). The "Add typed path" and "Use typed path" buttons are only for typed or pasted paths. The backup folder box always shows the current backup folder.
- **No half-written lines.** If a chat file changed in the last 10 seconds, Firestorm may still be writing it, so its unfinished last line and its newest message wait for the next update (a few seconds later). A file that stays unfinished for longer is archived as it is, so nothing is stuck; when the line later grows, the finished line is archived too and search shows only the finished one (same file, same line number and timestamp, and the old bytes are the start of the new). Both stay in the archive. A file whose earlier lines keep being rewritten in place (which a chat log never is) adds no new lines for those changes.
- **Firestorm must save local chat.** Firestorm saves IMs and nearby chat separately ("Save nearby chat transcript"). Settings explains the Firestorm options, and the search page warns when an avatar's IMs are being saved but its nearby chat is not. Date-stamped file names and both file name formats are read.
- **Starting up is cheap.** Keepsake compares each log file's size and time with every computer's manifest and opens only files that changed, so online-only cloud files are not downloaded unless they changed.

## Project layout

```
cmd/keepsake/          the program: options and start-up
internal/parser/       reads Firestorm log files into entries, never dropping a byte
internal/archive/      notebooks: chunks, fingerprints, manifests, computer identity
internal/update/       finds changed log files and archives their new lines
internal/logwalk/      the one way an avatar's folder is searched for chat logs, subfolders included
internal/agentlink/    names in place of Second Life's links to a person
internal/fsretry/      tries a refused write or rename again, and says why it failed
internal/index/        SQLite search index built from the notebooks
internal/query/        the search language: parsing, wildcards, NEAR, highlighting
internal/appcheck/     the check for a new version: the only code that goes online, and only when asked
internal/app/          ties it together and runs updates, rebuilds, folder moves, checks, backups and tidies
internal/settings/     this computer's saved choices (settings.json)
internal/places/       folder sizes, cloud-folder detection and the in-page folder list
internal/pickfolder/   opens the system's own folder window (File Explorer, Finder)
internal/window/       Keepsake's own app window (WebView2 on Windows, WebKit on a Mac), one file per system
internal/windowcheck/   only a test: drives the Mac window offscreen
internal/instance/     one running copy per settings folder; a second launch shows the first
internal/runfrom/      whether Keepsake was started from Downloads or a temporary folder
internal/relocate/     copy, check, then switch: moves a folder without risking it
internal/health/       Check archive health: reads every archive file, changes nothing
internal/backup/       copies the archive to a backup folder and checks every copy
internal/joined/       reads every computer's sorting, notes and trips as one history
internal/parcel/       the parcel drop: drops off this computer's notebook and picks up the others'
internal/tidy/         Tidy archive: merges small chunks into larger ones, never editing or deleting one
internal/reset/        Danger zone: lists and deletes only the files Keepsake made, never logs or backups
internal/debugreport/ the debug report: masks, line shapes, timings and its last line
internal/madeup/       made-up chat logs of one person's very long history, for the speed guard
internal/speedguard/   the speed guard: what people wait for, each with a limit on the work it may take
internal/selftest/     the headless self-test (-selftest): every risky feature end to end on made-up logs
internal/progress/     progress for long jobs: step, counts, percentage, time left
internal/brand/        the brand folder: name, logo and pictures (official, all rights reserved; and neutral placeholders)
internal/server/       the local web server and the search page (web/)
internal/export/       writes an export as Markdown, CSV or a printable page; Initials only
internal/importer/     Import chats: previews a chosen folder, then copies its new lines into the archive
internal/calendar/     works out the Calendar page: rezdays, anniversaries and guesses
internal/travel/       the Travel page: trips from Firestorm's teleport list, and who may have been there
internal/profile/      a friend's page: what the logs say about them
internal/profiles/     your own pictures and notes for friends and trips
internal/sorting/      your own sorting of Friends, Conferences, Groups, System and Nearby, with its history
internal/textnorm/     makes names match across Mac and Windows, and with or without accents
internal/viewers/      finds viewers' chat folders in the usual places (names, counts and dates only)
internal/region/       how this computer writes dates and times
internal/version/      the app's name and version
internal/website/      only a test: checks the website's links, pictures and scripts
site/                  the website
scripts/               fixture and stress-log generators, the measuring tool, the Windows and Mac builds and their resources (winres), the release downloads (package.sh, package-mac.sh), and the WebView2 method list (webview2methods)
testdata/logs/         made-up Firestorm logs used by the tests
testdata/golden/       what v0.4.1 found for many searches (less the conversation-list rows hidden in v0.5.1), so later versions can prove they find the same
```

## Dependencies

Standard library first. Two direct dependencies, each pinned to an exact version in `go.mod` and checked with `go.sum` and `govulncheck`:

| Module | Version | Why |
|---|---|---|
| `modernc.org/sqlite` | v1.60.1 | SQLite with FTS5 full-text search, written in pure Go, so the app builds as one static `.exe` without a C compiler. |
| `golang.org/x/text` | v0.43.0 | Unicode normalisation from the Go project, so names match whether they were stored or typed with or without accents. |

Keepsake's Windows window also carries one file from Microsoft: `WebView2Loader.dll` from Microsoft's official WebView2 SDK package (1.0.4191.47), unchanged and pinned by its SHA-256. It is not a Go module; it finds the WebView2 runtime that Windows keeps updated and starts it. Keepsake checks it against the pinned SHA-256 before every use and loads it only by its full path from Keepsake's own folder. See `internal/window/webview2/README.md` for where it came from and how it was checked, and `THIRD_PARTY_NOTICES.md` for its licence. The window code itself uses only the standard library's `syscall` package.

The SQLite module brings in its own support modules (`modernc.org/libc`, `memory`, `mathutil`, `golang.org/x/sys`, and a few small helpers); see `go.mod`. Dependencies are only added or updated on purpose, one at a time, using releases at least 7 days old (30 days for less widely used modules).

## Privacy

The full privacy notes are in [docs/PRIVACY.md](docs/PRIVACY.md); in short:

- Listens only on `127.0.0.1`, checks the `Host` header, and requires a secret per-run session, so other web pages and other programs cannot read your chats.
- Goes online only to check for a new version of itself, and only when you press **Check for app update** or have turned **Auto check on app launch** on (off by default). A check asks GitHub for the newest release and sends nothing but the app's name and version; GitHub also sees your IP address. Keepsake never downloads or installs anything. All of it is in one small package, `internal/appcheck`, and a test fails if any other code makes a network call. In Keepsake's own window, the web view shows only Keepsake's local page: any other link opens in your default browser, and so do **Visit website** and **Feedback** in Settings, About. Its own extras that could reach the internet (SmartScreen address checks, saving passwords and form entries) are switched off, and its files stay in a `WebView2` folder in this computer's settings folder, never in the archive folder.
- The archive is not encrypted. Do not keep the data folder or a backup folder inside a cloud folder: the sync service can interrupt Keepsake, and your chat copies live in its cloud. Keepsake warns before using one. The drop-off folder of the parcel drop may be in one, because only finished copies go there; your chats are then in that cloud, and Keepsake says so first.

## Licence

GNU General Public License, version 3 or (at your option) any later version (GPL-3.0-or-later), see [LICENSE](LICENSE). You may use, study, change and share Keepsake. If you share a changed version, you must share its full source code under the same licence, so Keepsake and everything built from it stays open source. The licence comes with no warranty. It covers the code only; the name "Keepsake by KaTara Labs", "KaTara Labs", the icon and the artwork are not covered (see [BRANDING.md](BRANDING.md)). Third-party material in the Windows program is listed in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
