package remote

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func serverFixture(t *testing.T) (*Server, string) {
	t.Helper()
	root, pub := fixture(t)
	c, err := LoadCorpus(root, pub)
	if err != nil {
		t.Fatal(err)
	}
	token, key, err := GenerateKey([]string{RecordsScope, CodeScope, SearchScope}, []string{"rest", "mcp"}, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(c, Config{Origin: "https://facet.example", Keys: []Key{key}, MCPKeys: true})
	if err != nil {
		t.Fatal(err)
	}
	return server, token
}
func request(t *testing.T, s *Server, token, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, "https://facet.example"+path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	return rec
}
func TestRESTAuthorizationAndReadBoundary(t *testing.T) {
	s, token := serverFixture(t)
	for _, tc := range []struct {
		path, credential string
		status           int
	}{{"/v1/record?id=navigation/interfaces/example", "", 401}, {"/v1/record?id=:navigation/interfaces/example", token, 200}, {"/v1/source?path=source.go&start=1&end=2", token, 200}, {"/v1/source?path=../secret&start=1&end=1", token, 404}, {"/v1/sections?id=navigation/interfaces/example&section=missing", token, 422}, {"/v1/record?id=navigation/interfaces/example&ID=other", token, 400}} {
		rec := request(t, s, tc.credential, "GET", tc.path, "")
		if rec.Code != tc.status {
			t.Fatalf("%s: %d %s", tc.path, rec.Code, rec.Body.String())
		}
		if rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("content cacheable")
		}
	}
	s.auth.Keys[0].Scopes = []string{RecordsScope}
	rec := request(t, s, token, "GET", "/v1/source?path=source.go&start=1&end=1", "")
	if rec.Code != 403 {
		t.Fatal("source allowed without code scope")
	}
}
func TestHostOriginAndParserDefenses(t *testing.T) {
	s, token := serverFixture(t)
	for _, field := range []string{"host", "origin"} {
		req := httptest.NewRequest("GET", "https://facet.example/v1/records", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		if field == "host" {
			req.Host = "attacker.example"
		} else {
			req.Header.Set("Origin", "https://attacker.example")
		}
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, req)
		if rec.Code != 403 || rec.Header().Get("WWW-Authenticate") != "" {
			t.Fatal("host/origin rejection broken", rec.Code)
		}
	}
	for _, body := range []string{`{"jsonrpc":"2.0","id":1,"method":"tools/call","METHOD":"tools/list","params":{"name":"source_read","arguments":{}}}`, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"Name":"source_read","arguments":{}}}`, `[{"jsonrpc":"2.0","id":1,"method":"tools/list"}]`} {
		rec := request(t, s, token, "POST", "/mcp", body)
		if rec.Code != 400 {
			t.Fatalf("ambiguous RPC accepted: %d %s", rec.Code, rec.Body.String())
		}
	}
	s.auth.Keys[0].Scopes = []string{RecordsScope}
	rec := request(t, s, token, "POST", "/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"source_read","arguments":{"path":"source.go","start":1,"end":1}}}`)
	if rec.Code != 403 {
		t.Fatal("MCP scope check missing", rec.Code, rec.Body.String())
	}
}

type authenticatedTransport struct {
	base  http.RoundTripper
	token string
}

func (t authenticatedTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	copy := r.Clone(r.Context())
	copy.Host = "facet.example"
	copy.Header = copy.Header.Clone()
	copy.Header.Set("Authorization", "Bearer "+t.token)
	return t.base.RoundTrip(copy)
}
func TestRealMCPClientReadOnlyCatalogAndCall(t *testing.T) {
	s, token := serverFixture(t)
	httpServer := httptest.NewServer(s)
	defer httpServer.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "contract-test", Version: "1"}, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: httpServer.URL + "/mcp", HTTPClient: &http.Client{Transport: authenticatedTransport{http.DefaultTransport, token}}, DisableStandaloneSSE: true, MaxRetries: -1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	caps := session.InitializeResult().Capabilities
	if caps.Logging != nil || caps.Tools == nil || caps.Tools.ListChanged || caps.Resources != nil {
		t.Fatal("unexpected capabilities", caps)
	}
	tools, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(tools.Tools) != 7 {
		t.Fatal("unexpected tools", len(tools.Tools))
	}
	for _, tool := range tools.Tools {
		if _, ok := scopes[tool.Name]; !ok || tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Fatal("unapproved tool", tool.Name)
		}
	}
	empty, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "capabilities"})
	if err != nil || empty.IsError {
		t.Fatal("omitted arguments rejected", empty, err)
	}
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "record_get", Arguments: map[string]any{"id": ":navigation/interfaces/example"}})
	if err != nil || result.IsError {
		t.Fatalf("MCP read failed %+v %v", result, err)
	}
	raw, _ := json.Marshal(result.StructuredContent)
	if !bytes.Contains(raw, []byte("Example record")) {
		t.Fatal("record missing", string(raw))
	}
	result, err = session.CallTool(ctx, &mcp.CallToolParams{Name: "record_sections", Arguments: map[string]any{"id": "navigation/interfaces/example", "sections": []string{"missing"}}})
	if err != nil || !result.IsError {
		t.Fatalf("expected structured domain failure %+v %v", result, err)
	}
}
func TestBodyAndRateLimits(t *testing.T) {
	s, token := serverFixture(t)
	large := strings.Repeat(" ", 65537)
	rec := request(t, s, token, "POST", "/v1/search", large)
	if rec.Code != 413 {
		t.Fatal("body not bounded", rec.Code)
	}
	for i := 0; i < 10; i++ {
		rec = request(t, s, token, "GET", "/v1/records", "")
	}
	if rec.Code != 429 || rec.Header().Get("Retry-After") == "" {
		t.Fatal("rate limit not enforced", rec.Code)
	}
	for _, raw := range []string{`{"a":1,"a":2}`, `{"a":1,"A":2}`, `{"a":1} {}`, `{"a":`} {
		if _, err := strictJSON([]byte(raw)); err == nil {
			t.Fatal("strict JSON accepted", raw)
		}
	}
}

func TestRequestURIBoundary(t *testing.T) {
	s, _ := serverFixture(t)
	for _, size := range []int{8191, 8192, 8193} {
		path := "/healthz?padding=" + strings.Repeat("x", size-len("/healthz?padding="))
		req := httptest.NewRequest("GET", path, nil)
		req.Host = "facet.example"
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, req)
		want := 200
		if size > 8192 {
			want = 414
		}
		if rec.Code != want {
			t.Fatalf("URI length %d: got %d, want %d", size, rec.Code, want)
		}
	}
}

func TestGlobalInflightAdmission(t *testing.T) {
	s, token := serverFixture(t)
	if cap(s.inflight) != 16 {
		t.Fatal("inflight contract changed", cap(s.inflight))
	}
	for i := 0; i < cap(s.inflight); i++ {
		s.inflight <- struct{}{}
	}
	defer func() {
		for len(s.inflight) > 0 {
			<-s.inflight
		}
	}()
	denied := request(t, s, token, "GET", "/v1/capabilities", "")
	if denied.Code != 429 || !strings.Contains(denied.Body.String(), "concurrency_limited") {
		t.Fatal(denied.Code, denied.Body.String())
	}
	<-s.inflight
	if got := request(t, s, token, "GET", "/v1/capabilities", ""); got.Code != 200 {
		t.Fatal("released slot not usable", got.Code)
	}
}

func TestPreAuthenticationLimitAndPublicExemptions(t *testing.T) {
	s, _ := serverFixture(t)
	// Freeze refill while checking route dispatch; no clock-sensitive sleeps.
	s.sources.put(testClient, bucket{Tokens: 0, At: time.Now().Add(time.Hour)})
	denied := request(t, s, "", "GET", "/v1/capabilities", "")
	if denied.Code != 429 || !strings.Contains(denied.Body.String(), "rate_limited") {
		t.Fatal("limit must precede authentication", denied.Code, denied.Body.String())
	}
	s.config.OAuth = &OAuthConfig{Issuer: "https://issuer.example", ScopeMap: map[string]string{"read": RecordsScope}}
	for _, path := range []string{"/healthz", "/readyz", "/.well-known/oauth-protected-resource/mcp"} {
		if got := request(t, s, "", "GET", path, ""); got.Code != 200 {
			t.Fatal("public route consumed exhausted budget", path, got.Code)
		}
	}
	s.sources = newClientTable()
	if got := request(t, s, "", "GET", "/v1/capabilities", ""); got.Code != 401 {
		t.Fatal("authentication bypassed after reset", got.Code)
	}
}

// testClient is the peer address httptest.NewRequest gives every request.
const testClient = "192.0.2.1"

// requestFrom sends a request from the given client address.
func requestFrom(t *testing.T, s *Server, address, token, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest("GET", "https://facet.example"+path, nil)
	req.RemoteAddr = address + ":4242"
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	return rec
}

// Unauthenticated traffic from one address spends that address's budget only:
// a client elsewhere with a valid key is still served.
func TestUnauthenticatedFloodDoesNotStarveOtherClients(t *testing.T) {
	s, token := serverFixture(t)
	for i := 0; i < 500; i++ {
		requestFrom(t, s, "198.51.100.7", "", "/v1/capabilities")
	}
	flooded := requestFrom(t, s, "198.51.100.7", "", "/v1/capabilities")
	if flooded.Code != 429 {
		t.Fatal("the flooding address was never limited", flooded.Code)
	}
	if got := requestFrom(t, s, "203.0.113.9", token, "/v1/capabilities"); got.Code != 200 {
		t.Fatalf("a valid client elsewhere was refused after another address flooded: %d %s", got.Code, got.Body.String())
	}
}

// Unauthenticated requests from more distinct addresses than the server
// tracks neither lock out a new client nor cost a scan: the tables forget the
// oldest addresses instead of refusing new ones.
func TestDistinctAddressFloodDoesNotLockOutNewClients(t *testing.T) {
	s, token := serverFixture(t)
	for i := 0; i < trackedClients+10; i++ {
		requestFrom(t, s, fmt.Sprintf("10.%d.%d.%d", i>>16&255, i>>8&255, i&255), "facet_k_wrong", "/v1/capabilities")
		requestFrom(t, s, fmt.Sprintf("2001:db8:%x::1", i), "", "/v1/capabilities")
	}
	for name, table := range map[string]*clientTable{"sources": s.sources, "failures": s.failures} {
		if n := len(table.current) + len(table.previous); n > trackedClients {
			t.Fatalf("%s holds %d clients, more than %d", name, n, trackedClients)
		}
	}
	if got := requestFrom(t, s, "203.0.113.9", token, "/v1/capabilities"); got.Code != 200 {
		t.Fatalf("a new client with a valid key was refused after a distinct-address flood: %d %s", got.Code, got.Body.String())
	}
	if got := requestFrom(t, s, "2001:db8:ffff:1::7", token, "/v1/capabilities"); got.Code != 200 {
		t.Fatalf("a new IPv6 client with a valid key was refused: %d %s", got.Code, got.Body.String())
	}
}

// Addresses of one IPv6 /64 share one budget; IPv4 addresses do not.
func TestIPv6AddressesShareTheirSlash64Budget(t *testing.T) {
	s, _ := serverFixture(t)
	for i := 0; i < attemptBurst; i++ {
		requestFrom(t, s, fmt.Sprintf("2001:db8:1:2::%x", i+1), "", "/v1/capabilities")
	}
	if got := requestFrom(t, s, "2001:db8:1:2:ffff::1", "", "/v1/capabilities"); got.Code != 429 {
		t.Fatalf("a fresh address in an exhausted /64 was not limited: %d", got.Code)
	}
	if got := requestFrom(t, s, "2001:db8:1:3::1", "", "/v1/capabilities"); got.Code != 401 {
		t.Fatalf("the neighbouring /64 shared the exhausted budget: %d", got.Code)
	}
}

// Failed authentications have their own, smaller budget: an address that keeps
// failing is refused before its credentials are checked.
func TestFailedAuthenticationsAreBudgetedSeparately(t *testing.T) {
	s, _ := serverFixture(t)
	codes := map[int]int{}
	for i := 0; i < failureBurst+5; i++ {
		codes[requestFrom(t, s, "198.51.100.8", "facet_k_wrong", "/v1/capabilities").Code]++
	}
	if codes[401] != failureBurst || codes[429] != 5 {
		t.Fatalf("failed authentications were not budgeted: %v", codes)
	}
}

// One principal holds at most principalConcurrency of the shared slots, so it
// cannot take all of them from other principals.
func TestOnePrincipalCannotTakeEverySlot(t *testing.T) {
	s, _ := serverFixture(t)
	for i := 0; i < principalConcurrency; i++ {
		if !s.acquire("key:one") {
			t.Fatalf("slot %d refused below the per-principal cap", i)
		}
	}
	if s.acquire("key:one") {
		t.Fatal("a principal took more than its share of the processing slots")
	}
	if !s.acquire("key:two") {
		t.Fatal("another principal found no slot")
	}
	s.release("key:two", true)
	for i := 0; i < principalConcurrency; i++ {
		s.release("key:one", true)
	}
	if len(s.inflight) != 0 || len(s.active) != 0 {
		t.Fatalf("slots leaked: %d in flight, %v active", len(s.inflight), s.active)
	}
}

func TestMCPRejectsSessionTransports(t *testing.T) {
	s, token := serverFixture(t)
	for _, method := range []string{"GET", "DELETE"} {
		got := request(t, s, token, method, "/mcp", "")
		if got.Code != 405 || got.Header().Get("Allow") != "POST" {
			t.Fatal(method, got.Code, got.Header().Get("Allow"))
		}
	}
}
