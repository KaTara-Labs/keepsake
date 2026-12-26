package index

import "context"

// Results is a whole search: every hit and the counts, as the golden file
// and the table tests compare them.
type Results struct {
	Total, Chats int
	Lines        []Line
}

// searchAll runs a search the way the page does (a page, then the count),
// but asks for every hit at once.
func searchAll(ix *Index, q string, f Filters) (Results, error) {
	ctx := context.Background()
	page, _, err := ix.Search(ctx, q, f, 0, 1<<30)
	if err != nil {
		return Results{}, err
	}
	c, err := ix.Count(ctx, q, f)
	return Results{Total: c.Total, Chats: c.Chats, Lines: page.Lines}, err
}

func rawFile(ix *Index, data, avatar, file string) (string, error) {
	return ix.RawFile(data, avatar, file)
}
