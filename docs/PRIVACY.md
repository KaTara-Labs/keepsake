# Your privacy in Keepsake

Keepsake keeps and searches your Second Life chat logs **on your own computer**. This page says exactly what it does and never does with them. The same points, shorter, are on the **About** tab in Settings.

## What Keepsake never does

- **Never sends your chats anywhere.** No crash reports, no analytics, no telemetry, no AI service.
- **Never goes online without your say-so.** The one time it does is the check for a new version, below.
- **No account, no login.** There is nothing to sign up for.
- **Never changes your chat logs.** Firestorm's log files are only ever read. Keepsake never writes to, moves, renames or deletes them.
- **Never deletes archived chats by itself.** If a log file is deleted, moved or shortened, everything already copied stays in the archive. Only you can delete Keepsake's data, in Settings › Storage and backup, under **Danger zone: delete data**, after typing `Delete`; even then your chat logs and backups are never touched.

## When Keepsake goes online

Keepsake only goes online to check for a new version of the app, and only with your say-so. Press "Check for app update" to check once, or turn on "Auto check on app launch" to give Keepsake permission to check each time it starts. It is off until you turn it on, and you can turn it off again at any time. Your chats are never sent anywhere.

A check is one question to GitHub, where Keepsake is published: what is the newest released version?

- **What is sent:** only that question, over a secure connection (HTTPS). It names the app and its version (for example “Keepsake/1.0.0”) and nothing else: nothing about you, your computer or your chats.
- **What GitHub sees:** your IP address (your internet connection's address, which every website you visit sees) and the app's version. GitHub's own privacy statement covers what it does with them.
- **What comes back:** the newest version's number and the notes of what changed, shown as plain text in Settings › About › App updates. Keepsake never downloads or installs a new version. **Open the release page** opens GitHub's page in your own browser.
- **When:** each time you press **Check for app update**, and once each time Keepsake starts if you turned **Auto check on app launch** on. With the switch off and the button not pressed, Keepsake makes no network request at all. Reset settings and Delete everything turn the switch off.
- **Pages that open in your browser.** **Open the release page**, and **Visit website** and **Feedback** in Settings › About, each only ask your own browser to open one fixed page. Keepsake itself sends nothing to them. Feedback is posted on GitHub and is public, so never paste chat lines, names or pictures of your chats there.
- `keepsake.log` records only how a check ended, such as “uptodate” or “offline”.

## What stays where

| What | Where | Synced? |
|---|---|---|
| The archive: a compressed copy of every chat line | `Documents\Keepsake` by default, or `Keepsake` in your user folder if your Documents folder is in a cloud folder; you can move it in Settings | Only if you put it in a cloud folder, which Keepsake warns against |
| The search index, computer ID, settings, `keepsake.log` and the window's web view data | This computer's own app folder: `%LOCALAPPDATA%\Keepsake` on Windows | Never |

- **The archive is not encrypted.** Do not keep it in OneDrive, Dropbox, iCloud or Google Drive: the sync service can interrupt Keepsake, and your chat copies are stored in its cloud too. Settings › Storage and backup shows where each folder is and warns about cloud folders.
- **Your sorting stays with your archive.** Rows you move, hide, merge or name in the Friends, Conferences, Groups, System and Nearby tabs, the computer names you add, your answers to “Same chat?”, and names you split off a row, and the names you type under **Who is this?**, are saved in `sorting.json` in your archive folder (and in your backups), never sent anywhere. The suggestions themselves are worked out on your computer from the row names and dates, and are not saved. `sorting.json` holds names, as they appear in your logs or as you typed them, and no chat text.
- **Names in place of links are worked out here.** Where a log holds only Second Life's link to a person, Keepsake shows the name it finds in the teleport offers in your own IMs. Nothing is looked up online.
- **Your pictures and notes stay with your archive.** A friend's picture and the notes you type on their profile page (rezday, how you met, notes, tags) are saved in `profiles.json` and the `pictures` folder in your archive folder (and in your backups), never sent anywhere. Keepsake keeps only a small square copy of a picture you choose (at most 256 by 256); the file you picked is read once and never changed, moved or kept. `keepsake.log` records only counts and times for them, never the notes themselves.
- **Your trips stay with your archive.** The Travel page reads Firestorm's own `teleport_history.txt` and never writes to Firestorm's folder. The trips it has seen, and the names, notes, tags, people and pictures you add to them, are saved in `travel.json` and the `pictures` folder in your archive folder (and in your backups), never sent anywhere. Copy link copies a map address as text; Keepsake never opens it or fetches anything. `keepsake.log` records only counts and times for trips, never places, avatar names, positions or your notes.
- **Which avatars are read stays on this computer.** Settings › Chats › Your avatars keeps your on/off choices in `avatars.json` beside the settings on this computer only: the avatars' folder names and when you switched them, never in your archive and never sent anywhere. Turning an avatar off stops reading it and hides it; it deletes nothing. `keepsake.log` records only how many avatars are on, off and new, never their names.
- **“Maybe with” guesses stay on your computer.** Travel's “guessing using logs” suggestions are worked out from teleport offers and nearby chat already in your local search index, and kept only in memory: never written to your archive and never sent anywhere. The people's names come from your own IM files' names; the number in an offer's link is never looked up, and the message that comes with an offer is never kept or shown. Only your own choices (Add, Remove) are saved, in `travel.json`. `keepsake.log` records only how many offer lines and guesses there were.
- **Imports read only the folder you choose.** Chats from other computers are not read unless you import them. Import chats… (Settings › Chats) reads only the folder you pick, first just to count, and copies its new lines into your archive only when you press Add the new lines. That folder is only ever read: nothing in it is written to, moved, renamed or deleted. Imported chats are kept in a folder of their own in your archive (and in your backups), never sent anywhere; Delete everything deletes the ones this computer imported. `keepsake.log` records only counts and times for a preview or an import, never chat text, avatar names or the folder's path.
- **Find my chat logs myself reads only the folder you choose, and names you give your avatars stay here.** Find my chat logs myself (in the setup guide and in Settings › Chats) reads the folder you pick to show what it holds; nothing is added until you confirm, and nothing in the folder is ever written, moved or renamed. Aurora names each account's folder with the avatar's key; the page never shows the whole key, only its last four characters or a name you give the account. That name, like one you give any other avatar of yours, is kept in `avatar-labels.json` beside the settings on this computer only, never in the archive and never sent anywhere; Delete everything removes it. `keepsake.log` gets counts only, never a key, a name or a path.
- **Your day or month first choices stay on this computer.** Which way round a folder's dates are written, if you chose it, is kept in `dateorder.json` beside the settings, with that folder's path. Delete everything leaves this small file and `keepsake.log`; both go when you delete the settings folder.
- **Where Keepsake runs from is only compared, never opened.** At the start on Windows, Keepsake compares the folder its own program is in with the locations of your Downloads folder and the temporary folder, to show a box with advice. It asks Windows only where they are, never what is in them, and moves nothing. `keepsake.log` says only “downloads” or “temp”, never a path.
- **Backups go only where you choose.** A backup is a plain, unencrypted copy of the archive in the folder you pick in Settings. Do not back up straight into a cloud folder: that can stop a backup partway, and your chat copies are stored in that service's cloud too. Keepsake warns before using one. If you want a copy in the cloud, copy the finished backup there yourself.
- **Exports go only where you save them.** Export writes part of a chat as a file only when you press Save… and choose where in your own Save dialog (the page sees only the file's name, never its folder, and nothing about it is logged). Keepsake writes no copy of it anywhere, keeps none and sends it nowhere; the file holds the chats you picked, so look after it as you would the chats themselves. Initials only replaces names with initials, but a first name or nickname typed in a message stays.
- **The list of new chats found stays on this computer.** The status pill and Settings show the last 5 checks that found new chats. They are kept in `new-chats.json` beside the settings, never in the archive: only the time, how many lines and how many chats, never a name. Delete everything removes it.
- **`keepsake.log` holds no chats.** It records start-up steps, folder moves and errors, and for archive checks, backups, tidies, imports and deletes only counts and times, never chat text or file names.

## How the page is protected

Keepsake shows its pages with a small web server that only this computer can reach:

- It listens only on `127.0.0.1` (this computer) and checks that requests are addressed to it.
- Every run has a new secret key; without it, other web pages and other programs on the computer cannot read your chats.
- In Keepsake's own window (Windows), only Keepsake's page is shown: any link to a website opens in your usual browser. The web view's own internet features (SmartScreen address checks, saved passwords and form entries) are switched off, and its files stay in the app folder above, never in the archive folder.

## Reports and test data

When Keepsake's developers measure speed or size, the tools print counts and timings only, never chat text, names or folder paths. Tests and samples in the source code use made-up chats only.
