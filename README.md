# json-to-sqlite

A flexible command-line tool that ingests JSON data and intelligently converts it into an SQLite database.

This tool automatically infers table schemas, handles schema evolution by adding new columns on the fly, and processes JSON from either files or standard input, making it a powerful utility for data wrangling and persistence.

## Features

-   **Automatic Schema Inference**: Intelligently generates SQLite table schemas from the structure of your JSON objects.
-   **Automatic Schema Evolution**: Seamlessly updates existing tables by adding new columns when new fields are detected in the input data.
-   **Flexible Input**: Reads JSON data from files or piped directly from standard input.
-   **Data Type Mapping**: Automatically maps JSON types to appropriate SQLite types (`TEXT`, `REAL`, `INTEGER`). Defaults to `TEXT` for safety in case of conflicting types.
-   **Handles Nested JSON**: Serializes nested JSON objects and arrays into `TEXT` columns.
-   **Cross-Platform**: Builds for macOS (arm64), Linux (amd64/arm64), and Windows (amd64) via the provided `Makefile`. macOS ships arm64 only (Apple Silicon); Intel Macs can build from source. Linux and Windows cross-compilation uses Podman (or Docker) containers due to CGO requirements.

## Installation

Download the latest pre-compiled binary for your operating system from the [Releases](https://github.com/nlink-jp/json-to-sqlite/releases) page.

## Usage

The tool has two required flags, `-o` and `-t`. JSON data can be provided either as an input file argument or via standard input.

-   `-o <path>`: **Required.** Specifies the path for the output SQLite database file.
-   `-t <name>`: **Required.** Specifies the name of the table to create or update.
-   `--version`: Prints the current version of the tool.

An optional `[input_file]` argument can be provided to read from a file. If `[input_file]` is omitted or set to `-`, the tool will read from standard input.

### Examples

**1. Convert a JSON file into a new database:**
```bash
json-to-sqlite -o users.db -t users users.json
```

**2. Pipe JSON data from another command (e.g., `curl`):**
```bash
curl "https://api.example.com/data" | json-to-sqlite -o api_data.db -t records
```
*Note: The above command works because the `[input_file]` argument is omitted. Using `-` as the argument (`... | json-to-sqlite -o api_data.db -t records -`) achieves the same result.*

**3. Add new data with potentially new columns to an existing database:**
```bash
# This second command might add new columns to the 'users' table if new_users.json has different fields
json-to-sqlite -o users.db -t users new_users.json
```

## Building

To build from source, you will need Go and Make installed.

```bash
# 1. Clone the repository
git clone https://github.com/nlink-jp/json-to-sqlite.git
cd json-to-sqlite

# 2. Build the binary
make build

# The executable will be in dist/
# For example: ./dist/json-to-sqlite
```

For cross-compilation and packaging for all platforms (Linux/Windows builds require Podman or Docker):

```bash
# Build for all platforms
make build-all

# Build all binaries and create .zip archives in dist/
make package
```

## How It Works

### Type Mapping
JSON types are mapped to SQLite types as follows:
-   `string` -> `TEXT`
-   `number` -> `REAL`, or `INTEGER` when the column has an integer that `REAL` would round (above 2^53), or `TEXT` when that integer does not fit in 64 bits
-   `boolean` -> `INTEGER` (1 for `true`, 0 for `false`)
-   `array` -> `TEXT` (stored as a JSON string)
-   `object` -> `TEXT` (stored as a JSON string)

If multiple objects have the same key but different data types, the column type will be promoted to `TEXT` to ensure all data can be stored without loss.

Numbers in a `TEXT` column are stored as they were written. When an existing column's type would round an integer, the input is refused and no row is added; load it into a new table.

SQLite ignores the case of ASCII letters in names: a field `id` goes into an existing column `ID`, and input with both `id` and `ID` is refused. So is input in which no field has a value, since no column can be made from it.

## License

This project is licensed under the [MIT License](LICENSE).