package remote

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// largeCorpusServer publishes records whose summary and body have the given
// sizes in bytes.
func largeCorpusServer(t *testing.T, records, summaryBytes, bodyBytes int) (*Server, string) {
	t.Helper()
	root := t.TempDir()
	pub := Publication{SchemaVersion: 1}
	for i := range records {
		name := fmt.Sprintf("record-%02d.yaml", i)
		data := []byte(fmt.Sprintf("schema_version: '0.1'\nid: navigation/interfaces/large-%02d\nintent:\n  summary: %s\ncontract:\n  notes: %s\n", i, strings.Repeat("s", summaryBytes), strings.Repeat("b", bodyBytes)))
		if err := os.WriteFile(filepath.Join(root, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
		hash := sha256.Sum256(data)
		pub.Files = append(pub.Files, PublishedFile{Path: name, SHA256: hex.EncodeToString(hash[:]), Kind: "features"})
	}
	c, err := LoadCorpus(root, pub)
	if err != nil {
		t.Fatal(err)
	}
	token, key, err := GenerateKey([]string{RecordsScope, CodeScope, SearchScope}, []string{"rest", "mcp"}, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewServer(c, Config{Origin: "https://facet.example", Keys: []Key{key}, MCPKeys: true})
	if err != nil {
		t.Fatal(err)
	}
	return s, token
}

// allocated reports the bytes the heap handed out while f ran.
func allocated(f func()) uint64 {
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// A read whose response cannot fit its ceiling is refused before the response
// is built, on both transports: the refusal costs a fraction of the record.
func TestOversizedReadsAreRefusedBeforeTheyAreBuilt(t *testing.T) {
	const record = 3 << 20
	s, token := largeCorpusServer(t, 1, 2<<20, 1<<20)
	for _, tc := range []struct{ name, method, path, body string }{
		{"REST record", "GET", "/v1/record?id=navigation/interfaces/large-00", ""},
		{"REST list", "GET", "/v1/records", ""},
		{"MCP record", "POST", "/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"record_get","arguments":{"id":"navigation/interfaces/large-00"}}}`},
		{"MCP list", "POST", "/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"records_find","arguments":{}}}`},
	} {
		var body string
		used := allocated(func() {
			req := httptest.NewRequest(tc.method, "https://facet.example"+tc.path, strings.NewReader(tc.body))
			req.Header.Set("Authorization", "Bearer "+token)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Accept", "application/json, text/event-stream")
			rec := httptest.NewRecorder()
			s.ServeHTTP(rec, req)
			body = rec.Body.String()
		})
		if !strings.Contains(body, "response_too_large") {
			t.Fatalf("%s: not refused as too large: %.200s", tc.name, body)
		}
		if used > record/3 {
			t.Errorf("%s: refusing a %d-byte record allocated %d bytes", tc.name, record, used)
		}
	}
}

// A page whose summaries exceed the ceiling ends early with a cursor, and the
// cursor reaches every record.
func TestARecordPageEndsAtTheResponseCeiling(t *testing.T) {
	s, token := largeCorpusServer(t, 5, 300<<10, 0)
	seen := 0
	path := "/v1/records?limit=5"
	for page := 0; page < 5; page++ {
		rec := request(t, s, token, "GET", path, "")
		if rec.Code != 200 || rec.Body.Len() > ResponseBytes {
			t.Fatalf("page %d: %d, %d bytes: %.200s", page, rec.Code, rec.Body.Len(), rec.Body.String())
		}
		var list RecordList
		if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
			t.Fatal(err)
		}
		if len(list.Records) == 0 || len(list.Records) == 5 {
			t.Fatalf("page %d held %d records; the ceiling must end it early but not empty", page, len(list.Records))
		}
		seen += len(list.Records)
		if list.NextCursor == nil {
			break
		}
		path = "/v1/records?limit=5&cursor=" + url.QueryEscape(*list.NextCursor)
	}
	if seen != 5 {
		t.Fatalf("the cursors reached %d of 5 records", seen)
	}
}

func TestJSONStringSizeMatchesTheEncoder(t *testing.T) {
	for _, s := range []string{"", "plain", "quote \" and \\ slash", "<tag>&", "line\nfeed\ttab\r", "\x01\x1f\b\f", "é 世界", "  ", "bad \xff utf8"} {
		raw, _ := json.Marshal(s)
		if got := jsonStringSize(s); got < len(raw) {
			t.Errorf("jsonStringSize(%q) = %d, the encoder writes %d", s, got, len(raw))
		}
	}
}
