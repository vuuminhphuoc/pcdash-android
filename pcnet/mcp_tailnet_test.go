package main

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"tailscale.com/tailcfg"
)

// TestMcpOpensFunnelWhenHostRuns brings a real host-mode node up against the test control server, with
// "Let Claude control" turned on before Begin (as the app does at service start), and checks that the
// Funnel listener opens once the node runs, that Stop closes it, and that a node without the funnel
// attribute reports why.
func TestMcpOpensFunnelWhenHostRuns(t *testing.T) {
	for _, tc := range []struct {
		name      string
		caps      tailcfg.NodeCapMap
		wantState string
		wantErr   string
	}{
		{"allowed", tailcfg.NodeCapMap{tailcfg.CapabilityHTTPS: nil, tailcfg.NodeAttrFunnel: nil,
			"https://tailscale.com/cap/funnel-ports?ports=443,8443,10000": nil}, "on", ""},
		{"no funnel attribute", tailcfg.NodeCapMap{tailcfg.CapabilityHTTPS: nil}, "error", "Funnel is not allowed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			control, ts := newTestControlServer(t)
			control.DNSConfig.CertDomains = []string{"pcdash-host.tail-scale.ts.net"}
			caps := tc.caps
			control.DefaultNodeCapabilities = &caps

			if err := mcpConfigure(mcpSettings{Enabled: true, Secret: testSecret, Token: "dev-token", LocalPort: 1}); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = mcpConfigure(mcpSettings{}) })

			localLn, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer localLn.Close()
			if err := Begin(BeginConfig{StateDir: t.TempDir(), Hostname: "pcdash-host", Mode: ModeHostListen,
				HostPort: 8091, LocalPort: localLn.Addr().(*net.TCPAddr).Port, ControlURL: ts.URL}); err != nil {
				t.Fatal(err)
			}
			stopped := false
			t.Cleanup(func() {
				if !stopped {
					Stop()
				}
			})

			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			info, err := mcpWaitState(ctx, tc.wantState)
			if err != nil {
				t.Fatalf("want %s, got %s", tc.wantState, mcpStateJSON())
			}
			if tc.wantErr != "" && !strings.Contains(info.Error, tc.wantErr) {
				t.Fatalf("error %q, want %q", info.Error, tc.wantErr)
			}
			if tc.wantState == "on" && info.Host != "pcdash-host.tail-scale.ts.net" {
				t.Fatalf("host %q", info.Host)
			}

			if err := Stop(); err != nil {
				t.Logf("stop: %v", err)
			}
			stopped = true
			if _, err := mcpWaitState(ctx, "waiting"); err != nil {
				t.Fatalf("after Stop: %s", mcpStateJSON())
			}
		})
	}
}
