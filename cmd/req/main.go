// Command req is an httpie-style HTTP request CLI: one command, one
// request, response body on stdout and a short status line on stderr so
// output stays pipe-friendly.
//
//	req https://httpbin.org/get
//	req -X POST --json -d '{"name":"subhan"}' https://httpbin.org/post
//	req -H "Authorization: Bearer TOKEN" --fail https://api.example.com/me
package main

import (
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/Subhanmalik138/go-req/internal/req"
)

// repeatable collects repeated flags like -H "A: 1" -H "B: 2".
type repeatable []string

func (r *repeatable) String() string { return strings.Join(*r, ", ") }
func (r *repeatable) Set(v string) error {
	*r = append(*r, v)
	return nil
}

// valueFlags are the flags that consume the following argument.
var valueFlags = map[string]bool{
	"-X": true, "-d": true, "-basic": true, "-bearer": true, "-o": true,
	"-timeout": true, "-max-redirects": true, "-H": true, "-form": true, "-query": true,
}

// reorderArgs moves the URL (the first non-flag argument) to the end so
// flags may appear before or after it, like curl and httpie allow.
// flag.FlagSet stops at the first positional argument, so without this
// "req URL --fail" would treat --fail as a second URL.
func reorderArgs(args []string) []string {
	var flags, rest []string
	seenURL := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			rest = append(rest, args[i:]...)
			break
		}
		if strings.HasPrefix(a, "-") && a != "-" {
			flags = append(flags, a)
			name := a
			if idx := strings.Index(a, "="); idx >= 0 {
				name = a[:idx]
			} else if valueFlags[name] && i+1 < len(args) {
				i++
				flags = append(flags, args[i])
			}
			continue
		}
		if !seenURL {
			seenURL = true
		}
		rest = append(rest, a)
	}
	return append(flags, rest...)
}

func main() {
	flag.CommandLine = flag.NewFlagSet(os.Args[0], flag.ExitOnError)
	os.Args = append([]string{os.Args[0]}, reorderArgs(os.Args[1:])...)
	var (
		method       = flag.String("X", "", "HTTP method (default: GET, or POST when a body is given)")
		headers      repeatable
		data         = flag.String("d", "", "request body, or @file to read it from a file")
		form         repeatable
		query        repeatable
		basicAuth    = flag.String("basic", "", "basic auth as user:password")
		bearer       = flag.String("bearer", "", "bearer token")
		jsonFlag     = flag.Bool("json", false, "send Content-Type: application/json and pretty-print JSON responses")
		raw          = flag.Bool("raw", false, "never pretty-print the response body")
		noFollow     = flag.Bool("no-follow", false, "do not follow redirects")
		maxRedirects = flag.Int("max-redirects", 10, "maximum redirects to follow")
		timeout      = flag.Duration("timeout", 30*time.Second, "request timeout (e.g. 5s, 500ms)")
		insecure     = flag.Bool("insecure", false, "skip TLS certificate verification")
		output       = flag.String("o", "", "write the response body to this file instead of stdout")
		verbose      = flag.Bool("v", false, "print the request and response headers to stderr")
		fail         = flag.Bool("fail", false, "exit 22 on HTTP status >= 400")
	)
	flag.Var(&headers, "H", "request header as \"Name: Value\" (repeatable)")
	flag.Var(&form, "form", "form field as key=value, sent url-encoded (repeatable)")
	flag.Var(&query, "query", "query parameter as key=value (repeatable)")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: req [flags] <url>\n\n")
		fmt.Fprintf(os.Stderr, "Flags:\n")
		flag.PrintDefaults()
		fmt.Fprintf(os.Stderr, "\nExamples:\n")
		fmt.Fprintf(os.Stderr, "  req https://httpbin.org/get\n")
		fmt.Fprintf(os.Stderr, "  req -X POST --json -d '{\"a\":1}' https://httpbin.org/post\n")
		fmt.Fprintf(os.Stderr, "  req -H \"X-Token: abc\" --query page=2 --fail https://api.example.com/items\n")
	}
	flag.Parse()

	if flag.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "error: exactly one URL is required")
		flag.Usage()
		os.Exit(2)
	}

	opts := req.Options{
		Method:       *method,
		URL:          flag.Arg(0),
		Headers:      headers,
		Data:         *data,
		Form:         form,
		Query:        query,
		BasicAuth:    *basicAuth,
		Bearer:       *bearer,
		JSON:         *jsonFlag,
		Raw:          *raw,
		NoFollow:     *noFollow,
		MaxRedirects: *maxRedirects,
		Timeout:      *timeout,
		Insecure:     *insecure,
	}

	res, err := req.Do(opts)
	if err != nil {
		fmt.Fprintf(os.Stderr, "req: %v\n", err)
		os.Exit(1)
	}

	if *verbose {
		dumpRequest(opts, res)
		dumpResponse(res)
	}

	body := res.PrettyBody(!*raw && (*jsonFlag || res.IsJSON()))

	if *output != "" {
		if err := os.WriteFile(*output, body, 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "req: write output file: %v\n", err)
			os.Exit(1)
		}
	} else {
		os.Stdout.Write(body)
		if len(body) > 0 && body[len(body)-1] != '\n' {
			fmt.Println()
		}
	}

	fmt.Fprintf(os.Stderr, "%s · %s · %s\n", res.StatusLine(), res.Elapsed.Round(time.Millisecond), humanSize(len(res.Body)))

	if *fail && res.StatusCode >= 400 {
		os.Exit(22)
	}
}

func dumpRequest(opts req.Options, res *req.Result) {
	// Rebuild the request only to show what was sent; the send already
	// happened, so this is a display copy.
	r, err := req.BuildRequest(opts)
	if err != nil {
		return
	}
	fmt.Fprintf(os.Stderr, "> %s %s %s\n", r.Method, r.URL.RequestURI(), r.Proto)
	names := make([]string, 0, len(r.Header))
	for name := range r.Header {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		for _, v := range r.Header[name] {
			fmt.Fprintf(os.Stderr, "> %s: %s\n", name, v)
		}
	}
	fmt.Fprintln(os.Stderr, ">")
	_ = res
}

func dumpResponse(res *req.Result) {
	fmt.Fprintf(os.Stderr, "< %s\n", res.StatusLine())
	names := make([]string, 0, len(res.Headers))
	for name := range res.Headers {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		for _, v := range res.Headers[name] {
			fmt.Fprintf(os.Stderr, "< %s: %s\n", name, v)
		}
	}
	fmt.Fprintln(os.Stderr, "<")
}

func humanSize(n int) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	default:
		return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
	}
}
