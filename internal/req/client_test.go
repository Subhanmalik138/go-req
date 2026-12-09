package req

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// echoServer records the request it received and answers with a JSON
// summary of it, so tests can assert on exactly what the client sent.
func echoServer(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := make([]byte, 0)
		if r.Body != nil {
			buf := make([]byte, 4096)
			n, _ := r.Body.Read(buf)
			body = buf[:n]
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"method":  r.Method,
			"path":    r.URL.Path,
			"query":   r.URL.RawQuery,
			"headers": r.Header,
			"body":    string(body),
		})
	}))
}

func echoField(t *testing.T, res *Result, field string) string {
	t.Helper()
	var decoded map[string]any
	if err := json.Unmarshal(res.Body, &decoded); err != nil {
		t.Fatalf("response is not JSON: %v\nbody: %s", err, res.Body)
	}
	v, ok := decoded[field]
	if !ok {
		t.Fatalf("missing field %q in %v", field, decoded)
	}
	s, _ := v.(string)
	return s
}

func TestGetSendsMethodAndQuery(t *testing.T) {
	srv := echoServer(t)
	defer srv.Close()

	res, err := Do(Options{URL: srv.URL + "/items", Query: []string{"page=2", "q=hello world"}})
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", res.StatusCode)
	}
	if got := echoField(t, res, "method"); got != "GET" {
		t.Errorf("method = %q, want GET", got)
	}
	if got := echoField(t, res, "query"); got != "page=2&q=hello+world" {
		t.Errorf("query = %q, want page=2&q=hello+world", got)
	}
}

func TestPostJSONBodyAndContentType(t *testing.T) {
	srv := echoServer(t)
	defer srv.Close()

	res, err := Do(Options{
		URL:     srv.URL + "/echo",
		Data:    `{"name":"subhan"}`,
		JSON:    true,
		Headers: []string{"X-Test: yes"},
	})
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	if got := echoField(t, res, "method"); got != "POST" {
		t.Errorf("method = %q, want POST (default with body)", got)
	}
	if got := echoField(t, res, "body"); got != `{"name":"subhan"}` {
		t.Errorf("body = %q", got)
	}
	var decoded map[string]any
	_ = json.Unmarshal(res.Body, &decoded)
	headers := decoded["headers"].(map[string]any)
	if ct, _ := headers["Content-Type"].([]any); len(ct) == 0 || ct[0] != "application/json" {
		t.Errorf("Content-Type = %v, want application/json", ct)
	}
	if xv, _ := headers["X-Test"].([]any); len(xv) == 0 || xv[0] != "yes" {
		t.Errorf("X-Test = %v, want yes", xv)
	}
}

func TestDataFromFile(t *testing.T) {
	srv := echoServer(t)
	defer srv.Close()

	bodyFile := filepath.Join(t.TempDir(), "body.json")
	if err := os.WriteFile(bodyFile, []byte(`{"from":"file"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := Do(Options{URL: srv.URL, Data: "@" + bodyFile, JSON: true})
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	if got := echoField(t, res, "body"); got != `{"from":"file"}` {
		t.Errorf("body = %q, want file contents", got)
	}
}

func TestDataFromMissingFileErrors(t *testing.T) {
	_, err := Do(Options{URL: "http://example.com", Data: "@/no/such/file"})
	if err == nil {
		t.Fatal("expected error for missing body file")
	}
}

func TestFormEncoding(t *testing.T) {
	srv := echoServer(t)
	defer srv.Close()

	res, err := Do(Options{URL: srv.URL, Form: []string{"name=subhan", "age=25"}})
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	if got := echoField(t, res, "method"); got != "POST" {
		t.Errorf("method = %q, want POST", got)
	}
	if got := echoField(t, res, "body"); got != "age=25&name=subhan" {
		t.Errorf("body = %q, want url-encoded form", got)
	}
	var decoded map[string]any
	_ = json.Unmarshal(res.Body, &decoded)
	headers := decoded["headers"].(map[string]any)
	if ct, _ := headers["Content-Type"].([]any); len(ct) == 0 || ct[0] != "application/x-www-form-urlencoded" {
		t.Errorf("Content-Type = %v, want form urlencoded", ct)
	}
}

func TestBasicAndBearerAuth(t *testing.T) {
	srv := echoServer(t)
	defer srv.Close()

	res, err := Do(Options{URL: srv.URL, BasicAuth: "alice:s3cret"})
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	var decoded map[string]any
	_ = json.Unmarshal(res.Body, &decoded)
	headers := decoded["headers"].(map[string]any)
	auth, _ := headers["Authorization"].([]any)
	if len(auth) == 0 || auth[0] != "Basic YWxpY2U6czNjcmV0" {
		t.Errorf("Authorization = %v, want Basic YWxpY2U6czNjcmV0", auth)
	}

	res, err = Do(Options{URL: srv.URL, Bearer: "tok123"})
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	_ = json.Unmarshal(res.Body, &decoded)
	headers = decoded["headers"].(map[string]any)
	auth, _ = headers["Authorization"].([]any)
	if len(auth) == 0 || auth[0] != "Bearer tok123" {
		t.Errorf("Authorization = %v, want Bearer tok123", auth)
	}
}

func TestRedirectsFollowedByDefault(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/old", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/new", http.StatusFound)
	})
	mux.HandleFunc("/new", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "arrived")
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	res, err := Do(Options{URL: srv.URL + "/old"})
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	if string(res.Body) != "arrived" {
		t.Errorf("body = %q, want arrived", res.Body)
	}
}

func TestNoFollowReturnsRedirect(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/elsewhere", http.StatusFound)
	}))
	defer srv.Close()

	res, err := Do(Options{URL: srv.URL, NoFollow: true})
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	if res.StatusCode != http.StatusFound {
		t.Errorf("status = %d, want 302 with NoFollow", res.StatusCode)
	}
}

func TestTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(500 * time.Millisecond)
		fmt.Fprint(w, "slow")
	}))
	defer srv.Close()

	_, err := Do(Options{URL: srv.URL, Timeout: 50 * time.Millisecond})
	if err == nil {
		t.Fatal("expected timeout error")
	}
	if !strings.Contains(err.Error(), "Client.Timeout") && !strings.Contains(err.Error(), "timeout") && !strings.Contains(err.Error(), "deadline") {
		t.Errorf("error = %v, want a timeout error", err)
	}
}

func TestErrorStatusIsNotAGoError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTeapot)
		fmt.Fprint(w, "short and stout")
	}))
	defer srv.Close()

	res, err := Do(Options{URL: srv.URL})
	if err != nil {
		t.Fatalf("Do: %v (a 418 must come back as a Result)", err)
	}
	if res.StatusCode != http.StatusTeapot {
		t.Errorf("status = %d, want 418", res.StatusCode)
	}
	if res.StatusLine() != "HTTP/1.1 418 I'm a teapot" {
		t.Errorf("StatusLine = %q", res.StatusLine())
	}
}

func TestURLWithoutSchemeDefaultsToHTTP(t *testing.T) {
	srv := echoServer(t)
	defer srv.Close()

	u, _ := url.Parse(srv.URL)
	res, err := Do(Options{URL: u.Host + "/x"})
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	if res.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200", res.StatusCode)
	}
}

func TestParseHeader(t *testing.T) {
	cases := []struct {
		in      string
		name    string
		value   string
		wantErr bool
	}{
		{"X-Api-Key: abc", "X-Api-Key", "abc", false},
		{"X-Api-Key:abc", "X-Api-Key", "abc", false},
		{"X-Time: 12:30:00", "X-Time", "12:30:00", false},
		{"  Accept :  application/json  ", "Accept", "application/json", false},
		{"NoColon", "", "", true},
		{": empty-name", "", "", true},
	}
	for _, c := range cases {
		name, value, err := ParseHeader(c.in)
		if c.wantErr && err == nil {
			t.Errorf("ParseHeader(%q): expected error", c.in)
		}
		if !c.wantErr {
			if err != nil {
				t.Errorf("ParseHeader(%q): %v", c.in, err)
			} else if name != c.name || value != c.value {
				t.Errorf("ParseHeader(%q) = (%q, %q), want (%q, %q)", c.in, name, value, c.name, c.value)
			}
		}
	}
}

func TestParseKeyValue(t *testing.T) {
	k, v, err := ParseKeyValue("q=a=b")
	if err != nil || k != "q" || v != "a=b" {
		t.Errorf("ParseKeyValue = (%q, %q, %v), want (q, a=b, nil)", k, v, err)
	}
	if _, _, err := ParseKeyValue("nokey"); err == nil {
		t.Error("expected error for pair without =")
	}
}

func TestPrettyBody(t *testing.T) {
	r := &Result{Headers: http.Header{"Content-Type": []string{"application/json"}}, Body: []byte(`{"b":1,"a":2}`)}
	pretty := string(r.PrettyBody(true))
	if !strings.Contains(pretty, "\n") || !strings.Contains(pretty, `"a": 2`) {
		t.Errorf("PrettyBody = %q, want indented JSON", pretty)
	}
	if got := string(r.PrettyBody(false)); got != `{"b":1,"a":2}` {
		t.Errorf("PrettyBody(false) = %q, want raw body", got)
	}
	// Invalid JSON passes through untouched.
	bad := &Result{Body: []byte(`{not json`)}
	if got := string(bad.PrettyBody(true)); got != `{not json` {
		t.Errorf("PrettyBody on bad JSON = %q", got)
	}
}

func TestIsJSON(t *testing.T) {
	jsonResp := &Result{Headers: http.Header{"Content-Type": []string{"application/json; charset=utf-8"}}}
	if !jsonResp.IsJSON() {
		t.Error("application/json should be JSON")
	}
	halResp := &Result{Headers: http.Header{"Content-Type": []string{"application/hal+json"}}}
	if !halResp.IsJSON() {
		t.Error("application/hal+json should be JSON")
	}
	htmlResp := &Result{Headers: http.Header{"Content-Type": []string{"text/html"}}}
	if htmlResp.IsJSON() {
		t.Error("text/html should not be JSON")
	}
}
