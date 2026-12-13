package gg.buk.whitelist;

import java.util.ArrayList;
import java.util.Collection;
import java.util.Collections;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.UUID;

/**
 * The three lists the proxy checks. Thread-safe: logins read from Netty threads while the
 * refresher and commands write.
 */
public final class WhitelistState {
    public enum Source { REMOTE, MANUAL, BYPASS }

    public enum Result { ALLOWED_REMOTE, ALLOWED_MANUAL, ALLOWED_BYPASS, ALLOWED_NO_DATA, DENIED, DENIED_NO_DATA }

    private volatile Map<UUID, Entry> remote = Collections.emptyMap();
    private volatile String remoteVersion = "";
    private volatile boolean remoteLoaded = false;
    private final Map<UUID, Entry> manual = new LinkedHashMap<>();
    private final Map<UUID, Entry> bypass = new LinkedHashMap<>();

    public synchronized void setRemote(Collection<Entry> entries, String version) {
        Map<UUID, Entry> m = new LinkedHashMap<>();
        for (Entry e : entries) m.put(e.uuid, e);
        remote = Collections.unmodifiableMap(m);
        remoteVersion = version == null ? "" : version;
        remoteLoaded = true;
    }

    public boolean isRemoteLoaded() { return remoteLoaded; }
    public String remoteVersion() { return remoteVersion; }
    public int remoteSize() { return remote.size(); }
    public List<Entry> remoteEntries() { return new ArrayList<>(remote.values()); }

    public synchronized boolean add(Source source, Entry e) {
        return target(source).put(e.uuid, e) == null;
    }

    public synchronized Entry remove(Source source, UUID uuid) {
        return target(source).remove(uuid);
    }

    public synchronized List<Entry> list(Source source) {
        if (source == Source.REMOTE) return remoteEntries();
        return new ArrayList<>(target(source).values());
    }

    public synchronized void replaceLocal(Collection<Entry> manualEntries, Collection<Entry> bypassEntries) {
        manual.clear();
        bypass.clear();
        for (Entry e : manualEntries) manual.put(e.uuid, e);
        for (Entry e : bypassEntries) bypass.put(e.uuid, e);
    }

    /** Finds an entry by name (case-insensitive) in any list, for /bukwl remove by name. */
    public synchronized Entry findByName(Source source, String name) {
        for (Entry e : list(source)) if (e.name.equalsIgnoreCase(name)) return e;
        return null;
    }

    private Map<UUID, Entry> target(Source source) {
        switch (source) {
            case MANUAL: return manual;
            case BYPASS: return bypass;
            default: throw new IllegalArgumentException("remote list is read-only");
        }
    }

    /** The login decision. */
    public synchronized Result check(UUID uuid, boolean failOpenWithoutData) {
        if (bypass.containsKey(uuid)) return Result.ALLOWED_BYPASS;
        if (manual.containsKey(uuid)) return Result.ALLOWED_MANUAL;
        if (remote.containsKey(uuid)) return Result.ALLOWED_REMOTE;
        if (!remoteLoaded) return failOpenWithoutData ? Result.ALLOWED_NO_DATA : Result.DENIED_NO_DATA;
        return Result.DENIED;
    }

    public static boolean allowed(Result r) {
        return r != Result.DENIED && r != Result.DENIED_NO_DATA;
    }
}
