# Changelog

## [Unreleased]

## v1.4.0 - 2026-12-31

### Changed

- The Linux and Windows builds are scanned with `govulncheck` inside the
  containers that build them (`make build-linux`, `make build-windows`), right
  before each is built and with that build's own environment; a finding stops
  the build. They are cgo builds for another OS, which the macOS host cannot
  load, so `make vuln` could only ever judge the darwin build. The container
  installs `govulncheck` by version (`GOVULNCHECK_VERSION` in the Makefile).

### Fixed

- Release archives no longer contain the absolute paths of the machine that built
  them (`go build -trimpath`), and `make verify-release` refuses an
  archive that does.
- Linux archives record `root:root` as the owner of every file. They named the
  account that built them.
- The Linux and Windows builds in a container use Go 1.27.5, as the macOS build does.
  Go 1.27.4 there carried GO-2026-7038 in its standard library.
- Input in which no field has a value (`[{"a":null}]`, `[{}]`) is refused with a
  message. It crashed when the table existed and gave an SQL syntax error when it
  did not.
- A table or column whose name differs from an existing one only in case is the
  existing one, as it is to SQLite. Such input failed. Two fields of one input
  that differ only in case are refused by name.
- Integers above 2^53 keep their value. They were rounded: 9007199254740993 was
  stored as 9007199254740992. A new column that has one is `INTEGER`, or `TEXT`
  beyond 64 bits; other number columns stay `REAL`. An existing column whose type
  would round the integer refuses the input, and no row is added.
- Numbers in a `TEXT` column, and inside nested objects and arrays, are stored as
  they were written. `1` beside a string was stored as `1.0`.
- The macOS binary is rebuilt with Go 1.27.5 too: the published one was built
  with Go 1.27.4, whose standard library has GO-2026-7038.

## v1.3.1 - 2026-11-14

### Security

- **Rebuilt with Go 1.27.4, which `go.mod` now requires** (it was `go 1.25.1`).
  Nothing the tool does changed. v1.3.0 was built with Go 1.26.4, and 24
  standard-library advisories have been fixed since. `govulncheck -mode binary`
  finds none of the affected functions in the published binary — the tool links
  neither `net/http` nor `crypto/tls` — so this brings the build onto a current
  toolchain rather than closing a known exposure.

### Changed

- `make package` runs `govulncheck ./...` first (`make vuln`) and stops on a
  finding, so a release cannot be built past one.
- `make check` passes again. Lint findings stopped it before the tests ran;
  they are cleared by making ignored errors explicit, with no change in what
  the tool does.
- The Linux and Windows binaries are built in the `golang:1.27.4` image, pinned
  by digest. It was the floating `golang:1.26` tag, which built v1.3.0's Linux
  binaries with Go 1.26.5.

### Fixed

- **`make verify-release` now fails closed.** Its last block chained unzip, the
  packaged binary's `--version` and `spctl` with `&&` and ended the whole chain
  in `|| true`, so a zip that did not unpack or a binary that did not run exited
  0 and the upload proceeded. Each step is now judged on its own, the packaged
  binary's `--version` must contain the tag being released, and only the
  informational `spctl` line may be ignored. Matches the org template
  (CONVENTIONS.md §Code Signing → Verifying a release).
- **The Linux archives no longer carry macOS file metadata.** macOS `tar` wrote
  each bundled file's extended attributes (`com.apple.provenance`, and a Dropbox
  attribute where the tree is synced) into the `.tar.gz` twice: as AppleDouble
  `._` members, which GNU tar extracts as stray `._<name>` files beside the real
  ones, and as `LIBARCHIVE.xattr.*` / `SCHILY.xattr.*` pax headers, which it
  reports as unknown keywords. `make package` now archives with
  `COPYFILE_DISABLE=1 tar --no-xattrs`; each setting stops one of the two.
  Archives already published still carry them; the files themselves are
  unaffected.

### Internal

- `make verify-release` also judges each Linux archive: no AppleDouble or other
  macOS metadata members — listed with `--options 'tar:!mac-ext'`, because a
  plain macOS listing folds `._` members away — no extended attributes as pax
  headers, and exactly the canonical binary, `README.md` and `LICENSE`, compared
  in the C locale.
- The Linux-archive check in `make verify-release` reads each archive's pax
  headers with Python's `tarfile` instead of grepping the decompressed stream,
  which also matched file text that names the keywords (a bundled CHANGELOG,
  for one).

## v1.3.0 - 2026-07-12

### Removed

- **darwin/amd64 (Intel) pre-built binary.** macOS releases now ship
  **arm64 only**, per the org-wide policy (darwin is Apple-Silicon only; no
  universal binaries). Intel Mac users can build from source.

### Changed

- **Linux release archives are now `.tar.gz`** (darwin/windows remain `.zip`),
  per `nlink-jp/.github` CONVENTIONS.md §Release Archive Standard. Archives
  already bundled `LICENSE` + `README.md` alongside the canonical binary.
- **darwin code-signature identifier** is now the canonical `json-to-sqlite`
  (was `json-to-sqlite-darwin-arm64`), set via `codesign -i` so it stays
  stable after the archived binary is renamed to its canonical name.

### Fixed

- Removed a redundant trailing newline in two `-o` / `-t` "required" error
  messages (`fmt.Fprintln` already appends one), which also resolves a
  `go vet` failure that blocked `go test`.

Otherwise no change to the binary's behaviour — a packaging / build-config release.

## v1.2.4 - 2026-05-23

### Changed

- **Darwin releases are now Developer ID signed and Apple-notarized.**
  `json-to-sqlite-v1.2.4-darwin-{amd64,arm64}.zip` carry full Apple
  Developer ID Application signatures and notarization tickets from
  Apple. End users on macOS no longer need to bypass Gatekeeper
  with right-click → Open or `xattr -d com.apple.quarantine` on
  first launch; local users who place `json-to-sqlite` under
  Dropbox-synced (or any other FileProvider-managed) paths are no
  longer killed by macOS's ad-hoc + provenance distrust policy.
  Pipeline: `scripts/codesign-darwin.sh` +
  `scripts/notarize-darwin.sh`, driven by `make package`. Adopts
  the org-wide convention in `nlink-jp/.github` CONVENTIONS.md
  §Code Signing.

### Fixed

- **Windows CGO cross-compile updated to UCRT64 toolchain.**
  Preemptively adopts the toolchain switch and `ranlib` workaround
  established in `gem-query v0.3.2` — Debian's mingw packaging
  ships archives without an index that the default
  `gcc-mingw-w64-x86-64` chain fails to link against modern CGO
  C/C++ runtimes. Switch:
  `gcc-mingw-w64-ucrt64` + `g++-mingw-w64-ucrt64`, with
  `x86_64-w64-mingw32ucrt-ranlib` over every toolchain archive
  before `go build`. Result: the CGO link against
  `mattn/go-sqlite3` continues to work even as the upstream
  Debian Go image's mingw alternatives drift.

No behaviour change to the binary itself — feature-wise this is
identical to v1.2.3.

## v1.2.3 - 2026-03-28

### Changed
- Makefile: replace hardcoded musl-cross/mingw-w64 cross-compiler flags with Podman-based container builds for Linux (amd64/arm64) and Windows (amd64), following the lite-rag pattern. Adds `build-darwin`, `build-linux`, `build-linux-native`, `build-windows` targets. `check` now depends only on `build-darwin` (no container required for local dev).

## v1.2.2 - 2026-03-28

### Changed
- Unified Makefile: replaced macOS universal binary with separate `darwin/amd64` and `darwin/arm64` targets; standardized targets (`build`, `build-all`, `test`, `lint`, `check`, `package`, `clean`, `help`) and output layout (`dist/` flat directory, `.zip` archives).

## v1.2.1 - 2026-03-28

### Internal

- Updated Go module path to `github.com/nlink-jp/json-to-sqlite` following repository transfer to nlink-jp organization.

## v1.2.0 - 2025-09-12

### Fixed
- The tool now correctly reads from standard input when no input file is specified or when '-' is used as the file name, allowing for proper pipeline usage.

### Changed
- Improved the CLI help message for clarity, explicitly marking required flags and providing a better usage example.
- Updated and synchronized `README.md` and `README.ja.md` to accurately reflect the tool's argument handling and usage.

## v1.1.0 - 2025-09-11

### Added
- Made input JSON file, output SQLite database file (-o), and table name (-t) mandatory arguments.
- Removed default values for -o and -t flags.

## v1.0.1 - 2025-09-11

### Fixed
- Implemented robust SQL identifier quoting to prevent syntax errors with JSON keys containing special characters (e.g., double quotes).

## v1.0.0 - 2025-09-11

### Added
- Initial release of `json-to-sqlite` command-line tool.
- Convert JSON data from standard input or file to SQLite database.
- Automatic schema inference based on JSON structure.
- Automatic schema evolution (add columns) for existing tables.
- Support for various JSON data types (string, number, boolean) mapped to SQLite (TEXT, REAL, INTEGER).
- Handles nested JSON objects and arrays by serializing them to TEXT.
- Cross-platform build support (macOS, Linux, Windows) via `Makefile`.
- macOS Universal Binary support.
- Dynamic versioning from Git tags.
- Comprehensive `README.md` (English) and `README.ja.md` (Japanese) documentation.
