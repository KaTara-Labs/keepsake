package app

import (
	"log"
	"strings"
	"time"

	"keepsake/internal/agentlink"
	"keepsake/internal/index"
	"keepsake/internal/query"
	"keepsake/internal/sorting"
)

// "Who is this?" (v0.99.14): a line of relayed chat, or of an object, may
// hold only a number where the viewer showed a person's name (see
// index/agents.go). The user can say who it is once. That is a decision
// like any other: an entry in sorting.json with Undo and Redo, so it is
// kept when the search index is rebuilt and travels with the archive.

var (
	errAgentID   = &query.Error{Msg: "That person is not in these lines any more. Search again and try once more."}
	errAgentName = &query.Error{Msg: "Type a name."}
)

func (a *App) nameAgent(store *sorting.Store, d Decision, now time.Time) ([]sorting.Entry, error) {
	id := agentlink.ID(d.Key)
	if id == "" {
		return nil, errAgentID
	}
	name := strings.Join(strings.Fields(d.To), " ")
	if name == "" {
		return nil, errAgentName
	}
	if len([]rune(name)) > maxName {
		return nil, errLongName
	}
	return addNick(store, now, []sorting.Entry{{Kind: sorting.KindAgentName, Key: id, Name: name, To: name}})
}

// tellAgents gives the index the user's answers, before a Sync. If they
// cannot be read, the names shown stay as they are.
func (a *App) tellAgents(ix *index.Index) {
	entries, _, err := a.sortingStore().Entries()
	if err != nil {
		log.Printf("names: your answers could not be read, so the names shown stay as they are")
		return
	}
	ix.SetAgentNames(sorting.Derive(entries).Agents)
}

// nameAgents shows a new answer, or an undone one, at once. While a check
// for new chats runs, the lines follow when it ends.
func (a *App) nameAgents() {
	ix := a.Index()
	a.tellAgents(ix)
	start := time.Now()
	if done, err := ix.NameAgents(); err != nil {
		log.Printf("names: the search index could not be changed; it is tried again with the next check")
	} else if done {
		log.Printf("names: lines brought up to date, %d ms", time.Since(start).Milliseconds())
	}
}
