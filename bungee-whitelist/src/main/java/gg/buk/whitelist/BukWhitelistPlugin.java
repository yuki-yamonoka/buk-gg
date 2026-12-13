package gg.buk.whitelist;

import java.io.IOException;
import java.io.InputStream;
import java.nio.file.Files;
import java.nio.file.Path;
import java.time.Clock;
import java.time.Duration;
import java.util.concurrent.TimeUnit;
import java.util.logging.Level;
import net.md_5.bungee.api.plugin.Plugin;
import net.md_5.bungee.api.scheduler.ScheduledTask;
import net.md_5.bungee.config.Configuration;
import net.md_5.bungee.config.ConfigurationProvider;
import net.md_5.bungee.config.YamlConfiguration;

public final class BukWhitelistPlugin extends Plugin {
    private final WhitelistState state = new WhitelistState();
    private volatile Settings settings;
    private volatile Syncer syncer;
    private volatile NameResolver resolver;
    private LocalStore store;
    private ScheduledTask refreshTask;
    private volatile boolean listsUnreadable = false;

    @Override
    public void onEnable() {
        store = new LocalStore(getDataFolder().toPath());
        try {
            loadAll();
        } catch (IOException e) {
            // Keep the plugin enabled with what it has: an empty state denies unknown players
            // when enforcing, and the admin can fix the config and /bukwl reload.
            getLogger().log(Level.SEVERE, "BukWhitelist could not load its files", e);
            if (settings == null) settings = new Settings(new Configuration(), System.getenv());
        }
        getProxy().getPluginManager().registerListener(this, new LoginListener(state, getLogger(), () -> settings));
        getProxy().getPluginManager().registerCommand(this, new WhitelistCommand(this));
    }

    @Override
    public void onDisable() {
        if (refreshTask != null) refreshTask.cancel();
    }

    /** (Re)loads config, local lists and cache, and restarts the refresh schedule. */
    synchronized void loadAll() throws IOException {
        Settings s = new Settings(loadConfig(), System.getenv());
        LocalStore.Lists lists;
        try {
            lists = store.loadLists();
        } catch (IOException e) {
            // Never overwrite a file we could not read: block list changes until it is fixed.
            listsUnreadable = true;
            throw e;
        }
        listsUnreadable = false;
        state.replaceLocal(lists.manual, lists.bypass);
        RemoteClient client = null;
        if (s.backendConfigured()) {
            try {
                client = new RemoteClient(s.backendUrl, s.apiKey, Duration.ofSeconds(s.timeoutSeconds));
            } catch (IllegalArgumentException e) {
                getLogger().severe("Backend disabled: " + e.getMessage());
            }
        } else {
            getLogger().warning("backend.url or the API key is empty; only the cache, manual and bypass lists are used");
        }
        Syncer sy = new Syncer(state, store, client, s.allowEmptyRemote, getLogger(), Clock.systemUTC());
        if (!state.isRemoteLoaded()) sy.loadCache();
        settings = s;
        syncer = sy;
        resolver = new NameResolver(s.mojangUrl, s.geyserXuidUrl, s.floodgatePrefix, Duration.ofSeconds(s.timeoutSeconds));
        if (refreshTask != null) refreshTask.cancel();
        if (client != null) {
            refreshTask = getProxy().getScheduler().schedule(this, () -> syncer.refresh(), 0, s.refreshSeconds, TimeUnit.SECONDS);
        }
        getLogger().info("BukWhitelist " + (s.enforce ? "ENFORCING" : "in dry-run mode (enforce: false)")
                + ": " + state.remoteSize() + " linked, " + state.list(WhitelistState.Source.MANUAL).size()
                + " manual, " + state.list(WhitelistState.Source.BYPASS).size() + " bypass");
    }

    private Configuration loadConfig() throws IOException {
        Path dir = getDataFolder().toPath();
        Files.createDirectories(dir);
        Path cfg = dir.resolve("config.yml");
        if (!Files.exists(cfg)) {
            try (InputStream in = getResourceAsStream("config.yml")) {
                Files.copy(in, cfg);
            }
        }
        return ConfigurationProvider.getProvider(YamlConfiguration.class).load(cfg.toFile());
    }

    void saveLists() throws IOException {
        if (listsUnreadable) {
            throw new IOException("lists.json could not be read; fix it and run /bukwl reload before changing the lists");
        }
        store.saveLists(new LocalStore.Lists(state.list(WhitelistState.Source.MANUAL), state.list(WhitelistState.Source.BYPASS)));
    }

    WhitelistState state() { return state; }
    Settings settings() { return settings; }
    Syncer syncer() { return syncer; }
    NameResolver resolver() { return resolver; }
    LocalStore store() { return store; }
}
