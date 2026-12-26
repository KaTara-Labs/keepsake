package parser

import (
	"path/filepath"
	"regexp"
	"strings"

	"keepsake/internal/textnorm"
)

// ChatType says what kind of conversation a log file holds.
type ChatType string

// The chat types Firestorm writes. They are stored in the archive, so the
// string values must never change.
const (
	TypeIM            ChatType = "im"            // one-to-one instant messages
	TypeGroup         ChatType = "group"         // group chat, "Name (group).txt"
	TypeConference    ChatType = "conference"    // ad-hoc conference, "Conference <id>.txt"
	TypeNearby        ChatType = "nearby"        // local chat, "chat.txt"
	TypeConversations ChatType = "conversations" // Firestorm's conversation.log index
)

// FileInfo is what a log file's name tells us before we read it.
type FileInfo struct {
	Chat     string   // display name of the chat, accents composed
	Type     ChatType // kind of conversation
	DateHint string   // "YYYY-MM-DD" or "YYYY-MM" from the file name, or ""
	Copy     string   // the sync-copy marker that was removed, "" for the main file
}

// notChatFiles are files Firestorm keeps next to the chat logs in an avatar
// folder that are not chats: its own bookkeeping, written as text. Keys are
// lower case. conversation.log is the list behind Firestorm's Conversations
// window; Firestorm rewrites it in place whenever a conversation changes, so
// reading it as a chat would file a new "line" every time.
var notChatFiles = map[string]bool{
	"conversation.log":     true,
	"teleport_history.txt": true,
	"typed_locations.txt":  true,
	"search_history.txt":   true,
}

// notAvatarFolders are folders in Firestorm's home folder that are never an
// avatar's chat folder. Keys are lower case. "logs" holds the viewer's own
// debug logs, which it rewrites on every run. Detection goes by chat file
// names first (see IsChatLog); this list is a second line of defence.
var notAvatarFolders = map[string]bool{
	"logs":            true,
	"user_settings":   true,
	"browser_profile": true,
	"dictionaries":    true,
	"cache":           true,
}

// IsChatLog reports whether a file name is one Firestorm gives a chat log:
// "chat.txt" for nearby chat, "Name.txt" for an IM, "Name (group).txt",
// "Conference ....txt", each perhaps with a date or a sync-copy marker. All
// of them end in ".txt". Anything else in the folder (settings, caches,
// Firestorm's own lists, viewer logs ending in ".log") is not read.
func IsChatLog(name string) bool {
	if strings.HasPrefix(name, ".") || !strings.EqualFold(filepath.Ext(name), ".txt") {
		return false
	}
	return !notChatFiles[strings.ToLower(name)]
}

// IsViewerList reports whether a file is one of a viewer's own lists
// kept beside the chat logs (conversation.log, teleport_history.txt and
// the like), which are never read as chats.
func IsViewerList(name string) bool { return notChatFiles[strings.ToLower(name)] }

// IsAvatarFolderName reports whether a folder could be an avatar's chat
// folder by its name. Firestorm's own folders, and hidden ones, are not.
func IsAvatarFolderName(name string) bool {
	return !strings.HasPrefix(name, ".") && !notAvatarFolders[strings.ToLower(name)]
}

// accountKey is a folder named with an avatar's key, as Aurora names its
// account folders.
var accountKey = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// IsAccountKey says whether a folder name is an avatar's key, as Aurora
// names an account's folder (v0.22.1; package viewers since v0.21.2).
func IsAccountKey(name string) bool { return accountKey.MatchString(name) }

// Archived reports whether lines read from this avatar folder and file
// belong in search. Earlier versions also archived Firestorm's viewer logs
// and bookkeeping files; those lines stay in the archive (nothing archived
// is ever deleted) but are left out of the search index.
func Archived(avatar, file string) bool {
	return IsAvatarFolderName(avatar) && IsChatLog(file)
}

// LooksLikeChat reports whether a file's contents could be a chat log. It is
// a check on the content after the name has passed IsChatLog: Firestorm
// writes some of its own lists as .txt files in XML or LLSD notation, which
// start with "<" or "{". A chat log starts with a timestamp, or with a name
// when timestamps are switched off, never with either of those.
func LooksLikeChat(data []byte) bool {
	s := strings.TrimLeft(strings.TrimPrefix(string(data[:min(len(data), 512)]), "\uFEFF"), " \t\r\n")
	return s == "" || (s[0] != '<' && s[0] != '{')
}

// Sync services leave extra copies of a file when two computers edit it.
// We strip their markers so a copy is filed under the same chat as the
// original and its lines collapse with the original's by fingerprint.
var (
	// Dropbox: "Name (Computer's conflicted copy 2026-11-12).txt"
	dropboxCopy = regexp.MustCompile(`(?i)\s*\([^()]*conflicted copy[^()]*\)$`)
	// Syncthing: "Name.sync-conflict-20261112-101010-ABCDEFG.txt"
	syncthingCopy = regexp.MustCompile(`(?i)\.sync-conflict-\d{8}-\d{6}(-[A-Z0-9]+)?$`)
	// OneDrive per-device copy: "Name-DESKTOP-7Q2K9LM.txt". Windows'
	// default computer names start DESKTOP- or LAPTOP-, so this is safe
	// without seeing the original.
	oneDriveCopy = regexp.MustCompile(`-(?:DESKTOP|LAPTOP)-[A-Z0-9]{4,}$`)
	// Other per-device or numbered copies ("Name-STUDIO.txt", "Name 2.txt")
	// look too much like real names, so they only count as copies when the
	// original file sits next to them.
	deviceSuffix = regexp.MustCompile(`-[A-Z][A-Z0-9]{2,14}$`)
	numberSuffix = regexp.MustCompile(` \(?\d{1,2}\)?$`)

	dateSuffix  = regexp.MustCompile(`-(\d{4})-(\d{2})(?:-(\d{2}))?$`)
	groupSuffix = regexp.MustCompile(`(?i)\s*\(group\)$`)
)

// ClassifyFile reads a log file name. siblings holds the textnorm.Key of
// every file name in the same folder; it is used to recognise ambiguous copy
// markers and may be nil.
func ClassifyFile(name string, siblings map[string]bool) FileInfo {
	ext := filepath.Ext(name)
	stem := textnorm.Compose(strings.TrimSuffix(name, ext))
	var info FileInfo

	if strings.EqualFold(name, "conversation.log") {
		return FileInfo{Chat: "Conversation list", Type: TypeConversations}
	}

	stem, info.Copy = stripCopyMarker(stem, ext, siblings)

	if m := dateSuffix.FindStringSubmatch(stem); m != nil {
		info.DateHint = m[1] + "-" + m[2]
		if m[3] != "" {
			info.DateHint += "-" + m[3]
		}
		stem = strings.TrimSuffix(stem, m[0])
	}

	switch {
	case strings.EqualFold(stem, "chat"):
		info.Chat, info.Type = "Nearby chat", TypeNearby
	case groupSuffix.MatchString(stem):
		info.Chat, info.Type = groupSuffix.ReplaceAllString(stem, ""), TypeGroup
	case strings.HasPrefix(strings.ToLower(stem), "conference "):
		info.Chat, info.Type = stem, TypeConference
	default:
		info.Chat, info.Type = stem, TypeIM
	}
	info.Chat = strings.TrimSpace(info.Chat)
	return info
}

// stripCopyMarker removes one sync-copy marker from stem and returns the
// cleaned stem and the marker that was removed.
func stripCopyMarker(stem, ext string, siblings map[string]bool) (string, string) {
	for _, re := range []*regexp.Regexp{dropboxCopy, syncthingCopy, oneDriveCopy} {
		if m := re.FindString(stem); m != "" {
			return strings.TrimSuffix(stem, m), strings.TrimSpace(m)
		}
	}
	for _, re := range []*regexp.Regexp{deviceSuffix, numberSuffix} {
		m := re.FindString(stem)
		if m == "" {
			continue
		}
		base := strings.TrimSuffix(stem, m)
		if siblings[textnorm.Key(base+ext)] {
			return base, strings.TrimSpace(m)
		}
	}
	return stem, ""
}
