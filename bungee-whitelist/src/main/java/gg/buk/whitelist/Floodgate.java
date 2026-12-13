package gg.buk.whitelist;

import java.util.UUID;

/** Floodgate UUID rules: a Bedrock player gets {@code new UUID(0, xuid)}. */
public final class Floodgate {
    private Floodgate() {}

    public static UUID uuidFromXuid(long xuid) {
        if (xuid <= 0) throw new IllegalArgumentException("xuid must be positive");
        return new UUID(0L, xuid);
    }

    public static UUID uuidFromXuid(String xuid) {
        return uuidFromXuid(Long.parseUnsignedLong(xuid.trim()));
    }

    /** True for Floodgate-style UUIDs (high 64 bits zero). Java UUIDs are version 4 or 3, never this. */
    public static boolean isBedrockUuid(UUID uuid) {
        return uuid.getMostSignificantBits() == 0L && uuid.getLeastSignificantBits() != 0L;
    }

    /** Display name as Floodgate shows it: prefix + gamertag (spaces to '_'), max 16 chars. */
    public static String displayName(String prefix, String gamertag) {
        String n = (prefix == null ? "" : prefix) + gamertag.replace(' ', '_');
        return n.length() > 16 ? n.substring(0, 16) : n;
    }

    /** Parses a UUID with or without dashes; returns null if it is not one. */
    public static UUID parseUuid(String s) {
        if (s == null) return null;
        String h = s.trim().replace("-", "");
        if (h.length() != 32 || !h.matches("[0-9a-fA-F]{32}")) return null;
        return new UUID(Long.parseUnsignedLong(h.substring(0, 16), 16), Long.parseUnsignedLong(h.substring(16), 16));
    }
}
