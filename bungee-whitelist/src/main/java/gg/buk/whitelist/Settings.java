package gg.buk.whitelist;

import java.util.Map;
import net.md_5.bungee.config.Configuration;

/** Parsed config.yml. Immutable; a reload builds a new one. */
public final class Settings {
    public final boolean enforce;
    public final String backendUrl;
    public final String apiKey;
    public final int refreshSeconds;
    public final int timeoutSeconds;
    public final boolean allowEmptyRemote;
    public final String kickMessage;
    public final String noDataMessage;
    public final boolean failOpenWithoutData;
    public final String mojangUrl;
    public final String geyserXuidUrl;
    public final String floodgatePrefix;

    public Settings(Configuration c, Map<String, String> env) {
        enforce = c.getBoolean("enforce", false);
        backendUrl = c.getString("backend.url", "").trim();
        String key = c.getString("backend.api-key", "").trim();
        String envKey = env.getOrDefault("BUKWL_API_KEY", "").trim();
        apiKey = envKey.isEmpty() ? key : envKey;
        refreshSeconds = Math.max(15, c.getInt("backend.refresh-seconds", 60));
        timeoutSeconds = Math.max(2, c.getInt("backend.timeout-seconds", 10));
        allowEmptyRemote = c.getBoolean("backend.allow-empty-remote", false);
        kickMessage = c.getString("kick-message", "&cYou are not whitelisted. Link your Microsoft account at https://buk.gg/minecraft");
        noDataMessage = c.getString("no-data-message", "&cThe whitelist is not available right now. Try again in a few minutes.");
        failOpenWithoutData = c.getBoolean("fail-open-without-data", false);
        mojangUrl = c.getString("lookup.mojang-url", "https://api.mojang.com/users/profiles/minecraft/");
        geyserXuidUrl = c.getString("lookup.geyser-xuid-url", "https://api.geysermc.org/v2/xbox/xuid/");
        floodgatePrefix = c.getString("lookup.floodgate-prefix", ".");
    }

    public boolean backendConfigured() {
        return !backendUrl.isEmpty() && !apiKey.isEmpty();
    }
}
