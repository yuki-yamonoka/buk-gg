package gg.buk.whitelist;

import java.io.IOException;
import java.time.Clock;
import java.time.Instant;
import java.util.logging.Level;
import java.util.logging.Logger;

/** Keeps the remote list in WhitelistState in sync with buk.gg and the local cache. */
public final class Syncer {
    private final WhitelistState state;
    private final LocalStore store;
    private final RemoteClient client; // null when the backend is not configured
    private final boolean allowEmptyRemote;
    private final Logger log;
    private final Clock clock;

    private volatile String etag;
    private volatile Instant lastSuccess;
    private volatile String lastError = "";

    public Syncer(WhitelistState state, LocalStore store, RemoteClient client, boolean allowEmptyRemote, Logger log, Clock clock) {
        this.state = state;
        this.store = store;
        this.client = client;
        this.allowEmptyRemote = allowEmptyRemote;
        this.log = log;
        this.clock = clock;
    }

    /** Loads cache.json into the state. Returns true if a cache was loaded. */
    public boolean loadCache() {
        try {
            LocalStore.Cache c = store.loadCache();
            if (c == null) return false;
            state.setRemote(c.entries, c.version);
            log.info("Loaded " + c.entries.size() + " cached whitelist entries (fetched " + c.fetchedAt + ")");
            return true;
        } catch (IOException e) {
            log.log(Level.WARNING, "Could not read the whitelist cache; it is kept as is and ignored", e);
            return false;
        }
    }

    /** One refresh. Never throws; the outcome is in the return value and status(). */
    public synchronized String refresh() {
        if (client == null) {
            lastError = "backend not configured";
            return lastError;
        }
        try {
            RemoteClient.Result r = client.fetch(state.isRemoteLoaded() ? etag : null);
            if (r.notModified) {
                lastSuccess = clock.instant();
                lastError = "";
                return "unchanged (" + state.remoteSize() + " entries)";
            }
            if (r.entries.isEmpty() && state.remoteSize() > 0 && !allowEmptyRemote) {
                lastError = "backend sent an empty list while " + state.remoteSize()
                        + " entries are cached; kept the cache (set backend.allow-empty-remote to accept)";
                log.warning(lastError);
                return lastError;
            }
            int before = state.remoteSize();
            state.setRemote(r.entries, r.version);
            etag = r.etag;
            lastSuccess = clock.instant();
            lastError = "";
            try {
                store.saveCache(new LocalStore.Cache(r.version, lastSuccess, r.entries));
            } catch (IOException e) {
                log.log(Level.WARNING, "Could not write the whitelist cache", e);
            }
            if (before != r.entries.size()) {
                log.info("Whitelist updated: " + before + " -> " + r.entries.size() + " entries");
            }
            return "updated (" + r.entries.size() + " entries)";
        } catch (IOException e) {
            lastError = describe(e);
            log.warning("Whitelist refresh failed, keeping the last list: " + lastError);
            return "failed: " + lastError;
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
            lastError = "interrupted";
            return lastError;
        }
    }

    /** A readable reason; ConnectException and friends often have no message. */
    static String describe(Throwable e) {
        String m = e.getMessage();
        if (m == null || m.isBlank()) {
            Throwable c = e.getCause();
            m = c != null && c.getMessage() != null ? c.getMessage() : "";
        }
        String type = e.getClass().getSimpleName();
        return m.isBlank() ? type : (e instanceof java.net.ConnectException ? "cannot connect (" + m + ")" : m);
    }

    public Instant lastSuccess() { return lastSuccess; }
    public String lastError() { return lastError == null ? "" : lastError; }
    public boolean configured() { return client != null; }
}
