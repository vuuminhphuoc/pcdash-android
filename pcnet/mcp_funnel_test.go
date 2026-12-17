package main

import (
	"context"
	"net"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"tailscale.com/tsnet"
)

// TestMcpLifecycle runs the real handler that the Funnel listener serves, with the listener swapped for a
// loopback one, against a fake host API on 127.0.0.1: off -> waiting -> on -> rotate -> off.
func TestMcpLifecycle(t *testing.T) {
	fh := &fakeAPI{}
	api := httptest.NewServer(fh)
	defer api.Close()
	u, _ := url.Parse(api.URL)
	port, _ := strconv.Atoi(u.Port())

	var opened []net.Listener
	saved := mcpListen
	mcpListen = func(*tsnet.Server) (net.Listener, string, error) {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		opened = append(opened, ln)
		return ln, "pcdash-host.tail1234.ts.net.", err
	}
	defer func() {
		mcpListen = saved
		_ = mcpConfigure(mcpSettings{})
		mcpOnTailnetDown()
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := mcpConfigure(mcpSettings{Enabled: true, Secret: "short", Token: "dev-token"}); err == nil {
		t.Fatal("short secret accepted")
	}
	if err := mcpConfigure(mcpSettings{Enabled: true, Secret: testSecret, Token: "dev-token", LocalPort: port}); err != nil {
		t.Fatal(err)
	}
	if _, err := mcpWaitState(ctx, "waiting"); err != nil {
		t.Fatal("not waiting for the tailnet: ", mcpStateJSON())
	}
	fakeSrv := &tsnet.Server{}
	mcpOnTailnetUp(fakeSrv)
	info, err := mcpWaitState(ctx, "on")
	if err != nil {
		t.Fatal("not on: ", mcpStateJSON())
	}
	if info.Host != "pcdash-host.tail1234.ts.net" {
		t.Fatalf("host %q", info.Host)
	}
	base := "http://" + opened[0].Addr().String()

	connect := func(secret string) (*mcp.ClientSession, error) {
		c := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
		return c.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: base + "/" + secret + "/mcp", MaxRetries: -1}, nil)
	}
	s, err := connect(testSecret)
	if err != nil {
		t.Fatal(err)
	}
	text, isErr := call(t, s, "pc_status", nil)
	if isErr || !strings.Contains(strings.ToLower(text), "off") {
		t.Fatalf("pc_status through the loopback API: %q", text)
	}
	s.Close()

	// Rotating the secret keeps the listener and refuses the old address.
	newSecret := strings.Repeat("n", 43)
	if err := mcpConfigure(mcpSettings{Enabled: true, Secret: newSecret, Token: "dev-token", LocalPort: port}); err != nil {
		t.Fatal(err)
	}
	if len(opened) != 1 {
		t.Fatalf("listener reopened on rotate: %d", len(opened))
	}
	if s, err := connect(testSecret); err == nil {
		s.Close()
		t.Fatal("old secret still works")
	}
	if s, err := connect(newSecret); err != nil {
		t.Fatal(err)
	} else {
		s.Close()
	}

	// Turning it off closes the listener.
	if err := mcpConfigure(mcpSettings{}); err != nil {
		t.Fatal(err)
	}
	if _, err := mcpWaitState(ctx, "off"); err != nil {
		t.Fatal(mcpStateJSON())
	}
	if c, err := net.DialTimeout("tcp", opened[0].Addr().String(), time.Second); err == nil {
		c.Close()
		t.Fatal("listener still open after off")
	}

	// On again while the tailnet is up opens a new listener; tailnet down closes it and waits.
	if err := mcpConfigure(mcpSettings{Enabled: true, Secret: newSecret, Token: "dev-token", LocalPort: port}); err != nil {
		t.Fatal(err)
	}
	if _, err := mcpWaitState(ctx, "on"); err != nil {
		t.Fatal(mcpStateJSON())
	}
	mcpOnTailnetDown()
	if _, err := mcpWaitState(ctx, "waiting"); err != nil {
		t.Fatal(mcpStateJSON())
	}
}

func TestMcpListenError(t *testing.T) {
	saved := mcpListen
	mcpListen = func(*tsnet.Server) (net.Listener, string, error) {
		return nil, "", explainFunnelError(errString("Funnel not available; HTTPS must be enabled. See https://tailscale.com/s/https."))
	}
	defer func() {
		mcpListen = saved
		_ = mcpConfigure(mcpSettings{})
		mcpOnTailnetDown()
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = mcpConfigure(mcpSettings{Enabled: true, Secret: testSecret, Token: "t"})
	mcpOnTailnetUp(&tsnet.Server{})
	info, err := mcpWaitState(ctx, "error")
	if err != nil || !strings.Contains(info.Error, "HTTPS") {
		t.Fatalf("%v %+v", err, info)
	}
}

type errString string

func (e errString) Error() string { return string(e) }

func TestExplainFunnelError(t *testing.T) {
	for in, want := range map[string]string{
		"Funnel not available; HTTPS must be enabled. See https://tailscale.com/s/https.":                 "HTTPS certificates are off",
		"Funnel not available; \"funnel\" node attribute not set. See https://tailscale.com/s/no-funnel.": "Funnel is not allowed",
		"port 443 is not allowed for funnel; allowed ports are: 8443":                                     "Funnel is not allowed",
		"something else": "something else",
	} {
		if got := explainFunnelError(errString(in)).Error(); !strings.HasPrefix(got, want) {
			t.Errorf("%q -> %q, want prefix %q", in, got, want)
		}
	}
}
