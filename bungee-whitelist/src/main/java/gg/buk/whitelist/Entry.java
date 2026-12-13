package gg.buk.whitelist;

import java.util.Objects;
import java.util.UUID;

/** One whitelisted UUID. {@code name} is display only; {@code platform} is "java" or "bedrock". */
public final class Entry {
    public final UUID uuid;
    public final String name;
    public final String platform;

    public Entry(UUID uuid, String name, String platform) {
        this.uuid = Objects.requireNonNull(uuid, "uuid");
        this.name = name == null ? "" : name;
        this.platform = platform == null || platform.isEmpty()
                ? (Floodgate.isBedrockUuid(uuid) ? "bedrock" : "java")
                : platform;
    }

    @Override
    public boolean equals(Object o) {
        if (!(o instanceof Entry)) return false;
        Entry e = (Entry) o;
        return uuid.equals(e.uuid) && name.equals(e.name) && platform.equals(e.platform);
    }

    @Override
    public int hashCode() {
        return Objects.hash(uuid, name, platform);
    }

    @Override
    public String toString() {
        return (name.isEmpty() ? "?" : name) + " (" + platform + ", " + uuid + ")";
    }
}
