package main

// The MCP server: one tool per button and screen of PCDash Remote (Control, Monitor, Quota, Log).
// Power-off style commands need confirm=true, so a misheard request cannot turn the PC off.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const serverInstructions = `Controls the user's home Windows PC through PCDash (an old Android phone at home that relays ` +
	`Wake-on-LAN and talks to the PcAgent service on the PC). Use wake_pc to turn the PC on. ` +
	`hibernate_pc, sign_out_pc, shutdown_pc and restart_pc need confirm=true, and only after the user has clearly ` +
	`asked for that exact command in this conversation; if not, ask them first. ` +
	`With several PCs, call list_pcs and pass the pc id; without one, the first PC is used.`

// Bridge holds what the tools need.
type Bridge struct {
	host    *HostClient
	version string
	loc     *time.Location

	// pollEvery and the cooldown are shortened in tests.
	pollEvery time.Duration
	cooldown  time.Duration

	mu       sync.Mutex
	lastSent map[string]time.Time
}

func NewBridge(host *HostClient, version string, loc *time.Location) *Bridge {
	if loc == nil {
		loc = time.UTC
	}
	return &Bridge{host: host, version: version, loc: loc, pollEvery: 3 * time.Second,
		cooldown: 8 * time.Second, lastSent: map[string]time.Time{}}
}

func textResult(s string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}}
}

func errResult(err error) *mcp.CallToolResult {
	r := textResult("Error: " + err.Error())
	r.IsError = true
	return r
}

// jsonText re-indents the host's JSON so it reads well; anything else is passed as is.
func jsonText(b []byte) string {
	var out bytes.Buffer
	if json.Indent(&out, b, "", " ") == nil {
		return out.String()
	}
	return string(b)
}

func boolPtr(b bool) *bool { return &b }

// Inputs.

type PCInput struct {
	PC string `json:"pc,omitempty" jsonschema:"PC id from list_pcs; leave out for the first (or only) PC"`
}

type WakeInput struct {
	PC          string `json:"pc,omitempty" jsonschema:"PC id from list_pcs; leave out for the first (or only) PC"`
	WaitSeconds *int   `json:"wait_seconds,omitempty" jsonschema:"how long to wait for the PC to come online, 0 to 120 seconds (default 60; 0 returns right after the packet is sent)"`
}

type ConfirmInput struct {
	PC      string `json:"pc,omitempty" jsonschema:"PC id from list_pcs; leave out for the first (or only) PC"`
	Confirm bool   `json:"confirm,omitempty" jsonschema:"must be true, set only after the user explicitly asked for this exact command in this conversation"`
}

type HistoryInput struct {
	PC      string `json:"pc,omitempty" jsonschema:"PC id from list_pcs; leave out for the first (or only) PC"`
	Minutes int    `json:"minutes,omitempty" jsonschema:"window in minutes, 1 to 360 (default 60; the app shows 60 and 360)"`
}

type QuotaInput struct {
	PC      string `json:"pc,omitempty" jsonschema:"PC id from list_pcs; leave out for the first (or only) PC"`
	Refresh bool   `json:"refresh,omitempty" jsonschema:"ask the PC to read the quota again now instead of the cached value"`
}

type LogInput struct {
	Limit int `json:"limit,omitempty" jsonschema:"number of newest entries, 1 to 200 (default 20)"`
}

// NewServer builds a fresh MCP server; the HTTP handler is stateless, so this runs per request.
func (b *Bridge) NewServer() *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "pcdash-host", Title: "PCDash", Version: b.version},
		&mcp.ServerOptions{Instructions: serverInstructions})

	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: boolPtr(false)}

	mcp.AddTool(s, &mcp.Tool{Name: "list_pcs", Title: "List PCs",
		Description: "Lists the PCs set up on the PCDash host, with their ids and whether each is on.",
		Annotations: readOnly}, b.listPCs)
	mcp.AddTool(s, &mcp.Tool{Name: "pc_status", Title: "Is the PC on?",
		Description: "Checks whether the PC answers on the home network right now (on, or off / asleep).",
		Annotations: readOnly}, b.pcStatus)
	mcp.AddTool(s, &mcp.Tool{Name: "get_metrics", Title: "Live metrics",
		Description: "Live numbers from the Monitor tab: the PC's CPU, GPU, RAM, disks, network, temperatures and uptime " +
			"(when it is on), and the home phone's battery, battery temperature, RAM, storage, network, Tailscale state and uptime.",
		Annotations: readOnly}, b.getMetrics)
	mcp.AddTool(s, &mcp.Tool{Name: "get_history", Title: "Metrics history",
		Description: "Summary of the Monitor charts over a window (up to 6 hours): min, average, max and latest of CPU, GPU, RAM, " +
			"network and temperatures, and how much of the time the PC was on.",
		Annotations: readOnly}, b.getHistory)
	mcp.AddTool(s, &mcp.Tool{Name: "get_quota", Title: "AI quota",
		Description: "The Quota tab: usage and limits of AI services read on the PC (through omp), if set up.",
		Annotations: readOnly}, b.getQuota)
	mcp.AddTool(s, &mcp.Tool{Name: "get_command_log", Title: "Command log",
		Description: "The Log tab: recent power commands with time, device and result.",
		Annotations: readOnly}, b.getLog)

	mcp.AddTool(s, &mcp.Tool{Name: "wake_pc", Title: "Turn on / wake the PC",
		Description: "Turns the PC on or wakes it from sleep or hibernate (Wake-on-LAN sent by the home phone), then waits " +
			"until it is online. Does nothing if the PC is already on.",
		Annotations: &mcp.ToolAnnotations{IdempotentHint: true, DestructiveHint: boolPtr(false), OpenWorldHint: boolPtr(false)}}, b.wake)
	mcp.AddTool(s, &mcp.Tool{Name: "sleep_pc", Title: "Sleep",
		Description: "Puts the PC to sleep. wake_pc wakes it again.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: boolPtr(false), OpenWorldHint: boolPtr(false)}}, b.simple("sleep"))
	mcp.AddTool(s, &mcp.Tool{Name: "lock_pc", Title: "Lock",
		Description: "Locks the Windows session on the PC.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: boolPtr(false), IdempotentHint: true, OpenWorldHint: boolPtr(false)}}, b.simple("lock"))
	mcp.AddTool(s, &mcp.Tool{Name: "cancel_shutdown", Title: "Cancel shutdown",
		Description: "Cancels a pending shutdown or restart on the PC (Windows shutdown /a).",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: boolPtr(false), IdempotentHint: true, OpenWorldHint: boolPtr(false)}}, b.simple("abort"))

	danger := &mcp.ToolAnnotations{DestructiveHint: boolPtr(true), OpenWorldHint: boolPtr(false)}
	mcp.AddTool(s, &mcp.Tool{Name: "hibernate_pc", Title: "Hibernate",
		Description: "Hibernates the PC. Needs confirm=true, set only after the user explicitly asked to hibernate.",
		Annotations: danger}, b.confirmed("hibernate", "hibernate"))
	mcp.AddTool(s, &mcp.Tool{Name: "sign_out_pc", Title: "Sign out",
		Description: "Signs the user out of Windows on the PC; unsaved work in open apps can be lost. Needs confirm=true, " +
			"set only after the user explicitly asked to sign out.",
		Annotations: danger}, b.confirmed("logoff", "sign out"))
	mcp.AddTool(s, &mcp.Tool{Name: "shutdown_pc", Title: "Shut down",
		Description: "Shuts the PC down; unsaved work can be lost. cancel_shutdown can stop it in the first moments. " +
			"Needs confirm=true, set only after the user explicitly asked to shut down.",
		Annotations: danger}, b.confirmed("shutdown", "shut down"))
	mcp.AddTool(s, &mcp.Tool{Name: "restart_pc", Title: "Restart",
		Description: "Restarts the PC; unsaved work can be lost. Needs confirm=true, set only after the user explicitly asked to restart.",
		Annotations: danger}, b.confirmed("restart", "restart"))
	return s
}

// Read-only tools.

func (b *Bridge) listPCs(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
	body, err := b.host.PCs(ctx)
	if err != nil {
		if he, ok := err.(*HostError); ok && he.Status == 404 {
			return textResult("The host has a single PC (no list). Leave pc out."), nil, nil
		}
		return errResult(err), nil, nil
	}
	return textResult(jsonText(body)), nil, nil
}

func (b *Bridge) pcStatus(ctx context.Context, _ *mcp.CallToolRequest, in PCInput) (*mcp.CallToolResult, any, error) {
	st, _, err := b.host.Status(ctx, in.PC)
	if err != nil {
		return errResult(err), nil, nil
	}
	return textResult(describeStatus(st)), nil, nil
}

func describeStatus(st *PCStatus) string {
	switch {
	case !st.Configured:
		return "The PC is not set up on the PCDash host yet (PC settings on the home phone)."
	case st.Online:
		return fmt.Sprintf("The PC is ON (answered on port %d in %d ms).", derefInt(st.Port), st.RTTMs)
	default:
		return "The PC is OFF, asleep or not answering on the home network."
	}
}

func derefInt(p *int) int {
	if p == nil {
		return 0
	}
	return *p
}

func (b *Bridge) getMetrics(ctx context.Context, _ *mcp.CallToolRequest, in PCInput) (*mcp.CallToolResult, any, error) {
	body, err := b.host.Metrics(ctx, in.PC)
	if err != nil {
		return errResult(err), nil, nil
	}
	return textResult("Live metrics (pc = PC, phone = the home phone; pc.online=false means the PC is off or not answering; " +
		"net values are bytes per second):\n" + jsonText(body)), nil, nil
}

func (b *Bridge) getHistory(ctx context.Context, _ *mcp.CallToolRequest, in HistoryInput) (*mcp.CallToolResult, any, error) {
	m := in.Minutes
	if m <= 0 {
		m = 60
	}
	if m > 360 {
		m = 360
	}
	body, err := b.host.History(ctx, in.PC, m)
	if err != nil {
		return errResult(err), nil, nil
	}
	return textResult(summarizeHistory(body, m, b.loc)), nil, nil
}

func (b *Bridge) getQuota(ctx context.Context, _ *mcp.CallToolRequest, in QuotaInput) (*mcp.CallToolResult, any, error) {
	body, err := b.host.Quota(ctx, in.PC, in.Refresh)
	if err != nil {
		return errResult(err), nil, nil
	}
	return textResult(jsonText(body)), nil, nil
}

func (b *Bridge) getLog(ctx context.Context, _ *mcp.CallToolRequest, in LogInput) (*mcp.CallToolResult, any, error) {
	n := in.Limit
	if n <= 0 {
		n = 20
	}
	if n > 200 {
		n = 200
	}
	body, err := b.host.Log(ctx, n)
	if err != nil {
		return errResult(err), nil, nil
	}
	return textResult("Command log, newest first (ts is milliseconds since 1970, UTC):\n" + jsonText(body)), nil, nil
}

// Power commands.

// tooSoon stops the same command from going out twice within the cooldown, as when a client retries.
func (b *Bridge) tooSoon(key string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := time.Now()
	if t, ok := b.lastSent[key]; ok && now.Sub(t) < b.cooldown {
		return true
	}
	b.lastSent[key] = now
	return false
}

func (b *Bridge) send(ctx context.Context, pc, action string) (*mcp.CallToolResult, bool) {
	if b.tooSoon(action + "|" + pc) {
		return textResult(fmt.Sprintf("Not sent: %s was already sent a few seconds ago. Check pc_status or the log before sending it again.", action)), false
	}
	mcpLogf("command %s pc=%q", action, pc)
	r, err := b.host.Action(ctx, pc, action)
	if err != nil {
		return errResult(err), false
	}
	if !r.OK {
		return errResult(fmt.Errorf("the host could not %s: %s", action, r.Detail)), false
	}
	return nil, true
}

func (b *Bridge) simple(action string) mcp.ToolHandlerFor[PCInput, any] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in PCInput) (*mcp.CallToolResult, any, error) {
		if res, ok := b.send(ctx, in.PC, action); !ok {
			return res, nil, nil
		}
		return textResult(fmt.Sprintf("Sent %s to the PC.", action)), nil, nil
	}
}

func (b *Bridge) confirmed(action, words string) mcp.ToolHandlerFor[ConfirmInput, any] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in ConfirmInput) (*mcp.CallToolResult, any, error) {
		if !in.Confirm {
			r := textResult(fmt.Sprintf("Not sent. To %s the PC, ask the user to confirm, then call this tool again with confirm=true.", words))
			r.IsError = true
			return r, nil, nil
		}
		if res, ok := b.send(ctx, in.PC, action); !ok {
			return res, nil, nil
		}
		return textResult(fmt.Sprintf("Sent %s to the PC.", action)), nil, nil
	}
}

func (b *Bridge) wake(ctx context.Context, _ *mcp.CallToolRequest, in WakeInput) (*mcp.CallToolResult, any, error) {
	wait := 60
	if in.WaitSeconds != nil {
		wait = *in.WaitSeconds
	}
	if wait < 0 {
		wait = 0
	}
	if wait > 120 {
		wait = 120
	}
	if st, _, err := b.host.Status(ctx, in.PC); err == nil && st.Configured && st.Online {
		return textResult("The PC is already on. Nothing was sent."), nil, nil
	} else if err != nil {
		return errResult(err), nil, nil
	}
	if res, ok := b.send(ctx, in.PC, "wake"); !ok {
		return res, nil, nil
	}
	if wait == 0 {
		return textResult("Wake-on-LAN sent. The PC usually needs 20 to 60 seconds to come up; check with pc_status."), nil, nil
	}
	start := time.Now()
	deadline := start.Add(time.Duration(wait) * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return textResult("Wake-on-LAN sent; stopped waiting. Check with pc_status."), nil, nil
		case <-time.After(b.pollEvery):
		}
		st, _, err := b.host.Status(ctx, in.PC)
		if err == nil && st.Online {
			return textResult(fmt.Sprintf("Wake-on-LAN sent. The PC is ON (online after about %d s).",
				int(time.Since(start).Round(time.Second)/time.Second))), nil, nil
		}
	}
	return textResult(fmt.Sprintf("Wake-on-LAN sent, but the PC did not answer within %d s. It may still be starting; "+
		"check with pc_status in a minute. If it never comes up, Wake-on-LAN may be off in the BIOS or the network adapter.", wait)), nil, nil
}

// History summary.

type seriesStat struct {
	n                     int
	min, max, sum, latest float64
}

func (s *seriesStat) add(v float64) {
	if s.n == 0 || v < s.min {
		s.min = v
	}
	if s.n == 0 || v > s.max {
		s.max = v
	}
	s.sum += v
	s.latest = v
	s.n++
}

func summarizeHistory(body []byte, minutes int, loc *time.Location) string {
	var h map[string]json.RawMessage
	if err := json.Unmarshal(body, &h); err != nil {
		return "History (raw):\n" + jsonText(body)
	}
	var ts []float64
	_ = json.Unmarshal(h["ts"], &ts)
	var sb strings.Builder
	fmt.Fprintf(&sb, "History of the last %d minutes", minutes)
	if len(ts) > 0 {
		from := time.UnixMilli(int64(ts[0])).In(loc)
		to := time.UnixMilli(int64(ts[len(ts)-1])).In(loc)
		fmt.Fprintf(&sb, " (%d samples, %s to %s %s)", len(ts), from.Format("15:04"), to.Format("15:04"), loc.String())
	}
	sb.WriteString(":\n")
	if len(ts) == 0 {
		sb.WriteString("No samples yet.\n")
		return sb.String()
	}
	var online []any
	if json.Unmarshal(h["online"], &online) == nil && len(online) > 0 {
		on := 0
		for _, v := range online {
			if bv, ok := v.(bool); ok && bv {
				on++
			} else if fv, ok := v.(float64); ok && fv > 0 {
				on++
			}
		}
		fmt.Fprintf(&sb, "- PC on: %d of %d samples (%.0f%%)\n", on, len(online), 100*float64(on)/float64(len(online)))
	}
	series := []struct{ key, label, unit string }{
		{"cpu", "CPU", "%"}, {"gpu", "GPU", "%"}, {"ram", "RAM", "%"},
		{"cpuTemp", "CPU temp", "°C"}, {"gpuTemp", "GPU temp", "°C"},
		{"down", "Network down", "B/s"}, {"up", "Network up", "B/s"},
	}
	for _, s := range series {
		var vals []*float64
		if json.Unmarshal(h[s.key], &vals) != nil {
			continue
		}
		var st seriesStat
		for _, v := range vals {
			if v != nil && !math.IsNaN(*v) && *v >= 0 {
				st.add(*v)
			}
		}
		if st.n == 0 {
			fmt.Fprintf(&sb, "- %s: no data (PC off or sensor missing)\n", s.label)
			continue
		}
		fmt.Fprintf(&sb, "- %s: min %s, avg %s, max %s, latest %s %s\n", s.label,
			num(st.min), num(st.sum/float64(st.n)), num(st.max), num(st.latest), s.unit)
	}
	return sb.String()
}

func num(v float64) string {
	if v >= 100 {
		return fmt.Sprintf("%.0f", v)
	}
	return fmt.Sprintf("%.1f", v)
}
