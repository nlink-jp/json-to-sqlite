package main

import (
	"database/sql"
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// load runs the tool's steps for one input, as main does.
func load(t *testing.T, db *sql.DB, table, input string) error {
	t.Helper()
	data, err := decodeJSON(strings.NewReader(input))
	if err != nil {
		return err
	}
	columns, types, err := setupTable(db, table, data)
	if err != nil {
		return err
	}
	return insertData(db, table, columns, types, data)
}

func newDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := openDatabase(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func mustLoad(t *testing.T, db *sql.DB, table, input string) {
	t.Helper()
	if err := load(t, db, table, input); err != nil {
		t.Fatalf("load %s: %v", input, err)
	}
}

// expect compares a query's single row, each column as text ("NULL" when null).
func expect(t *testing.T, db *sql.DB, query string, want ...string) {
	t.Helper()
	cells := make([]sql.NullString, len(want))
	into := make([]interface{}, len(want))
	for i := range cells {
		into[i] = &cells[i]
	}
	if err := db.QueryRow(query).Scan(into...); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	got := make([]string, len(cells))
	for i, c := range cells {
		got[i] = c.String
		if !c.Valid {
			got[i] = "NULL"
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s: got %q, want %q", query, got, want)
	}
}

func TestDecodeJSON(t *testing.T) {
	for input, want := range map[string]int{
		`[{"a":1},{"a":2}]`: 2, `{"a":1}`: 1, `[]`: 0, " [{\"a\":1}]\n": 1,
	} {
		data, err := decodeJSON(strings.NewReader(input))
		if err != nil || len(data) != want {
			t.Errorf("%s: %d objects, err %v; want %d", input, len(data), err, want)
		}
	}
	for _, input := range []string{``, `[1]`, `"a"`, `[{"a":1}] junk`, `[{"a":1}][]`, `{"a":1}{"a":2}`, `[{"a":1}`} {
		if _, err := decodeJSON(strings.NewReader(input)); err == nil {
			t.Errorf("%s: accepted", input)
		}
	}
}

func TestTypesAndValues(t *testing.T) {
	db := newDB(t)
	mustLoad(t, db, "t", `[{"s":"x","n":1.5,"b":true,"o":{"k":[1,"v"]},"l":[1,2],"z":null}]`)
	expect(t, db, `SELECT typeof(s),s,typeof(n),n,typeof(b),b,o,l FROM t`,
		"text", "x", "real", "1.5", "integer", "1", `{"k":[1,"v"]}`, "[1,2]")
}

func TestConflictingTypesBecomeText(t *testing.T) {
	db := newDB(t)
	mustLoad(t, db, "t", `[{"a":1.5},{"a":"x"}]`)
	expect(t, db, `SELECT group_concat(typeof(a)||':'||a) FROM t`, "text:1.5,text:x")
}

func TestMissingAndNullFieldsAreNull(t *testing.T) {
	db := newDB(t)
	mustLoad(t, db, "t", `[{"a":"x","b":null},{"b":"y"}]`)
	expect(t, db, `SELECT a,b FROM t WHERE a IS NOT NULL`, "x", "NULL")
	expect(t, db, `SELECT a,b FROM t WHERE a IS NULL`, "NULL", "y")
}

func TestNewFieldsAddColumns(t *testing.T) {
	db := newDB(t)
	mustLoad(t, db, "t", `[{"a":"1"}]`)
	mustLoad(t, db, "t", `[{"a":"2","b":"new"}]`)
	expect(t, db, `SELECT a,b FROM t WHERE a='1'`, "1", "NULL")
	expect(t, db, `SELECT a,b FROM t WHERE a='2'`, "2", "new")
}

func TestQuotedIdentifiers(t *testing.T) {
	db := newDB(t)
	mustLoad(t, db, `my "table"; --`, `[{"a \"q\" %s, b":"v"}]`)
	mustLoad(t, db, `my "table"; --`, `[{"a \"q\" %s, b":"w","select":"x"}]`)
	expect(t, db, `SELECT count(*), max("select") FROM "my ""table""; --"`, "2", "x")
}

// An existing table used to make this a panic, a new one an SQL syntax error.
func TestNoFieldWithAValueIsRefused(t *testing.T) {
	for _, input := range []string{`[{"a":null}]`, `[{}]`, `[null]`, `{}`} {
		db := newDB(t)
		for _, when := range []string{"new table", "existing table"} {
			err := load(t, db, "t", input)
			if err == nil || !strings.Contains(err.Error(), "no field has a value") {
				t.Errorf("%s, %s: err = %v", input, when, err)
			}
			mustLoad(t, db, "t", `[{"a":"x"}]`)
		}
	}
}

func TestNamesThatDifferOnlyInCase(t *testing.T) {
	db := newDB(t)
	mustLoad(t, db, "Users", `[{"ID":"1"}]`)
	mustLoad(t, db, "users", `[{"id":"2"}]`)
	expect(t, db, `SELECT group_concat(ID) FROM Users`, "1,2")
}

func TestFieldsForOneColumnAreRefused(t *testing.T) {
	db := newDB(t)
	mustLoad(t, db, "existing", `[{"ID":"1"}]`)
	for _, table := range []string{"existing", "new"} {
		err := load(t, db, table, `[{"id":"3","ID":"4"}]`)
		if err == nil || !strings.Contains(err.Error(), "differ only in case") {
			t.Errorf("%s: err = %v", table, err)
		}
	}
	// SQLite folds ASCII letters only, so these are two columns.
	mustLoad(t, db, "accents", `[{"é":"a","É":"b"}]`)
	expect(t, db, `SELECT "é","É" FROM accents`, "a", "b")
}

func TestNestedNumbersKeepTheirDigits(t *testing.T) {
	db := newDB(t)
	mustLoad(t, db, "t", `[{"o":{"id":9007199254740993,"p":1.10}}]`)
	expect(t, db, `SELECT o FROM t`, `{"id":9007199254740993,"p":1.10}`)
}

func TestFailedInsertLeavesNoRows(t *testing.T) {
	db := newDB(t)
	if err := load(t, db, "t", `[{"a":1},{"a":1e999}]`); err == nil {
		t.Fatal("a number out of range was accepted")
	}
	mustLoad(t, db, "t", `[{"a":2}]`)
	expect(t, db, `SELECT count(*) FROM t`, "1")
}

func TestIntegersKeepTheirValue(t *testing.T) {
	for name, c := range map[string]struct{ input, want string }{
		"REAL holds it":          {`[{"a":9007199254740992}]`, "real:9007199254740992.0"},
		"above 2^53":             {`[{"a":9007199254740993},{"a":1}]`, "integer:9007199254740993,integer:1"},
		"after a small one":      {`[{"a":1},{"a":-9007199254740993}]`, "integer:1,integer:-9007199254740993"},
		"with a fraction":        {`[{"a":1.5},{"a":9007199254740993}]`, "real:1.5,integer:9007199254740993"},
		"largest 64-bit":         {`[{"a":9223372036854775807}]`, "integer:9223372036854775807"},
		"beyond 64 bits":         {`[{"a":9223372036854775809},{"a":1}]`, "text:9223372036854775809,text:1"},
		"above 2^53, exact":      {`[{"a":576460752303423488}]`, "real:576460752303423488.0"},
		"beside a string":        {`[{"a":9007199254740993},{"a":"x"},{"a":1}]`, "text:9007199254740993,text:x,text:1"},
		"beside a boolean":       {`[{"a":9007199254740993},{"a":true}]`, "text:9007199254740993,text:1"},
		"small beside a boolean": {`[{"a":2},{"a":true}]`, "text:2,text:1"},
		"written with exponent":  {`[{"a":1e3}]`, "real:1000.0"},
	} {
		t.Run(name, func(t *testing.T) {
			db := newDB(t)
			mustLoad(t, db, "t", c.input)
			expect(t, db, `SELECT group_concat(typeof(a)||':'||CASE typeof(a) WHEN 'real' THEN printf('%!.20g',a) ELSE a END) FROM t`, c.want)
		})
	}
}

// A table made earlier keeps its column types. One that would round the number
// refuses it, and nothing of the input is stored.
func TestExistingColumnTypes(t *testing.T) {
	for declared, want := range map[string]string{
		"REAL": "", "DOUBLE": "", "INTEGER": "integer:9007199254740993", "BIGINT": "integer:9007199254740993",
		"NUMERIC": "integer:9007199254740993", "": "integer:9007199254740993",
		"TEXT": "text:9007199254740993", "VARCHAR(20)": "text:9007199254740993",
	} {
		t.Run(declared, func(t *testing.T) {
			db := newDB(t)
			if _, err := db.Exec(`CREATE TABLE t (A ` + declared + `)`); err != nil {
				t.Fatal(err)
			}
			err := load(t, db, "t", `[{"a":9007199254740993}]`)
			if want == "" {
				if err == nil || !strings.Contains(err.Error(), "cannot hold 9007199254740993 exactly") {
					t.Errorf("err = %v", err)
				}
				expect(t, db, `SELECT count(*) FROM t`, "0")
				mustLoad(t, db, "t", `[{"a":5}]`)
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			expect(t, db, `SELECT typeof(a)||':'||a FROM t`, want)
		})
	}
}

func TestNumberTypeBeyond64Bits(t *testing.T) {
	for number, want := range map[string]string{
		"18446744073709551616": "REAL", // 2^64, which REAL holds
		"18446744073709551617": "TEXT",
		"-9223372036854775809": "TEXT",
	} {
		if got := numberType(json.Number(number)); got != want {
			t.Errorf("%s: %s, want %s", number, got, want)
		}
	}
}
