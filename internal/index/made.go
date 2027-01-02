package index

import (
	"database/sql"
	"errors"
	"math"
	"os"
	"strconv"
	"strings"

	"keepsake/internal/parser"
)

// Who made this index (v1.2.10). An index keeps two numbers: its schema, for
// the tables, and the version of the reader that filled it
// (parser.ReaderVersion). Open never deletes or changes an index because of
// them: the app looks first (see LookAt) and asks the user.

// oldestSchema is the oldest schema whose tables today's searches can use.
// Schema 7 has the same tables as 8; only its lines were read by an older
// reader.
const oldestSchema = 7

// Reader is this version's reader.
const Reader = parser.ReaderVersion

var (
	// ErrOlder means the index was made by a version so old that its tables
	// cannot be used. It has to be built again.
	ErrOlder = errors.New("the search index was made by an older version of Keepsake and has to be built again")
	// ErrNewer means a newer version made the index. Nothing in it is
	// changed.
	ErrNewer = errors.New("the search index was made by a newer version of Keepsake")
)

// Age is how an index compares with this version of Keepsake.
type Age int

const (
	AgeMissing Age = iota // there is no index, or one that was never finished being made
	AgeCurrent            // made by this version's reader
	AgeOlder              // made by an older reader, or it has no number
	AgeNewer              // made by a newer reader, or with newer tables
)

// Made says who made an index.
type Made struct {
	Age    Age
	Reader int   // the reader's version; 1 for an index without a number
	Usable bool  // this version can search it and add to it
	Lines  int64 // about how many lines it holds
}

// LookAt says who made the index at path. It changes nothing.
func LookAt(path string) (Made, error) {
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return Made{}, nil
	} else if err != nil {
		return Made{}, err
	}
	live := false
	if fi, err := os.Stat(path + "-wal"); err == nil && fi.Size() > 0 {
		live = true // not closed properly: the newest lines are in there
	}
	db, err := openToRead(path, live)
	if err != nil {
		return Made{}, err
	}
	defer db.Close()
	return madeBy(db)
}

// madeBy reads both numbers.
func madeBy(db querier) (Made, error) {
	schema, err := metaNumber(db, "schema")
	if err != nil || schema == 0 {
		return Made{}, err
	}
	m := Made{Age: AgeCurrent, Reader: 1, Usable: schema >= oldestSchema}
	if n, err := metaNumber(db, "reader"); err != nil {
		return Made{}, err
	} else if n > 0 {
		m.Reader = n
	}
	now, _ := strconv.Atoi(schemaVersion)
	switch {
	case schema > now || m.Reader > parser.ReaderVersion:
		m.Age, m.Usable = AgeNewer, false
	case schema < now || m.Reader < parser.ReaderVersion:
		m.Age = AgeOlder
	}
	// Line ids only go up and few lines are ever taken out, so this is close
	// and needs no counting.
	rows, err := db.Query(`SELECT COALESCE(MAX(id), 0) FROM lines`)
	if err == nil {
		if rows.Next() {
			rows.Scan(&m.Lines)
		}
		rows.Close()
	}
	return m, nil
}

// metaNumber is a number in the index's meta table; 0 when there is none.
func metaNumber(db querier, key string) (int, error) {
	rows, err := db.Query(`SELECT value FROM meta WHERE key = ?`, key)
	if err != nil {
		if strings.Contains(err.Error(), "no such table") {
			return 0, nil // Keepsake was stopped while it made the file
		}
		return 0, err
	}
	defer rows.Close()
	if !rows.Next() {
		return 0, rows.Err()
	}
	var v string
	if err := rows.Scan(&v); err != nil {
		return 0, err
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return math.MaxInt, nil // no version so far writes that: a newer one
	}
	return n, nil
}

// Made says who made this index.
func (ix *Index) Made() (Made, error) { return madeBy(ix.db) }

// stamp notes in a new index which version makes it.
func stamp(db *sql.DB) error {
	_, err := db.Exec(`INSERT INTO meta VALUES('schema', ?), ('reader', ?)`, schemaVersion, strconv.Itoa(Reader))
	return err
}

// Full reports whether err is SQLite's word for a full drive.
func Full(err error) bool {
	return err != nil && strings.Contains(err.Error(), "database or disk is full")
}
