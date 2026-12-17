# Let Claude control the PC

The PCDash host app (1.31 and later) can open a private address so that Claude sends commands to the PC through the home phone. Claude can do what PCDash Remote does: turn the PC on (Wake-on-LAN), sleep, hibernate, lock, sign out, shut down, restart, cancel a shutdown, and read the metrics, history, quota and command log. No Termux and no separate server. Vietnamese: [claude.vi.md](claude.vi.md).

## Setup (3 steps)

1. **Tailscale, once** (in the [Tailscale admin console](https://login.tailscale.com/admin)):
   - **DNS** page: MagicDNS on (usually already on) and **HTTPS Certificates** on.
   - **Access controls**: the policy must give devices the `funnel` attribute. The default policy already has `"nodeAttrs": [{"target": ["autogroup:member"], "attr": ["funnel"]}]`; if you edited the policy, add it back.
   - Recommended: **Machines**, pick `pcdash-host`, **Disable key expiry**, so the phone is not signed out after a few months.
2. **On the home phone**: update the host app to 1.31, open **Remote devices**, and press **Turn on** on the **Let Claude control** card. Wait until the status reads "On", then press **Copy address**.
3. **In Claude** (claude.ai on the web): **Settings → Connectors → Add custom connector**, give it a name (for example "Home PC"), paste the address, no OAuth, **Add**.

Then ask Claude to "turn on my home PC".

## How it works

- The address is `https://pcdash-host.<tailnet>.ts.net/<secret>/mcp`. The host's own Tailscale node (pcnet, tsnet) listens with `ListenFunnel(":443", FunnelOnly())`; Tailscale relays the encrypted connection and the TLS certificate lives on the phone.
- Requests without the secret in the path (or as `Authorization: Bearer <secret>`) get 404. Ten failures lock an address out for 15 minutes; bodies are capped at 256 KB.
- The MCP server (Go SDK, stateless streamable HTTP) calls the host's own remote API on `127.0.0.1:8091` with the token of a paired device named "Claude", so commands go through the same code, checks and command log as PCDash Remote.
- Shut down, restart, sign out and hibernate need `confirm: true`, which the tool descriptions tell Claude to set only after the user agrees. The same command within a few seconds is ignored.
- "Change address" makes a new secret (the old one stops at once). "Turn off" closes the listener and removes the "Claude" device. Removing "Claude" from the paired devices also turns access off. The token and secret are stored encrypted with the Android keystore (`AndroidSecretCipher`).

## Errors on the card

- **Funnel is not allowed**: fix Access controls (step 1), then turn the switch off and on.
- **Turn on HTTPS certificates**: fix the DNS page (step 1), then off and on.
- **Waiting for Tailscale** that never changes: the host is not signed in to Tailscale, or the phone is offline.
