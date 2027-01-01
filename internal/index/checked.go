package index

import (
	"database/sql"
	"errors"
)

// How far each log file is known to be archived already (v1.2.7), so a
// check for new chats need not look up every line of a long log again
// because a few were added to it. The update writes it (see its checked.go)
// once it has found every one of a file's first lines here.
//
// A line found here stays found: lines and sources are never removed from
// an index, other than a line that a longer version of itself replaced,
// which HasLine still answers yes for. Rebuild and a new schema version
// throw the whole index away, and this with it.
const checkedSchema = `
CREATE TABLE IF NOT EXISTS checked(
  log TEXT PRIMARY KEY, entries INTEGER NOT NULL, sum BLOB NOT NULL
) WITHOUT ROWID;
`

// Checked returns how many entries of a log file were found here, from its
// start, and the checksum of them; 0 when it was never noted. log is
// archive.ReadKey of the file.
func (ix *Index) Checked(log string) (entries int, sum []byte, err error) {
	err = ix.db.QueryRow(`SELECT entries, sum FROM checked WHERE log = ?`, log).Scan(&entries, &sum)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil, nil
	}
	return entries, sum, err
}

// SetChecked notes that the first entries of a log file were all found here,
// each with its place in that file.
func (ix *Index) SetChecked(log string, entries int, sum []byte) error {
	ix.agents.write.Lock() // like every write, so none gets in another's way
	defer ix.agents.write.Unlock()
	_, err := ix.db.Exec(`INSERT OR REPLACE INTO checked VALUES (?, ?, ?)`, log, entries, sum)
	return err
}

// PlacesIn returns, for a log file from line number from on, the line numbers
// and fingerprints for which HasLine and HasSource both say yes: the answer
// for a long file in one go. Nearly every line number has one fingerprint.
func (ix *Index) PlacesIn(avatar, file string, from int) (map[int][]string, error) {
	rows, err := ix.db.Query(`SELECT s.fp, s.line FROM sources s WHERE s.canon = (`+canonOf+`) AND s.line >= ?
		AND (EXISTS (SELECT 1 FROM lines l WHERE l.fp = s.fp) OR EXISTS (SELECT 1 FROM superseded o WHERE o.fp = s.fp))`,
		key(avatar), key(file), from)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int][]string{}
	for rows.Next() {
		var fp []byte
		var line int
		if err := rows.Scan(&fp, &line); err != nil {
			return nil, err
		}
		out[line] = append(out[line], fpText(fp))
	}
	return out, rows.Err()
}
