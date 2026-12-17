package vn.vuumi.pcdash;

import java.io.IOException;
import java.security.SecureRandom;
import java.util.HashMap;
import java.util.Map;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

/**
 * "Let Claude control": lets Claude (a custom connector on claude.ai or in the Claude apps) use the same
 * commands as PCDash Remote, through an MCP endpoint that the host's own Tailscale node serves over Funnel at
 * https://&lt;node&gt;.ts.net/&lt;secret&gt;/mcp.
 *
 * Turning it on adds a remote device named "Claude" with a fresh token (so its commands go through the same
 * API, checks and command log as a paired phone, and removing it from the paired devices cuts Claude off),
 * and makes a random secret for the address. Both are kept encrypted. "Change address" makes a new secret,
 * so the old address stops working at once. No Android types here, so it runs in the plain Java tests.
 */
public class ClaudeAccess {

    /** Where the settings are kept (SharedPreferences on the phone). */
    public interface Store {
        String get(String key);

        /** Writes all the values at once; a null value removes the key. */
        void put(Map<String, String> values);
    }

    /** The native side (PcnetBridge). */
    public interface Endpoint {
        boolean configure(boolean enabled, String secret, String token, int localPort);

        String stateJson();
    }

    public static final String DEVICE_NAME = "Claude";
    public static final int API_PORT = 8091;

    static final String KEY_ENABLED = "claude_enabled";
    static final String KEY_DEVICE_ID = "claude_device_id";
    static final String KEY_SECRET_ENC = "claude_secret_enc";
    static final String KEY_TOKEN_ENC = "claude_token_enc";

    /** What the settings screen shows. */
    public static class Status {
        public final boolean enabled;
        /** off, waiting (Tailscale not connected yet), starting, on, error */
        public final String state;
        public final String host;
        public final String error;
        /** The connector address, only when it is being served. */
        public final String url;

        Status(boolean enabled, String state, String host, String error, String url) {
            this.enabled = enabled;
            this.state = state;
            this.host = host;
            this.error = error;
            this.url = url;
        }

        public boolean isOn() {
            return "on".equals(state) && url != null;
        }
    }

    private final Store store;
    private final SecretCipher cipher;
    private final RemoteDeviceStore devices;
    private final Endpoint endpoint;
    private final SecureRandom random;

    public ClaudeAccess(Store store, SecretCipher cipher, RemoteDeviceStore devices, Endpoint endpoint) {
        this(store, cipher, devices, endpoint, new SecureRandom());
    }

    ClaudeAccess(Store store, SecretCipher cipher, RemoteDeviceStore devices, Endpoint endpoint, SecureRandom random) {
        this.store = store;
        this.cipher = cipher;
        this.devices = devices;
        this.endpoint = endpoint;
        this.random = random;
    }

    public synchronized boolean isEnabled() {
        return "1".equals(store.get(KEY_ENABLED));
    }

    /** The id of the "Claude" entry in the paired devices, or null. */
    public synchronized String deviceId() {
        String id = store.get(KEY_DEVICE_ID);
        return id == null || id.isEmpty() ? null : id;
    }

    /** Turns it on: a new "Claude" device and a new address. */
    public synchronized void enable() throws IOException {
        if (isEnabled() && deviceExists() && readSecret() != null && readToken() != null) {
            apply();
            return;
        }
        removeDevice();
        String token = randomToken(32);
        String secret = randomToken(32);
        RemoteDeviceStore.RemoteDevice dev = devices.add(DEVICE_NAME, token, "");
        Map<String, String> values = new HashMap<String, String>();
        try {
            values.put(KEY_SECRET_ENC, encrypt(secret));
            values.put(KEY_TOKEN_ENC, encrypt(token));
        } catch (Exception e) {
            devices.remove(dev.id);
            throw new IOException("cannot encrypt the Claude access settings", e);
        }
        values.put(KEY_DEVICE_ID, dev.id);
        values.put(KEY_ENABLED, "1");
        store.put(values);
        endpoint.configure(true, secret, token, API_PORT);
    }

    /** Turns it off: closes the address and removes the "Claude" device. */
    public synchronized void disable() {
        endpoint.configure(false, "", "", API_PORT);
        removeDevice();
        Map<String, String> values = new HashMap<String, String>();
        values.put(KEY_ENABLED, null);
        values.put(KEY_DEVICE_ID, null);
        values.put(KEY_SECRET_ENC, null);
        values.put(KEY_TOKEN_ENC, null);
        store.put(values);
    }

    /** "Change address": a new secret; the old address stops working. The device token stays. */
    public synchronized void rotate() throws IOException {
        if (!isEnabled()) {
            return;
        }
        String token = readToken();
        if (token == null || !deviceExists()) {
            disable();
            enable();
            return;
        }
        String secret = randomToken(32);
        Map<String, String> values = new HashMap<String, String>();
        try {
            values.put(KEY_SECRET_ENC, encrypt(secret));
        } catch (Exception e) {
            throw new IOException("cannot encrypt the Claude access settings", e);
        }
        store.put(values);
        endpoint.configure(true, secret, token, API_PORT);
    }

    /**
     * Hands the saved settings to the native side (at service start). Turns the feature off when the "Claude"
     * device was removed from the paired devices or the saved values cannot be read any more.
     */
    public synchronized void apply() {
        if (!isEnabled()) {
            endpoint.configure(false, "", "", API_PORT);
            return;
        }
        String secret = readSecret();
        String token = readToken();
        if (secret == null || token == null || !deviceExists()) {
            disable();
            return;
        }
        endpoint.configure(true, secret, token, API_PORT);
    }

    public synchronized Status status() {
        boolean enabled = isEnabled();
        if (enabled && !deviceExists()) {
            disable();
            enabled = false;
        }
        String json = endpoint.stateJson();
        String state = jsonString(json, "state");
        String host = jsonString(json, "host");
        String error = jsonString(json, "error");
        if (!enabled) {
            return new Status(false, "off", "", "", null);
        }
        if (state.isEmpty()) {
            state = "error";
        }
        String url = null;
        if ("on".equals(state) && !host.isEmpty()) {
            String secret = readSecret();
            if (secret != null) {
                url = "https://" + host + "/" + secret + "/mcp";
            }
        }
        return new Status(true, state, host, error, url);
    }

    private boolean deviceExists() {
        String id = deviceId();
        if (id == null) {
            return false;
        }
        for (RemoteDeviceStore.RemoteDevice d : devices.list()) {
            if (id.equals(d.id)) {
                return true;
            }
        }
        return false;
    }

    private void removeDevice() {
        String id = deviceId();
        if (id != null) {
            try {
                devices.remove(id);
            } catch (IOException ignored) {
                // The entry stays in the list, where it can be removed by hand.
            }
        }
    }

    private String readSecret() {
        return decrypt(store.get(KEY_SECRET_ENC));
    }

    private String readToken() {
        return decrypt(store.get(KEY_TOKEN_ENC));
    }

    private String encrypt(String plain) throws Exception {
        return cipher != null ? cipher.encrypt(plain) : plain;
    }

    private String decrypt(String enc) {
        if (enc == null || enc.isEmpty()) {
            return null;
        }
        try {
            String plain = cipher != null ? cipher.decrypt(enc) : enc;
            return plain == null || plain.isEmpty() ? null : plain;
        } catch (Exception e) {
            return null;
        }
    }

    private String randomToken(int bytes) {
        byte[] b = new byte[bytes];
        random.nextBytes(b);
        return base64Url(b);
    }

    private static final char[] B64 = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_".toCharArray();

    /** URL-safe base64 without padding (java.util.Base64 needs API 26, android.util.Base64 is not in tests). */
    static String base64Url(byte[] b) {
        StringBuilder sb = new StringBuilder((b.length * 4 + 2) / 3);
        int i = 0;
        for (; i + 2 < b.length; i += 3) {
            int n = ((b[i] & 0xff) << 16) | ((b[i + 1] & 0xff) << 8) | (b[i + 2] & 0xff);
            sb.append(B64[(n >> 18) & 63]).append(B64[(n >> 12) & 63]).append(B64[(n >> 6) & 63]).append(B64[n & 63]);
        }
        int rest = b.length - i;
        if (rest == 1) {
            int n = (b[i] & 0xff) << 16;
            sb.append(B64[(n >> 18) & 63]).append(B64[(n >> 12) & 63]);
        } else if (rest == 2) {
            int n = ((b[i] & 0xff) << 16) | ((b[i + 1] & 0xff) << 8);
            sb.append(B64[(n >> 18) & 63]).append(B64[(n >> 12) & 63]).append(B64[(n >> 6) & 63]);
        }
        return sb.toString();
    }

    /** Reads a flat string field from the native state JSON (values are ASCII-escaped by the Go side). */
    static String jsonString(String json, String key) {
        if (json == null) {
            return "";
        }
        Matcher m = Pattern.compile("\"" + Pattern.quote(key) + "\"\\s*:\\s*\"((?:[^\"\\\\]|\\\\.)*)\"").matcher(json);
        if (!m.find()) {
            return "";
        }
        String raw = m.group(1);
        StringBuilder sb = new StringBuilder(raw.length());
        for (int i = 0; i < raw.length(); i++) {
            char c = raw.charAt(i);
            if (c != '\\' || i + 1 >= raw.length()) {
                sb.append(c);
                continue;
            }
            char e = raw.charAt(++i);
            switch (e) {
                case 'n': sb.append('\n'); break;
                case 't': sb.append('\t'); break;
                case 'r': sb.append('\r'); break;
                case 'u':
                    if (i + 4 < raw.length()) {
                        try {
                            sb.append((char) Integer.parseInt(raw.substring(i + 1, i + 5), 16));
                            i += 4;
                        } catch (NumberFormatException ex) {
                            sb.append('?');
                        }
                    }
                    break;
                default: sb.append(e);
            }
        }
        return sb.toString();
    }
}
