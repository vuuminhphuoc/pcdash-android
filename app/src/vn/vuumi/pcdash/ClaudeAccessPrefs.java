package vn.vuumi.pcdash;

import android.content.SharedPreferences;

import java.util.Map;

import vn.vuumi.pcdash.net.PcnetBridge;

/** The Android side of {@link ClaudeAccess}: SharedPreferences for the settings, PcnetBridge for the endpoint. */
public final class ClaudeAccessPrefs implements ClaudeAccess.Store {
    public static final String PREFS_NAME = "claude_access";

    private final SharedPreferences prefs;

    public ClaudeAccessPrefs(SharedPreferences prefs) {
        this.prefs = prefs;
    }

    @Override
    public String get(String key) {
        return prefs.getString(key, null);
    }

    @Override
    public void put(Map<String, String> values) {
        SharedPreferences.Editor e = prefs.edit();
        for (Map.Entry<String, String> v : values.entrySet()) {
            if (v.getValue() == null) {
                e.remove(v.getKey());
            } else {
                e.putString(v.getKey(), v.getValue());
            }
        }
        e.commit();
    }

    public static ClaudeAccess.Endpoint endpoint(final PcnetBridge bridge) {
        return new ClaudeAccess.Endpoint() {
            @Override
            public boolean configure(boolean enabled, String secret, String token, int localPort) {
                return bridge.mcpConfigure(enabled, secret, token, localPort);
            }

            @Override
            public String stateJson() {
                return bridge.mcpStateJson();
            }
        };
    }
}
