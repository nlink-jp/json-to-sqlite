package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"math/big"
	"os"
	"reflect"
	"sort"
	"strings"

	_ "github.com/mattn/go-sqlite3"
)

// Version is set at build time using -ldflags
var Version string

func main() {
	// --- CLI Setup ---
	if Version == "" {
		Version = "dev"
	}

	outputDB := flag.String("o", "", "Output SQLite database file (required)")
	tableName := flag.String("t", "", "Table name to insert data into (required)")
	versionFlag := flag.Bool("version", false, "Print version information")

	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: json-to-sqlite -o <database.db> -t <table_name> [input_file]")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "A tool to convert JSON data into an SQLite database.")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Reads JSON from a file or from standard input and creates a table with a schema")
		fmt.Fprintln(os.Stderr, "inferred from the JSON objects.")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "If [input_file] is omitted or is '-', data is read from standard input.")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "The JSON input must be an array of objects or a single JSON object.")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Options:")
		flag.PrintDefaults()
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Example:")
		fmt.Fprintln(os.Stderr, "  cat data.json | json-to-sqlite -o my.db -t my_table")
	}

	flag.Parse()

	if *versionFlag {
		fmt.Printf("json-to-sqlite version %s\n", Version)
		return
	}

	if *outputDB == "" {
		fmt.Fprintln(os.Stderr, "Error: Output database file (-o) is required.")
		flag.Usage()
		os.Exit(1)
	}

	if *tableName == "" {
		fmt.Fprintln(os.Stderr, "Error: Table name (-t) is required.")
		flag.Usage()
		os.Exit(1)
	}

	// --- Input Handling ---
	reader, err := getInputReader(flag.Args())
	if err != nil {
		log.Fatal(err)
	}

	// --- JSON Parsing ---
	data, err := decodeJSON(reader)
	if err != nil {
		log.Fatalf("Error decoding JSON: %v", err)
	}
	if len(data) == 0 {
		log.Println("No JSON objects to process.")
		return
	}

	// --- Database Logic ---
	db, err := openDatabase(*outputDB)
	if err != nil {
		log.Fatalf("Error opening database: %v", err)
	}
	defer func() { _ = db.Close() }()

	finalColumns, columnTypes, err := setupTable(db, *tableName, data)
	if err != nil {
		log.Fatalf("Error setting up table: %v", err)
	}

	err = insertData(db, *tableName, finalColumns, columnTypes, data)
	if err != nil {
		log.Fatalf("Error inserting data: %v", err)
	}

	fmt.Printf("Successfully processed %d objects into table '%s' in database '%s'.\n", len(data), *tableName, *outputDB)
}

func getInputReader(args []string) (io.Reader, error) {
	if len(args) > 0 {
		filePath := args[0]
		if filePath == "-" {
			return os.Stdin, nil
		}
		file, err := os.Open(filePath)
		if err != nil {
			return nil, fmt.Errorf("error opening file %s: %w", filePath, err)
		}
		return file, nil
	}
	return os.Stdin, nil
}

func decodeJSON(reader io.Reader) ([]map[string]interface{}, error) {
	content, err := io.ReadAll(reader)
	if err != nil {
		return nil, fmt.Errorf("failed to read input: %w", err)
	}

	var data []map[string]interface{}
	if unmarshalExact(content, &data) == nil {
		return data, nil
	}

	var singleObject map[string]interface{}
	if unmarshalExact(content, &singleObject) == nil {
		return []map[string]interface{}{singleObject}, nil
	}

	return nil, fmt.Errorf("failed to decode JSON as an array of objects or a single object")
}

// unmarshalExact is json.Unmarshal keeping each number as it was written, so
// that a nested value is stored with the digits it came with.
func unmarshalExact(content []byte, v interface{}) error {
	dec := json.NewDecoder(bytes.NewReader(content))
	dec.UseNumber()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		return fmt.Errorf("unexpected data after the JSON value")
	}
	return nil
}

func openDatabase(dbPath string) (*sql.DB, error) {
	db, err := sql.Open("sqlite3", dbPath)
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}
	return db, nil
}

// quoteIdentifier はSQLiteの識別子を正しく引用符で囲みます。
// 識別子内の二重引用符は二重にエスケープされます。
func quoteIdentifier(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

// integerLiteral reads a JSON number written as a plain integer.
func integerLiteral(number json.Number) (*big.Int, bool) {
	return new(big.Int).SetString(number.String(), 10)
}

// exactInReal reports whether a REAL column holds the integer unchanged.
func exactInReal(i *big.Int) bool {
	_, accuracy := new(big.Float).SetInt(i).Float64()
	return accuracy == big.Exact
}

// numberType is the narrowest departure from REAL that keeps the number: an
// integer REAL would round needs INTEGER, or TEXT when it is beyond 64 bits.
func numberType(number json.Number) string {
	i, isInteger := integerLiteral(number)
	switch {
	case !isInteger || exactInReal(i):
		return "REAL"
	case i.IsInt64():
		return "INTEGER"
	default:
		return "TEXT"
	}
}

func inferSchema(data []map[string]interface{}) map[string]string {
	columnTypes := make(map[string]string)
	booleans := make(map[string]bool)
	numbers := make(map[string]bool)
	for _, row := range data {
		for key, value := range row {
			if value == nil {
				continue // Cannot infer type from null, wait for a non-null value
			}
			currentType := "TEXT" // strings, and objects and arrays as JSON text
			switch v := value.(type) {
			case json.Number:
				currentType = numberType(v)
				numbers[key] = true
			case bool:
				currentType = "INTEGER"
				booleans[key] = true
			}

			switch existingType := columnTypes[key]; {
			case currentType == "TEXT" || existingType == "TEXT" || (numbers[key] && booleans[key]):
				columnTypes[key] = "TEXT" // Upgrade to TEXT if types conflict
			case existingType == "INTEGER":
				// Holds the integers REAL would round, and fractions as well.
			default:
				columnTypes[key] = currentType
			}
		}
	}
	return columnTypes
}

// numberValue is what to store for a number in a column of the declared type.
// It fails rather than store another number than the one in the input.
func numberValue(number json.Number, declaredType string) (interface{}, error) {
	affinity := columnAffinity(declaredType)
	if affinity == "TEXT" {
		return number.String(), nil
	}
	if i, isInteger := integerLiteral(number); isInteger && !exactInReal(i) {
		if affinity == "REAL" || !i.IsInt64() {
			return nil, fmt.Errorf("the column's type %q cannot hold %s exactly; load the data into a new table", declaredType, number)
		}
		return i.Int64(), nil
	}
	f, err := number.Float64()
	if err != nil {
		return nil, fmt.Errorf("number out of range: %w", err)
	}
	return f, nil
}

// columnAffinity follows SQLite's rules for a declared type
// (https://www.sqlite.org/datatype3.html, section 3.1), in their order.
func columnAffinity(declaredType string) string {
	declared := strings.ToUpper(declaredType)
	for _, rule := range []struct{ part, affinity string }{
		{"INT", "INTEGER"},
		{"CHAR", "TEXT"}, {"CLOB", "TEXT"}, {"TEXT", "TEXT"},
		{"BLOB", "BLOB"},
		{"REAL", "REAL"}, {"FLOA", "REAL"}, {"DOUB", "REAL"},
	} {
		if strings.Contains(declared, rule.part) {
			return rule.affinity
		}
	}
	if declared == "" {
		return "BLOB"
	}
	return "NUMERIC"
}

// foldName is the form SQLite compares identifiers in: it ignores the case of
// ASCII letters and of no others.
func foldName(name string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}, name)
}

// checkColumnNames refuses fields SQLite would take for one column. An INSERT
// naming both would keep one value and drop the other without an error.
func checkColumnNames(schema map[string]string) error {
	names := make([]string, 0, len(schema))
	for name := range schema {
		names = append(names, name)
	}
	sort.Strings(names)
	seen := make(map[string]string, len(names))
	for _, name := range names {
		if first, ok := seen[foldName(name)]; ok {
			return fmt.Errorf("fields %q and %q differ only in case, and SQLite has one column for both", first, name)
		}
		seen[foldName(name)] = name
	}
	return nil
}

func setupTable(db *sql.DB, tableName string, data []map[string]interface{}) ([]string, map[string]string, error) {
	inferredSchema := inferSchema(data)
	if len(inferredSchema) == 0 {
		return nil, nil, fmt.Errorf("no field has a value: a column cannot be made from empty objects or nulls alone")
	}
	if err := checkColumnNames(inferredSchema); err != nil {
		return nil, nil, err
	}

	var tableExists bool
	query := "SELECT name FROM sqlite_master WHERE type='table' AND name=? COLLATE NOCASE"
	err := db.QueryRow(query, tableName).Scan(&tableName)
	if err == nil {
		tableExists = true
	} else if err != sql.ErrNoRows {
		return nil, nil, fmt.Errorf("failed to check if table exists: %w", err)
	}

	if !tableExists {
		var columns []string
		for name, colType := range inferredSchema {
			columns = append(columns, fmt.Sprintf("%s %s", quoteIdentifier(name), colType))
		}
		sort.Strings(columns) // Ensure consistent order for CREATE TABLE
		createQuery := fmt.Sprintf("CREATE TABLE %s (%s)", quoteIdentifier(tableName), strings.Join(columns, ", "))
		_, err := db.Exec(createQuery)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to create table: %w", err)
		}
	} else {
		// Table exists, check for missing columns
		// Use string concatenation for PRAGMA to avoid any Sprintf formatting issues.
		// Table names can't be parameterized in PRAGMA statements.
		pragmaQuery := "PRAGMA table_info(" + `"` + strings.ReplaceAll(tableName, `"`, `""`) + `"` + ")"
		rows, err := db.Query(pragmaQuery)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to get existing table info: %w", err)
		}
		defer func() { _ = rows.Close() }()

		existingColumns := make(map[string]string)
		for rows.Next() {
			var cid int
			var name string
			var colType string
			var notnull bool
			var dfltValue interface{}
			var pk int
			if err := rows.Scan(&cid, &name, &colType, &notnull, &dfltValue, &pk); err != nil {
				return nil, nil, fmt.Errorf("failed to scan table info row: %w", err)
			}
			existingColumns[foldName(name)] = colType
		}
		if err := rows.Err(); err != nil {
			return nil, nil, fmt.Errorf("failed to read table info: %w", err)
		}

		for colName, colType := range inferredSchema {
			if existingType, exists := existingColumns[foldName(colName)]; exists {
				inferredSchema[colName] = existingType
			} else {
				alterQuery := fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", quoteIdentifier(tableName), quoteIdentifier(colName), colType)
				_, err := db.Exec(alterQuery)
				if err != nil {
					return nil, nil, fmt.Errorf("failed to add column '%s': %w", colName, err)
				}
			}
		}
	}

	// Return the columns to fill, and the type each has in the table
	finalColumns := make([]string, 0, len(inferredSchema))
	for colName := range inferredSchema {
		finalColumns = append(finalColumns, colName)
	}
	sort.Strings(finalColumns)
	return finalColumns, inferredSchema, nil
}

func insertData(db *sql.DB, tableName string, columns []string, columnTypes map[string]string, data []map[string]interface{}) error {
	if len(data) == 0 {
		return nil
	}

	placeholders := strings.Repeat("?,", len(columns))
	placeholders = placeholders[:len(placeholders)-1]

	// Build the quoted column names for the INSERT statement
	quotedColumns := make([]string, len(columns))
	for i, col := range columns {
		quotedColumns[i] = quoteIdentifier(col)
	}

	query := fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)", quoteIdentifier(tableName), strings.Join(quotedColumns, ", "), placeholders)

	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}

	stmt, err := tx.Prepare(query)
	if err != nil {
		return fmt.Errorf("failed to prepare insert statement: %w", err)
	}
	defer func() { _ = stmt.Close() }()

	for _, row := range data {
		values := make([]interface{}, len(columns))
		for i, col := range columns {
			val, ok := row[col]
			if !ok || val == nil {
				values[i] = nil
				continue
			}

			if number, isNumber := val.(json.Number); isNumber {
				value, err := numberValue(number, columnTypes[col])
				if err != nil {
					_ = tx.Rollback()
					return fmt.Errorf("column '%s': %w", col, err)
				}
				values[i] = value
				continue
			}

			// If the value is a complex type, marshal it back to a JSON string
			kind := reflect.TypeOf(val).Kind()
			if kind == reflect.Map || kind == reflect.Slice {
				jsonBytes, err := json.Marshal(val)
				if err != nil {
					return fmt.Errorf("failed to marshal nested JSON for column '%s': %w", col, err)
				}
				values[i] = string(jsonBytes)
			} else {
				values[i] = val
			}
		}

		_, err := stmt.Exec(values...)
		if err != nil {
			// Attempt to rollback, but return the original error
			_ = tx.Rollback()
			return fmt.Errorf("failed to execute insert: %w", err)
		}
	}

	return tx.Commit()
}
