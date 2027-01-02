package index

import (
	"context"
	"database/sql"
	"fmt"

	"modernc.org/sqlite"
)

// How much work the database did (v1.2.8), for the speed guard (package
// speedguard): the pages of the index looked at, whether they came from the
// disk or from memory. The same work gives the same number on any computer,
// which a time does not.

// CountWork makes the index keep every connection it opens, so that Work
// can ask each what it did. The program itself never calls it.
func (ix *Index) CountWork() { ix.db.SetMaxIdleConns(1000) }

// Work returns how many pages were looked at since it was last asked.
// Nothing else may be using the index meanwhile.
func (ix *Index) Work() (pages int, err error) {
	ctx, n := context.Background(), ix.db.Stats()
	if lost := n.MaxIdleClosed + n.MaxIdleTimeClosed + n.MaxLifetimeClosed; lost > 0 {
		return 0, fmt.Errorf("%d connections were closed before they were asked: call CountWork right after Open", lost)
	}
	conns := make([]*sql.Conn, 0, n.OpenConnections) // all at once, so none is asked twice
	defer func() {
		for _, c := range conns {
			c.Close()
		}
	}()
	for range n.OpenConnections {
		c, err := ix.db.Conn(ctx)
		if err != nil {
			return 0, err
		}
		conns = append(conns, c)
		if err := c.Raw(func(dc any) error {
			for _, op := range []sqlite.DBStatusOp{sqlite.DBStatusCacheHit, sqlite.DBStatusCacheMiss} {
				k, _, err := dc.(sqlite.DBStatus).Status(op, true)
				if err != nil {
					return err
				}
				pages += k
			}
			return nil
		}); err != nil {
			return 0, err
		}
	}
	return pages, nil
}

// Pages is how many pages the index has.
func (ix *Index) Pages() (n int, err error) {
	err = ix.db.QueryRow(`PRAGMA page_count`).Scan(&n)
	return n, err
}
