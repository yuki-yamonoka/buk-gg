package gg.buk.whitelist;

import com.google.gson.Gson;
import com.google.gson.GsonBuilder;
import com.google.gson.JsonArray;
import com.google.gson.JsonElement;
import com.google.gson.JsonObject;
import com.google.gson.JsonParser;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.AtomicMoveNotSupportedException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.StandardCopyOption;
import java.time.Instant;
import java.util.ArrayList;
import java.util.List;
import java.util.UUID;

/**
 * Files in the plugin folder:
 * cache.json  last good list from buk.gg (so the proxy works while the backend is down),
 * lists.json  manual and bypass entries managed with /bukwl.
 * Writes are atomic (temp file + rename), so a crash never leaves a half-written file.
 */
public final class LocalStore {
    private static final Gson GSON = new GsonBuilder().setPrettyPrinting().disableHtmlEscaping().create();

    private final Path cacheFile;
    private final Path listsFile;

    public LocalStore(Path dataFolder) {
        this.cacheFile = dataFolder.resolve("cache.json");
        this.listsFile = dataFolder.resolve("lists.json");
    }

    public Path cacheFile() { return cacheFile; }
    public Path listsFile() { return listsFile; }

    /** Cached remote list. */
    public static final class Cache {
        public final String version;
        public final Instant fetchedAt;
        public final List<Entry> entries;

        public Cache(String version, Instant fetchedAt, List<Entry> entries) {
            this.version = version;
            this.fetchedAt = fetchedAt;
            this.entries = entries;
        }
    }

    /** Local lists. */
    public static final class Lists {
        public final List<Entry> manual;
        public final List<Entry> bypass;

        public Lists(List<Entry> manual, List<Entry> bypass) {
            this.manual = manual;
            this.bypass = bypass;
        }
    }

    /** Returns null if there is no cache file. Throws IOException if it is unreadable. */
    public Cache loadCache() throws IOException {
        if (!Files.exists(cacheFile)) return null;
        JsonObject o = readObject(cacheFile);
        String version = o.has("version") ? o.get("version").getAsString() : "";
        Instant at = o.has("fetchedAt") ? Instant.parse(o.get("fetchedAt").getAsString()) : Instant.EPOCH;
        return new Cache(version, at, parseEntries(o.getAsJsonArray("entries")));
    }

    public void saveCache(Cache c) throws IOException {
        JsonObject o = new JsonObject();
        o.addProperty("version", c.version);
        o.addProperty("fetchedAt", c.fetchedAt.toString());
        o.add("entries", toJson(c.entries));
        writeAtomic(cacheFile, GSON.toJson(o));
    }

    public Lists loadLists() throws IOException {
        if (!Files.exists(listsFile)) return new Lists(new ArrayList<>(), new ArrayList<>());
        JsonObject o = readObject(listsFile);
        return new Lists(parseEntries(o.getAsJsonArray("manual")), parseEntries(o.getAsJsonArray("bypass")));
    }

    public void saveLists(Lists l) throws IOException {
        JsonObject o = new JsonObject();
        o.add("manual", toJson(l.manual));
        o.add("bypass", toJson(l.bypass));
        writeAtomic(listsFile, GSON.toJson(o));
    }

    /** Reads a vanilla whitelist.json ([{"uuid": "...", "name": "..."}]). Bad rows are skipped. */
    public static List<Entry> readVanillaWhitelist(Path file) throws IOException {
        JsonElement root = JsonParser.parseString(Files.readString(file, StandardCharsets.UTF_8));
        if (!root.isJsonArray()) throw new IOException("whitelist.json is not a JSON array");
        return parseEntries(root.getAsJsonArray());
    }

    static List<Entry> parseEntries(JsonArray arr) {
        List<Entry> out = new ArrayList<>();
        if (arr == null) return out;
        for (JsonElement el : arr) {
            if (!el.isJsonObject()) continue;
            JsonObject e = el.getAsJsonObject();
            UUID uuid = e.has("uuid") && !e.get("uuid").isJsonNull() ? Floodgate.parseUuid(e.get("uuid").getAsString()) : null;
            if (uuid == null) continue;
            String name = e.has("name") && !e.get("name").isJsonNull() ? e.get("name").getAsString() : "";
            String platform = e.has("platform") && !e.get("platform").isJsonNull() ? e.get("platform").getAsString() : null;
            out.add(new Entry(uuid, name, platform));
        }
        return out;
    }

    private static JsonArray toJson(List<Entry> entries) {
        JsonArray a = new JsonArray();
        for (Entry e : entries) {
            JsonObject o = new JsonObject();
            o.addProperty("uuid", e.uuid.toString());
            o.addProperty("name", e.name);
            o.addProperty("platform", e.platform);
            a.add(o);
        }
        return a;
    }

    private static JsonObject readObject(Path p) throws IOException {
        try {
            JsonElement el = JsonParser.parseString(Files.readString(p, StandardCharsets.UTF_8));
            if (!el.isJsonObject()) throw new IOException(p.getFileName() + " is not a JSON object");
            return el.getAsJsonObject();
        } catch (RuntimeException e) {
            throw new IOException("cannot parse " + p.getFileName() + ": " + e.getMessage(), e);
        }
    }

    static void writeAtomic(Path target, String content) throws IOException {
        Files.createDirectories(target.toAbsolutePath().getParent());
        Path tmp = target.resolveSibling(target.getFileName() + ".tmp");
        Files.writeString(tmp, content, StandardCharsets.UTF_8);
        try {
            Files.move(tmp, target, StandardCopyOption.REPLACE_EXISTING, StandardCopyOption.ATOMIC_MOVE);
        } catch (AtomicMoveNotSupportedException e) {
            Files.move(tmp, target, StandardCopyOption.REPLACE_EXISTING);
        }
    }
}
