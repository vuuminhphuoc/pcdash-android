package vn.vuumi.pcdash;

import java.io.File;
import java.nio.file.Files;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.List;
import java.util.Map;

/** "Let Claude control": the Claude device, the address secret, rotate, off, and the native state. */
public class ClaudeAccessTest {

    private static void check(boolean cond, String what) {
        if (!cond) throw new AssertionError("FAILED: " + what);
    }

    static class MapStore implements ClaudeAccess.Store {
        final Map<String, String> map = new HashMap<String, String>();

        @Override
        public String get(String key) {
            return map.get(key);
        }

        @Override
        public void put(Map<String, String> values) {
            for (Map.Entry<String, String> e : values.entrySet()) {
                if (e.getValue() == null) map.remove(e.getKey());
                else map.put(e.getKey(), e.getValue());
            }
        }
    }

    static class FakeEndpoint implements ClaudeAccess.Endpoint {
        final List<String> calls = new ArrayList<String>();
        boolean enabled;
        String secret = "";
        String token = "";
        int port;
        String state = "{\"state\":\"off\",\"host\":\"\",\"error\":\"\"}";

        @Override
        public boolean configure(boolean enabled, String secret, String token, int localPort) {
            this.enabled = enabled;
            this.secret = secret;
            this.token = token;
            this.port = localPort;
            calls.add(enabled ? "on" : "off");
            return true;
        }

        @Override
        public String stateJson() {
            return state;
        }
    }

    public static void main(String[] args) throws Exception {
        File dir = Files.createTempDirectory("claude-access").toFile();
        RemoteDeviceStore devices = new RemoteDeviceStore(new File(dir, "remote_devices.json"));
        MapStore store = new MapStore();
        FakeSecretCipher cipher = new FakeSecretCipher();
        FakeEndpoint ep = new FakeEndpoint();
        ClaudeAccess access = new ClaudeAccess(store, cipher, devices, ep);

        // Off by default; apply at service start tells the native side it is off.
        check(!access.isEnabled(), "off by default");
        access.apply();
        check(!ep.enabled && ep.calls.size() == 1, "apply while off configures off");
        check(!access.status().enabled && "off".equals(access.status().state), "status off");

        // On: a "Claude" device whose token the host API accepts, and a long random secret.
        access.enable();
        check(access.isEnabled(), "enabled");
        check(ep.enabled && ep.port == 8091, "native side on, API port 8091");
        check(ep.secret.length() == 43 && ep.secret.matches("[A-Za-z0-9_-]+"), "secret is 32 random bytes, URL-safe: " + ep.secret);
        check(ep.token.length() == 43, "token is 32 random bytes");
        check(!ep.secret.equals(ep.token), "secret and token differ");
        RemoteDeviceStore.RemoteDevice dev = devices.identify(ep.token);
        check(dev != null && "Claude".equals(dev.name), "host API accepts the Claude token");
        check(dev.id.equals(access.deviceId()), "device id saved");
        for (String v : store.map.values()) {
            check(!v.equals(ep.secret) && !v.equals(ep.token), "secret and token are not stored in the clear");
        }
        String firstSecret = ep.secret;
        String firstToken = ep.token;

        // Enabling again keeps the same address.
        access.enable();
        check(firstSecret.equals(ep.secret) && devices.list().size() == 1, "enable twice keeps one device and the address");

        // Status: the URL only once the address is served.
        ep.state = "{\"state\":\"waiting\",\"host\":\"\",\"error\":\"\"}";
        ClaudeAccess.Status st = access.status();
        check(st.enabled && "waiting".equals(st.state) && st.url == null && !st.isOn(), "waiting has no url");
        ep.state = "{\"state\":\"on\",\"host\":\"pcdash-host.tail1234.ts.net\",\"error\":\"\"}";
        st = access.status();
        check(st.isOn(), "on");
        check(("https://pcdash-host.tail1234.ts.net/" + firstSecret + "/mcp").equals(st.url), "url: " + st.url);
        ep.state = "{\"state\":\"error\",\"host\":\"\",\"error\":\"Funnel is not allowed for this device: add the \\\"funnel\\\" node attribute\"}";
        st = access.status();
        check("error".equals(st.state) && st.error.startsWith("Funnel is not allowed") && st.error.contains("\"funnel\""), "error text: " + st.error);

        // Restart: apply hands the same values to the native side.
        ep.enabled = false;
        access.apply();
        check(ep.enabled && firstSecret.equals(ep.secret) && firstToken.equals(ep.token), "apply restores the saved address");

        // Change address: new secret, same device and token.
        access.rotate();
        check(!firstSecret.equals(ep.secret) && ep.secret.length() == 43, "rotate makes a new secret");
        check(firstToken.equals(ep.token) && devices.list().size() == 1, "rotate keeps the device");

        // Off: device removed, token refused, settings cleared.
        access.disable();
        check(!access.isEnabled() && !ep.enabled, "disabled");
        check(devices.identify(firstToken) == null && devices.list().isEmpty(), "Claude device removed");
        check(store.map.isEmpty(), "settings cleared: " + store.map);
        access.rotate();
        check(!ep.enabled, "rotate while off does nothing");

        // Removing "Claude" from the paired devices turns the feature off.
        access.enable();
        devices.remove(access.deviceId());
        ep.state = "{\"state\":\"on\",\"host\":\"h.ts.net\",\"error\":\"\"}";
        st = access.status();
        check(!st.enabled && !access.isEnabled() && !ep.enabled, "removed device turns it off");

        // Saved values that cannot be decrypted any more (keystore reset): off at the next start.
        access.enable();
        store.map.put(ClaudeAccess.KEY_SECRET_ENC, "garbage-that-fails");
        ClaudeAccess broken = new ClaudeAccess(store, new SecretCipher() {
            @Override
            public String encrypt(String plaintext) {
                return plaintext;
            }

            @Override
            public String decrypt(String ciphertext) throws Exception {
                throw new Exception("key gone");
            }
        }, devices, ep);
        broken.apply();
        check(!broken.isEnabled() && !ep.enabled && devices.list().isEmpty(), "unreadable settings turn it off");

        // Helpers.
        check(ClaudeAccess.jsonString("{\"a\":\"x\\u00e9\\\"y\"}", "a").equals("x\u00e9\"y"), "json unescape");
        check(ClaudeAccess.jsonString(null, "a").isEmpty() && ClaudeAccess.jsonString("{}", "a").isEmpty(), "json missing");
        check(ClaudeAccess.base64Url(new byte[]{(byte) 0xfb, (byte) 0xff}).equals("-_8"), "base64url alphabet");
        check(ClaudeAccess.base64Url(new byte[]{1, 2, 3}).equals("AQID"), "base64url block");
        check(ClaudeAccess.base64Url(new byte[]{1}).equals("AQ"), "base64url one byte");

        System.out.println("PASS: ClaudeAccessTest");
    }
}
