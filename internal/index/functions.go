package index

import (
	"database/sql/driver"
	"fmt"
	"sync"

	// Pure-Go SQLite: no C compiler is needed, so one static .exe
	// cross-compiles from a Mac. Importing it also registers the "sqlite"
	// database/sql driver.
	"modernc.org/sqlite"

	"keepsake/internal/query"
)

// SQL functions the query language needs that SQLite does not have:
//
//	kc_regexp(pattern, text)        1 when text matches the pattern: a Go regexp or a phrase (see query.Compile)
//	kc_near(text, a, b, within)     1 when patterns a and b are within that many words
//	kc_word(word, text)             1 when text names the folded word as a whole word (see HasWord)
//	kc_plain(name)                  a name as it is typed plainly (see plainForms)
//	kc_account(name)                whose account a line's name shows (see speakerAccount)
//	kc_longname(text)               the name a line of an older index starts with, or "" (see longName)
//
// They are registered once for every connection the driver opens.
func init() {
	must(sqlite.RegisterDeterministicScalarFunction("kc_regexp", 2, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		re, err := compiled(asString(args[0]))
		if err != nil {
			return nil, err
		}
		return boolInt(re.MatchString(asString(args[1]))), nil
	}))
	must(sqlite.RegisterDeterministicScalarFunction("kc_near", 4, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		a, err := compiled(asString(args[1]))
		if err != nil {
			return nil, err
		}
		b, err := compiled(asString(args[2]))
		if err != nil {
			return nil, err
		}
		within, _ := args[3].(int64)
		return boolInt(query.NearMatch(asString(args[0]), a, b, int(within))), nil
	}))
	must(sqlite.RegisterDeterministicScalarFunction("kc_word", 2, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		return boolInt(HasWord(asString(args[1]), asString(args[0]))), nil
	}))
	must(sqlite.RegisterDeterministicScalarFunction("kc_plain", 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		return plainForms(asString(args[0])), nil
	}))
	must(sqlite.RegisterDeterministicScalarFunction("kc_account", 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		return speakerAccount(asString(args[0])), nil
	}))
	must(sqlite.RegisterDeterministicScalarFunction("kc_longname", 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		return longName(asString(args[0])), nil
	}))
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}

// A search calls the functions once per candidate line with the same
// pattern, so compiled patterns are cached. The cache is small and reset
// when full; patterns come from what one person types.
var (
	reMu    sync.Mutex
	reCache = map[string]query.Matcher{}
)

func compiled(p string) (query.Matcher, error) {
	reMu.Lock()
	defer reMu.Unlock()
	if re, ok := reCache[p]; ok {
		return re, nil
	}
	re, err := query.Compile(p)
	if err != nil {
		return nil, fmt.Errorf("bad regular expression: %w", err)
	}
	if len(reCache) > 256 {
		reCache = map[string]query.Matcher{}
	}
	reCache[p] = re
	return re, nil
}

func asString(v driver.Value) string {
	switch s := v.(type) {
	case string:
		return s
	case []byte:
		return string(s)
	}
	return ""
}

func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}
