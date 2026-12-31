# mdlinkguard

mdlinkguard is a command-line tool that finds broken links in Markdown documentation. When files are renamed, headings change, or images are removed, documentation links can silently stop working. mdlinkguard scans a directory tree and reports these problems with file, line, and column numbers, so they can be fixed before changes are merged.

It is written in Go and uses only the standard library.

## Features

- Recursively scans directories or individual files (`.md`, `.markdown`, `.mdown`, `.mkd`, `.mkdn`).
- Detects relative links to missing files and missing local images.
- Checks in-page and cross-file heading anchors using GitHub-style slugs, including `-1` and `-2` suffixes for duplicate headings.
- Supports ATX and setext headings, HTML `id` anchors, inline links, reference links, autolinks, and HTML links and images.
- Ignores links in fenced code blocks, indented code blocks, inline code, HTML comments, and YAML front matter.
- Optionally checks HTTP(S) links concurrently with configurable timeouts. The default scan makes no network requests.
- Supports repeatable exclusion globs and text or JSON output.
- Returns a nonzero exit code when broken links are found, making it suitable for CI.

## Install

Requires Go 1.22 or later.

```sh
go install github.com/ashswin-git/mdlinkguard@latest
```

Or build from a clone:

```sh
git clone https://github.com/ashswin-git/mdlinkguard.git
cd mdlinkguard
go build -o mdlinkguard .
```

## Usage

```sh
mdlinkguard [options] [path ...]
```

If no path is given, the current directory is scanned.

```sh
# Scan the sample documentation
./mdlinkguard examples/docs

# Scan several files or directories
./mdlinkguard README.md examples/docs/guide

# Exclude an entire directory and generated files
./mdlinkguard examples/docs --exclude archive --exclude '**/*.generated.md'

# Produce machine-readable output
./mdlinkguard examples/docs --format json

# Also check external websites
./mdlinkguard examples/docs --check-external --timeout 3s --concurrency 4
```

### Options

| Option | Default | Description |
| --- | --- | --- |
| `--exclude glob` | none | Skip a file or directory. Repeat to add more patterns. |
| `--format text\|json` | `text` | Select text or JSON output. |
| `--check-external` | off | Check HTTP(S) links and report status codes of 400 or higher and request errors. |
| `--timeout duration` | `5s` | Time limit for each external URL. Accepts Go durations such as `500ms` or a number of seconds. |
| `--concurrency n` | `8` | Maximum number of simultaneous external requests. |
| `--help` | | Show help. |
| `--version` | | Show the version. |

Flags can appear before or after paths. Use `--` before paths that begin with a hyphen.

### Exit codes

| Code | Meaning |
| --- | --- |
| `0` | All checked links are valid. |
| `1` | One or more broken links were found. |
| `2` | Invalid command-line usage or a file system error. |

## Example

The [sample documentation](examples/docs/README.md) intentionally contains broken links. Running:

```sh
./mdlinkguard examples/docs
```

produces:

```text
examples/docs/README.md:14:1: [missing-image] images/architecture.svg: image file does not exist
examples/docs/README.md:16:1: [missing-file] guide/setup-legacy.md: target file does not exist
examples/docs/README.md:18:1: [missing-anchor] guide/install.md#deployment: anchor #deployment does not exist in install.md
examples/docs/archive/old.md:3:1: [missing-file] removed.md: target file does not exist
examples/docs/guide/install.md:12:3: [missing-anchor] #troubleshooting: anchor #troubleshooting does not exist in install.md
Scanned 4 file(s), checked 15 link(s), skipped 1 link(s): 5 broken link(s).
```

The command exits with code 1. Links inside the sample's code blocks are ignored.

Scanning a file whose links are all valid:

```sh
./mdlinkguard "examples/docs/release notes.md"
```

produces and exits with code 0:

```text
Scanned 1 file(s), checked 1 link(s), skipped 0 link(s): 0 broken link(s).
```

With `--format json`, the report contains the same information as structured data. For example, running `./mdlinkguard "examples/docs/release notes.md" --format json` produces:

```json
{
  "files_scanned": 1,
  "links_checked": 1,
  "links_skipped": 0,
  "external_checked": 0,
  "issues": []
}
```

## Resolution rules

- Relative paths are resolved from the directory containing the Markdown file.
- Paths beginning with `/` are resolved against the directory being scanned. If a single file is scanned, the root is that file's directory. Pass the documentation root as a directory to check root-relative links correctly.
- Percent-encoded paths and fragments are decoded. Query strings on local links are ignored.
- A fragment on a directory link is checked against that directory's `README.md` or `index.md`.
- Fragments on non-Markdown files, such as PDFs, are not validated. GitHub line references such as `#L10` are accepted on other Markdown files.
- Exclusion patterns without a slash match a file or directory name at any depth, for example `vendor` or `*.generated.md`.
- Patterns containing a slash match paths relative to either the scanned directory or the current working directory. `*` matches within one path component, and `**` matches across directories. A trailing slash matches only directories.
- Excluded files are not scanned as sources, but links pointing to them are still validated.
- `.git` directories are always skipped, and symbolic links encountered during directory traversal are not followed.
- External checks send a HEAD request and fall back to GET if the server rejects HEAD. Redirects are followed, and repeated URLs are requested only once.
- Schemes such as `mailto:`, `tel:`, and `data:` are skipped. Undefined reference-style links are treated as plain text, as in CommonMark.

## Use in GitHub Actions

```yaml
- uses: actions/checkout@v4
- uses: actions/setup-go@v5
  with:
    go-version: stable
- run: go run github.com/ashswin-git/mdlinkguard@latest docs --exclude archive
```

## Development

```sh
go vet ./...
go test -race ./...
```

The project is organized as follows:

- `main.go`: program entry point.
- `internal/markdown`: Markdown parsing, code masking, and heading slugs.
- `internal/checker`: file discovery and local and external link validation.
- `internal/cli`: command-line flags and output formatting.

## License

[MIT](LICENSE)
