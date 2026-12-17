package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const testSecret = "s3cr3t-test-value-not-real-aaaaaaaaaaaaaaaaaa"

// fakeAPI imitates the PCDash host's /v1 API.
type fakeAPI struct {
	mu      sync.Mutex
	online  bool
	posts   []string
	auth    []string
	wakeOn  int // status calls after a wake before the PC reports online
	stCalls int
}

func (f *fakeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.auth = append(f.auth, r.Header.Get("Authorization"))
	if r.Header.Get("Authorization") != "Bearer dev-token" {
		w.WriteHeader(401)
		_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	switch {
	case r.Method == "GET" && r.URL.Path == "/v1/pcs":
		_, _ = w.Write([]byte(`{"pcs":[{"id":"main","name":"PC"}]}`))
	case r.Method == "GET" && r.URL.Path == "/v1/status":
		f.stCalls++
		if f.wakeOn > 0 && len(f.posts) > 0 && f.stCalls >= f.wakeOn {
			f.online = true
		}
		if f.online {
			_, _ = w.Write([]byte(`{"online":true,"port":8799,"rtt_ms":4,"configured":true}`))
		} else {
			_, _ = w.Write([]byte(`{"online":false,"port":null,"rtt_ms":0,"configured":true}`))
		}
	case r.Method == "GET" && r.URL.Path == "/v1/metrics":
		_, _ = w.Write([]byte(`{"ts":1,"pc":{"online":true,"cpu":12},"phone":{"battery":{"percent":80,"charging":true,"tempC":31.5}}}`))
	case r.Method == "GET" && r.URL.Path == "/v1/history":
		_, _ = w.Write([]byte(`{"intervalMs":60000,"ts":[1765900000000,1765900060000,1765900120000,1765900180000],` +
			`"cpu":[10,20,30,null],"gpu":[0,0,50,40],"ram":[40,41,42,43],"down":[0,1000,2000,3000],"up":[1,1,1,1],` +
			`"cpuTemp":[null,null,null,null],"gpuTemp":[30,31,32,33],"online":[true,true,true,false]}`))
	case r.Method == "GET" && r.URL.Path == "/v1/quota":
		_, _ = w.Write([]byte(`{"refresh":"` + r.URL.Query().Get("refresh") + `"}`))
	case r.Method == "GET" && r.URL.Path == "/v1/log":
		_, _ = w.Write([]byte(`{"limit":"` + r.URL.Query().Get("limit") + `","entries":[]}`))
	case r.Method == "POST" && strings.HasPrefix(r.URL.Path, "/v1/"):
		a := strings.TrimPrefix(r.URL.Path, "/v1/")
		f.posts = append(f.posts, a+"?"+r.URL.RawQuery)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "action": a, "detail": "sent"})
	default:
		w.WriteHeader(404)
	}
}

func (f *fakeAPI) sent() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.posts...)
}

type rig struct {
	host   *fakeAPI
	bridge *Bridge
	url    string // the public MCP address, secret included
	base   string
	token  *atomicString
}

type atomicString struct {
	mu sync.Mutex
	v  string
}

func (a *atomicString) Get() string  { a.mu.Lock(); defer a.mu.Unlock(); return a.v }
func (a *atomicString) Set(v string) { a.mu.Lock(); a.v = v; a.mu.Unlock() }

func newRig(t *testing.T) *rig {
	t.Helper()
	fh := &fakeAPI{}
	hs := httptest.NewServer(fh)
	t.Cleanup(hs.Close)

	tok := &atomicString{v: "dev-token"}
	hc := &HostClient{httpClient: hs.Client(), base: func() string { return hs.URL }, token: tok.Get, language: "vi"}
	b := NewBridge(hc, "test", time.UTC)
	b.pollEvery = 10 * time.Millisecond
	b.cooldown = 0

	inner := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return b.NewServer() },
		&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	ms := httptest.NewServer(newAuthGate(func() string { return testSecret }, inner, nil))
	t.Cleanup(ms.Close)
	return &rig{host: fh, bridge: b, url: ms.URL + "/" + testSecret + "/mcp", base: ms.URL, token: tok}
}

func (r *rig) session(t *testing.T) *mcp.ClientSession {
	t.Helper()
	c := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	s, err := c.Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: r.url, MaxRetries: -1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func call(t *testing.T, s *mcp.ClientSession, name string, args map[string]any) (string, bool) {
	t.Helper()
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	var sb strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			sb.WriteString(tc.Text)
		}
	}
	return sb.String(), res.IsError
}

func TestToolsList(t *testing.T) {
	r := newRig(t)
	s := r.session(t)
	res, err := s.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"list_pcs", "pc_status", "get_metrics", "get_history", "get_quota", "get_command_log",
		"wake_pc", "sleep_pc", "lock_pc", "cancel_shutdown", "hibernate_pc", "sign_out_pc", "shutdown_pc", "restart_pc"}
	got := map[string]*mcp.Tool{}
	for _, tool := range res.Tools {
		got[tool.Name] = tool
	}
	if len(got) != len(want) {
		t.Fatalf("got %d tools, want %d", len(got), len(want))
	}
	for _, n := range want {
		if got[n] == nil {
			t.Errorf("missing tool %s", n)
		}
	}
	for _, n := range []string{"shutdown_pc", "restart_pc", "sign_out_pc", "hibernate_pc"} {
		a := got[n].Annotations
		if a == nil || a.DestructiveHint == nil || !*a.DestructiveHint {
			t.Errorf("%s should be marked destructive", n)
		}
	}
}

func TestDangerousNeedConfirm(t *testing.T) {
	r := newRig(t)
	s := r.session(t)
	for _, tc := range []struct{ tool, action string }{
		{"shutdown_pc", "shutdown"}, {"restart_pc", "restart"}, {"sign_out_pc", "logoff"}, {"hibernate_pc", "hibernate"},
	} {
		text, isErr := call(t, s, tc.tool, map[string]any{})
		if !isErr || !strings.Contains(text, "Not sent") {
			t.Errorf("%s without confirm: %q (isErr=%v)", tc.tool, text, isErr)
		}
		if n := len(r.host.sent()); n != 0 {
			t.Fatalf("%s without confirm sent %d commands", tc.tool, n)
		}
		_, _ = call(t, s, tc.tool, map[string]any{"confirm": false})
		if n := len(r.host.sent()); n != 0 {
			t.Fatalf("%s with confirm=false sent a command", tc.tool)
		}
	}
	text, isErr := call(t, s, "shutdown_pc", map[string]any{"confirm": true})
	if isErr || !strings.Contains(text, "Sent shutdown") {
		t.Fatalf("shutdown with confirm: %q", text)
	}
	if got := r.host.sent(); len(got) != 1 || !strings.HasPrefix(got[0], "shutdown") {
		t.Fatalf("posts = %v", got)
	}
}

func TestSimpleCommandsAndPC(t *testing.T) {
	r := newRig(t)
	s := r.session(t)
	call(t, s, "sleep_pc", map[string]any{"pc": "main"})
	call(t, s, "lock_pc", nil)
	call(t, s, "cancel_shutdown", nil)
	got := r.host.sent()
	want := []string{"sleep?pc=main", "lock?", "abort?"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("posts = %v, want %v", got, want)
	}
	text, isErr := call(t, s, "sleep_pc", map[string]any{"pc": "../x"})
	if !isErr {
		t.Fatalf("bad pc id accepted: %q", text)
	}
}

func TestWakePollsUntilOnline(t *testing.T) {
	r := newRig(t)
	r.host.wakeOn = 3
	s := r.session(t)
	text, isErr := call(t, s, "wake_pc", map[string]any{"wait_seconds": 5})
	if isErr || !strings.Contains(text, "is ON") {
		t.Fatalf("wake: %q", text)
	}
	if got := r.host.sent(); len(got) != 1 || !strings.HasPrefix(got[0], "wake") {
		t.Fatalf("posts = %v", got)
	}
	// Already on: nothing more is sent.
	text, _ = call(t, s, "wake_pc", nil)
	if !strings.Contains(text, "already on") || len(r.host.sent()) != 1 {
		t.Fatalf("second wake: %q, posts %v", text, r.host.sent())
	}
}

func TestWakeNoWait(t *testing.T) {
	r := newRig(t)
	s := r.session(t)
	text, _ := call(t, s, "wake_pc", map[string]any{"wait_seconds": 0})
	if !strings.Contains(text, "Wake-on-LAN sent") || len(r.host.sent()) != 1 {
		t.Fatalf("wake: %q", text)
	}
}

func TestCooldown(t *testing.T) {
	r := newRig(t)
	r.bridge.cooldown = time.Minute
	s := r.session(t)
	call(t, s, "sleep_pc", nil)
	text, _ := call(t, s, "sleep_pc", nil)
	if !strings.Contains(text, "already sent") || len(r.host.sent()) != 1 {
		t.Fatalf("second sleep: %q, posts %v", text, r.host.sent())
	}
}

func TestReadTools(t *testing.T) {
	r := newRig(t)
	s := r.session(t)
	if text, _ := call(t, s, "pc_status", nil); !strings.Contains(text, "OFF") {
		t.Errorf("status: %q", text)
	}
	if text, _ := call(t, s, "get_metrics", nil); !strings.Contains(text, `"tempC": 31.5`) {
		t.Errorf("metrics: %q", text)
	}
	if text, _ := call(t, s, "get_quota", map[string]any{"refresh": true}); !strings.Contains(text, `"refresh": "1"`) {
		t.Errorf("quota: %q", text)
	}
	if text, _ := call(t, s, "get_command_log", map[string]any{"limit": 999}); !strings.Contains(text, `"limit": "200"`) {
		t.Errorf("log: %q", text)
	}
	if text, _ := call(t, s, "list_pcs", nil); !strings.Contains(text, `"main"`) {
		t.Errorf("pcs: %q", text)
	}
	text, _ := call(t, s, "get_history", map[string]any{"minutes": 60})
	for _, want := range []string{
		"4 samples",
		"PC on: 3 of 4 samples (75%)",
		"CPU: min 10.0, avg 20.0, max 30.0, latest 30.0 %",
		"GPU: min 0.0, avg 22.5, max 50.0, latest 40.0 %",
		"CPU temp: no data",
		"Network down: min 0.0, avg 1500, max 3000, latest 3000 B/s",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("history missing %q in:\n%s", want, text)
		}
	}
	for _, a := range r.host.auth {
		if a != "Bearer dev-token" {
			t.Fatalf("host got auth %q", a)
		}
	}
	if len(r.host.sent()) != 0 {
		t.Fatalf("read tools sent commands: %v", r.host.sent())
	}
}

func TestGateRejects(t *testing.T) {
	r := newRig(t)
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	for _, tc := range []struct {
		path, auth string
	}{
		{"/mcp", ""},
		{"/mcp", "Bearer wrong"},
		{"/wrong/mcp", ""},
		{"/" + testSecret + "x/mcp", ""},
		{"/" + testSecret, ""},
		{"/" + testSecret + "/mcp/extra", ""},
		{"/", ""},
	} {
		req, _ := http.NewRequest("POST", r.base+tc.path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if tc.auth != "" {
			req.Header.Set("Authorization", tc.auth)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 404 {
			t.Errorf("%s auth=%q: status %d, want 404", tc.path, tc.auth, resp.StatusCode)
		}
	}
}

func TestGateBearer(t *testing.T) {
	r := newRig(t)
	c := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	hc := &http.Client{Transport: bearer{testSecret}}
	s, err := c.Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: r.base + "/mcp", HTTPClient: hc, MaxRetries: -1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.ListTools(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
}

type bearer struct{ tok string }

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.tok)
	return http.DefaultTransport.RoundTrip(r)
}

func TestLockout(t *testing.T) {
	g := newAuthGate(func() string { return testSecret }, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}), nil)
	now := time.Unix(1000, 0)
	g.now = func() time.Time { return now }
	do := func(path string) int {
		req := httptest.NewRequest("POST", path, nil)
		req.RemoteAddr = "203.0.113.5:1234"
		w := httptest.NewRecorder()
		g.ServeHTTP(w, req)
		return w.Code
	}
	if do("/"+testSecret+"/mcp") != 200 {
		t.Fatal("right secret refused")
	}
	for i := 0; i < maxFailures; i++ {
		do("/nope/mcp")
	}
	if do("/"+testSecret+"/mcp") != 404 {
		t.Fatal("locked-out address still let in")
	}
	now = now.Add(lockoutPeriod + time.Second)
	if do("/"+testSecret+"/mcp") != 200 {
		t.Fatal("lockout did not end")
	}
}

func TestAllowList(t *testing.T) {
	g := newAuthGate(func() string { return testSecret }, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}), anthropicEgress())
	for ip, want := range map[string]int{"160.79.104.10": 200, "160.79.111.255": 200, "203.0.113.5": 404} {
		req := httptest.NewRequest("POST", "/"+testSecret+"/mcp", nil)
		req.RemoteAddr = ip + ":443"
		w := httptest.NewRecorder()
		g.ServeHTTP(w, req)
		if w.Code != want {
			t.Errorf("%s: %d, want %d", ip, w.Code, want)
		}
	}
}

func TestHostUnauthorized(t *testing.T) {
	r := newRig(t)
	r.token.Set("revoked")
	s := r.session(t)
	text, isErr := call(t, s, "pc_status", nil)
	if !isErr {
		t.Fatalf("revoked token not reported: %q", text)
	}
	t.Log(text)
}
