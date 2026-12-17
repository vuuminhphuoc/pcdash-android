package main

// "Let Claude control": an MCP endpoint served by the host app itself over Tailscale Funnel, so Claude's
// custom connectors (claude.ai, the Claude apps) can reach it from the internet at
// https://<host node>.ts.net/<secret>/mcp. The tools call the host's own API on 127.0.0.1:8091 with the
// token of the "Claude" device that the Java side adds, so every command goes through the same checks and
// command log as PCDash Remote.
//
// Java turns it on and off with PcnetMcpConfigure and reads it with PcnetMcpState. The Funnel listener opens
// when the tailnet reaches Running in host mode (or at once, if it is already running) and closes with Stop.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"tailscale.com/tsnet"
)

const mcpVersion = "1"

type mcpSettings struct {
	Enabled   bool
	Secret    string
	Token     string
	LocalPort int
}

var (
	mcpMu       sync.Mutex
	mcpCfg      mcpSettings
	mcpTailnet  *tsnet.Server // the host-mode tailnet server while it is Running
	mcpLn       net.Listener
	mcpHTTP     *http.Server
	mcpOpenedOn *tsnet.Server
	mcpStateStr = "off"
	mcpHost     = ""
	mcpErr      = ""
	mcpGen      = 0 // bumped on every change, so a slow start that lost the race closes itself

	// mcpListen is swapped out in tests.
	mcpListen = func(srv *tsnet.Server) (net.Listener, string, error) {
		domains := srv.CertDomains()
		if len(domains) == 0 {
			return nil, "", errors.New("HTTPS certificates are off for this tailnet: turn on HTTPS in the Tailscale admin console (DNS page)")
		}
		ln, err := srv.ListenFunnel("tcp", ":443", tsnet.FunnelOnly())
		if err != nil {
			return nil, "", explainFunnelError(err)
		}
		return ln, domains[0], nil
	}
)

func mcpLogf(format string, args ...any) {
	globalLogRing.append("mcp: " + fmt.Sprintf(format, args...))
}

func explainFunnelError(err error) error {
	msg := err.Error()
	low := strings.ToLower(msg)
	switch {
	case strings.Contains(low, "node attribute") || strings.Contains(low, "no-funnel") || strings.Contains(low, "not allowed for funnel"):
		return fmt.Errorf("Funnel is not allowed for this device: add the \"funnel\" node attribute in the Tailscale access controls (%s)", msg)
	case strings.Contains(low, "https must be enabled"):
		return fmt.Errorf("HTTPS certificates are off for this tailnet: turn on HTTPS in the Tailscale admin console (%s)", msg)
	}
	return err
}

// mcpHandler serves /<secret>/mcp (or /mcp with a Bearer secret); the secret and token are read per request.
var mcpHandler = sync.OnceValue(func() http.Handler {
	host := NewLoopbackHostClient(
		func() int { mcpMu.Lock(); defer mcpMu.Unlock(); return mcpCfg.LocalPort },
		func() string {
			mcpMu.Lock()
			defer mcpMu.Unlock()
			if !mcpCfg.Enabled {
				return ""
			}
			return mcpCfg.Token
		})
	bridge := NewBridge(host, mcpVersion, nil)
	if loc, err := time.LoadLocation("Asia/Ho_Chi_Minh"); err == nil {
		bridge.loc = loc
	}
	inner := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return bridge.NewServer() },
		&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	return newAuthGate(func() string {
		mcpMu.Lock()
		defer mcpMu.Unlock()
		if !mcpCfg.Enabled {
			return ""
		}
		return mcpCfg.Secret
	}, inner, nil)
})

// mcpConfigure stores the settings from Java and opens or closes the Funnel listener to match.
func mcpConfigure(s mcpSettings) error {
	if s.Enabled && (len(s.Secret) < 32 || s.Token == "") {
		return errors.New("secret and token are required")
	}
	if s.LocalPort <= 0 || s.LocalPort > 65535 {
		s.LocalPort = 8091
	}
	mcpMu.Lock()
	mcpCfg = s
	mcpMu.Unlock()
	mcpReconcile()
	return nil
}

// mcpOnTailnetUp is called when the host-mode tailnet reaches Running.
func mcpOnTailnetUp(srv *tsnet.Server) {
	mcpMu.Lock()
	mcpTailnet = srv
	mcpMu.Unlock()
	mcpReconcile()
}

// mcpOnTailnetDown is called from Stop (with lifecycleMu held; it only takes mcpMu).
func mcpOnTailnetDown() {
	mcpMu.Lock()
	mcpTailnet = nil
	closeMcpLocked()
	if mcpCfg.Enabled {
		mcpStateStr, mcpErr = "waiting", ""
	}
	mcpMu.Unlock()
}

func closeMcpLocked() {
	mcpGen++
	if mcpHTTP != nil {
		_ = mcpHTTP.Close()
	}
	if mcpLn != nil {
		_ = mcpLn.Close()
	}
	mcpHTTP, mcpLn, mcpOpenedOn = nil, nil, nil
	mcpHost = ""
}

func mcpReconcile() {
	mcpMu.Lock()
	if !mcpCfg.Enabled {
		closeMcpLocked()
		mcpStateStr, mcpErr = "off", ""
		mcpMu.Unlock()
		return
	}
	srv := mcpTailnet
	if srv == nil {
		closeMcpLocked()
		mcpStateStr, mcpErr = "waiting", ""
		mcpMu.Unlock()
		return
	}
	if mcpLn != nil && mcpOpenedOn == srv {
		mcpMu.Unlock() // already open; the new secret and token are read per request
		return
	}
	closeMcpLocked()
	gen := mcpGen
	mcpStateStr, mcpErr = "starting", ""
	mcpMu.Unlock()

	go func() {
		ln, host, err := mcpListen(srv)
		mcpMu.Lock()
		defer mcpMu.Unlock()
		if gen != mcpGen {
			if ln != nil {
				_ = ln.Close()
			}
			return
		}
		if err != nil {
			mcpStateStr, mcpErr = "error", err.Error()
			mcpLogf("funnel: %v", err)
			return
		}
		hs := &http.Server{Handler: mcpHandler(), ReadHeaderTimeout: 15 * time.Second,
			IdleTimeout: 2 * time.Minute}
		mcpLn, mcpHTTP, mcpOpenedOn = ln, hs, srv
		mcpHost = strings.TrimSuffix(host, ".")
		mcpStateStr, mcpErr = "on", ""
		mcpLogf("serving on funnel")
		go func() {
			err := hs.Serve(ln)
			if err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
				mcpMu.Lock()
				if mcpHTTP == hs {
					closeMcpLocked()
					mcpStateStr, mcpErr = "error", err.Error()
				}
				mcpMu.Unlock()
			}
		}()
	}()
}

type mcpStateInfo struct {
	State string `json:"state"` // off | waiting | starting | on | error
	Host  string `json:"host"`
	Error string `json:"error"`
}

func mcpStateJSON() string {
	mcpMu.Lock()
	info := mcpStateInfo{State: mcpStateStr, Host: mcpHost, Error: mcpErr}
	mcpMu.Unlock()
	b, _ := json.Marshal(info)
	return asciiJSON(b)
}

// mcpWaitState is for tests.
func mcpWaitState(ctx context.Context, want string) (mcpStateInfo, error) {
	for {
		var info mcpStateInfo
		_ = json.Unmarshal([]byte(mcpStateJSON()), &info)
		if info.State == want {
			return info, nil
		}
		select {
		case <-ctx.Done():
			return info, ctx.Err()
		case <-time.After(10 * time.Millisecond):
		}
	}
}
