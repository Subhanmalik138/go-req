# req

An httpie-style HTTP request CLI in Go. One command, one request: the
response body goes to stdout, a short status line to stderr, so output
stays pipe-friendly. Zero dependencies, standard library only.

```sh
req https://httpbin.org/get
req -X POST --json -d '{"name":"subhan"}' https://httpbin.org/post
req -H "X-Token: abc" --query page=2 --fail https://api.example.com/items
```

## Install

```sh
go install github.com/Subhanmalik138/go-req/cmd/req@latest
```

Or build from source:

```sh
git clone https://github.com/Subhanmalik138/go-req
cd go-req
go build -o req ./cmd/req
```

## Usage

```
req [flags] <url>
```

| Flag | Description |
| --- | --- |
| `-X` | HTTP method (default: GET, or POST when a body is given) |
| `-H "Name: Value"` | Request header (repeatable) |
| `-d` | Request body, or `@file` to read it from a file |
| `--form key=value` | Form field, sent url-encoded (repeatable) |
| `--query key=value` | Query parameter (repeatable) |
| `--json` | Send `Content-Type: application/json` and pretty-print JSON responses |
| `--raw` | Never pretty-print the response body |
| `--basic user:pass` | HTTP basic auth |
| `--bearer TOKEN` | Bearer token auth |
| `--timeout` | Request timeout, e.g. `5s` (default `30s`) |
| `--no-follow` | Do not follow redirects |
| `--max-redirects` | Maximum redirects to follow (default 10) |
| `--insecure` | Skip TLS certificate verification |
| `-o FILE` | Write the response body to a file instead of stdout |
| `-v` | Print request and response headers to stderr |
| `--fail` | Exit 22 on HTTP status >= 400 (curl-style) |

The URL may omit the scheme — `req localhost:8080/health` means
`http://localhost:8080/health`.

## Examples

```sh
# Pretty-printed JSON from a public API
req --json https://api.github.com/repos/golang/go

# POST a JSON payload from a file
req -X POST --json -d @payload.json https://httpbin.org/post

# Inspect what was sent and received
req -v -H "Accept: application/json" https://httpbin.org/headers

# Fail loudly in a script when the API errors
req --fail https://api.example.com/health || echo "service is down"

# Save a download and show timing on stderr
req -o report.pdf https://example.com/report.pdf
```

Every run prints a status line to stderr:

```
HTTP/1.1 200 OK · 142ms · 1.2 KB
```

## Design decisions

- **Body on stdout, diagnostics on stderr.** Piping `req ... | jq .` works
  without flags, and the status line never corrupts the payload.
- **A 4xx/5xx is a response, not a Go error.** The client returns the
  status and body for inspection; `--fail` is what turns it into a
  non-zero exit code, so scripts opt in to failing.
- **JSON responses are pretty-printed automatically** when the server
  says `application/json` (or `--json` is passed). `--raw` turns that off.
- **No dependencies.** Everything is `net/http` plus the standard
  library, so the binary builds anywhere Go does.

## Tests

```sh
go test ./...
go vet ./...
```

## License

MIT — see [LICENSE](LICENSE).
