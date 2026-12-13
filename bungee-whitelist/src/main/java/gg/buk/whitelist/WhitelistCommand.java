package gg.buk.whitelist;

import java.io.IOException;
import java.nio.file.Path;
import java.nio.file.Paths;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.List;
import java.util.Locale;
import java.util.UUID;
import java.util.stream.Collectors;
import net.md_5.bungee.api.ChatColor;
import net.md_5.bungee.api.CommandSender;
import net.md_5.bungee.api.chat.TextComponent;
import net.md_5.bungee.api.connection.ProxiedPlayer;
import net.md_5.bungee.api.plugin.Command;
import net.md_5.bungee.api.plugin.TabExecutor;

/**
 * /bukwl status | reload | refresh | list [manual|bypass|linked] |
 *        add <name|uuid> | addbedrock <gamertag> | remove <name|uuid> |
 *        bypass add|remove <name|uuid> | import <path to whitelist.json>
 */
public final class WhitelistCommand extends Command implements TabExecutor {
    static final String PERMISSION = "bukwhitelist.admin";
    private static final List<String> SUBS = Arrays.asList("status", "reload", "refresh", "list", "add", "addbedrock", "remove", "bypass", "import");

    private final BukWhitelistPlugin plugin;

    public WhitelistCommand(BukWhitelistPlugin plugin) {
        super("bukwl", PERMISSION, "bukwhitelist");
        this.plugin = plugin;
    }

    private static void say(CommandSender s, String msg) {
        s.sendMessage(new TextComponent(TextComponent.fromLegacyText(ChatColor.translateAlternateColorCodes('&', msg))));
    }

    @Override
    public void execute(CommandSender sender, String[] args) {
        String sub = args.length == 0 ? "status" : args[0].toLowerCase(Locale.ROOT);
        switch (sub) {
            case "status": status(sender); break;
            case "reload":
                try {
                    plugin.loadAll();
                    say(sender, "&aReloaded.");
                    status(sender);
                } catch (IOException e) {
                    say(sender, "&cReload failed: " + e.getMessage());
                }
                break;
            case "refresh":
                async(() -> say(sender, "&7Refresh: " + plugin.syncer().refresh()));
                break;
            case "list": list(sender, args.length > 1 ? args[1] : "manual"); break;
            case "add":
                if (args.length < 2) { say(sender, "&cUsage: /bukwl add <java name|uuid>"); return; }
                resolveJavaOrUuid(sender, args[1], e -> addTo(sender, WhitelistState.Source.MANUAL, e));
                break;
            case "addbedrock":
                if (args.length < 2) { say(sender, "&cUsage: /bukwl addbedrock <gamertag>"); return; }
                String gt = String.join(" ", Arrays.copyOfRange(args, 1, args.length));
                async(() -> {
                    try {
                        Entry e = plugin.resolver().bedrockByGamertag(gt);
                        if (e == null) say(sender, "&cNo Xbox account found for gamertag " + gt);
                        else addTo(sender, WhitelistState.Source.MANUAL, e);
                    } catch (IOException | RuntimeException ex) {
                        say(sender, "&cLookup failed: " + ex.getMessage());
                    } catch (InterruptedException ex) {
                        Thread.currentThread().interrupt();
                    }
                });
                break;
            case "remove":
                if (args.length < 2) { say(sender, "&cUsage: /bukwl remove <name|uuid>"); return; }
                removeFrom(sender, WhitelistState.Source.MANUAL, args[1]);
                break;
            case "bypass":
                if (args.length < 3 || !(args[1].equalsIgnoreCase("add") || args[1].equalsIgnoreCase("remove"))) {
                    say(sender, "&cUsage: /bukwl bypass add|remove <java name|uuid>");
                    return;
                }
                if (args[1].equalsIgnoreCase("add")) {
                    resolveJavaOrUuid(sender, args[2], e -> addTo(sender, WhitelistState.Source.BYPASS, e));
                } else {
                    removeFrom(sender, WhitelistState.Source.BYPASS, args[2]);
                }
                break;
            case "import":
                if (sender instanceof ProxiedPlayer) { say(sender, "&cimport only works from the proxy console"); return; }
                if (args.length < 2) { say(sender, "&cUsage: /bukwl import <path to whitelist.json>"); return; }
                importFile(sender, String.join(" ", Arrays.copyOfRange(args, 1, args.length)));
                break;
            default:
                say(sender, "&7/bukwl " + String.join("|", SUBS));
        }
    }

    private void async(Runnable r) {
        plugin.getProxy().getScheduler().runAsync(plugin, r);
    }

    private void status(CommandSender s) {
        Settings st = plugin.settings();
        WhitelistState ws = plugin.state();
        Syncer sy = plugin.syncer();
        say(s, "&eBukWhitelist &7mode: " + (st.enforce ? "&cenforcing" : "&adry run (logs only)"));
        say(s, "&7linked: &f" + ws.remoteSize() + "&7  manual: &f" + ws.list(WhitelistState.Source.MANUAL).size()
                + "&7  bypass: &f" + ws.list(WhitelistState.Source.BYPASS).size());
        say(s, "&7backend: " + (sy != null && sy.configured() ? "&fconfigured" : "&cnot configured")
                + "&7  last ok: &f" + (sy == null || sy.lastSuccess() == null ? "never" : sy.lastSuccess().toString())
                + (sy != null && !sy.lastError().isEmpty() ? "&7  last error: &c" + sy.lastError() : ""));
    }

    private void list(CommandSender s, String which) {
        WhitelistState.Source src;
        switch (which.toLowerCase(Locale.ROOT)) {
            case "bypass": src = WhitelistState.Source.BYPASS; break;
            case "linked": case "remote": src = WhitelistState.Source.REMOTE; break;
            default: src = WhitelistState.Source.MANUAL;
        }
        List<Entry> l = plugin.state().list(src);
        say(s, "&e" + src.name().toLowerCase(Locale.ROOT) + " (" + l.size() + "):");
        int shown = 0;
        for (Entry e : l) {
            if (shown++ >= 50) { say(s, "&7... " + (l.size() - 50) + " more"); break; }
            say(s, "&7- &f" + e);
        }
    }

    private interface EntryHandler { void accept(Entry e); }

    private void resolveJavaOrUuid(CommandSender s, String arg, EntryHandler then) {
        UUID uuid = Floodgate.parseUuid(arg);
        if (uuid != null) {
            then.accept(new Entry(uuid, "", null));
            return;
        }
        async(() -> {
            try {
                Entry e = plugin.resolver().javaByName(arg);
                if (e == null) say(s, "&cNo Java player named " + arg);
                else then.accept(e);
            } catch (IOException | RuntimeException ex) {
                say(s, "&cLookup failed: " + ex.getMessage());
            } catch (InterruptedException ex) {
                Thread.currentThread().interrupt();
            }
        });
    }

    private void addTo(CommandSender s, WhitelistState.Source src, Entry e) {
        boolean added = plugin.state().add(src, e);
        try {
            plugin.saveLists();
        } catch (IOException ex) {
            if (added) plugin.state().remove(src, e.uuid);
            say(s, "&cNot saved: " + ex.getMessage());
            return;
        }
        say(s, (added ? "&aAdded to " : "&7Updated in ") + src.name().toLowerCase(Locale.ROOT) + ": &f" + e);
    }

    private void removeFrom(CommandSender s, WhitelistState.Source src, String arg) {
        UUID uuid = Floodgate.parseUuid(arg);
        Entry e = uuid != null ? null : plugin.state().findByName(src, arg);
        if (uuid == null && e != null) uuid = e.uuid;
        if (uuid == null) { say(s, "&cNot in " + src.name().toLowerCase(Locale.ROOT) + ": " + arg); return; }
        Entry removed = plugin.state().remove(src, uuid);
        if (removed == null) { say(s, "&cNot in " + src.name().toLowerCase(Locale.ROOT) + ": " + arg); return; }
        try {
            plugin.saveLists();
        } catch (IOException ex) {
            plugin.state().add(src, removed);
            say(s, "&cNot saved: " + ex.getMessage());
            return;
        }
        say(s, "&aRemoved from " + src.name().toLowerCase(Locale.ROOT) + ": &f" + removed
                + (plugin.state().list(WhitelistState.Source.REMOTE).stream().anyMatch(x -> x.uuid.equals(removed.uuid))
                ? " &7(still allowed: linked on buk.gg)" : ""));
    }

    private void importFile(CommandSender s, String path) {
        Path p = Paths.get(path);
        List<Entry> entries;
        try {
            entries = LocalStore.readVanillaWhitelist(p);
        } catch (IOException | RuntimeException ex) {
            say(s, "&cCannot read " + path + ": " + ex.getMessage());
            return;
        }
        int added = 0;
        List<Entry> newOnes = new ArrayList<>();
        for (Entry e : entries) {
            if (plugin.state().add(WhitelistState.Source.MANUAL, e)) { added++; newOnes.add(e); }
        }
        try {
            plugin.saveLists();
        } catch (IOException ex) {
            for (Entry e : newOnes) plugin.state().remove(WhitelistState.Source.MANUAL, e.uuid);
            say(s, "&cNot saved: " + ex.getMessage());
            return;
        }
        say(s, "&aImported " + added + " new of " + entries.size() + " entries into the manual list.");
    }

    @Override
    public Iterable<String> onTabComplete(CommandSender sender, String[] args) {
        if (args.length == 1) {
            String p = args[0].toLowerCase(Locale.ROOT);
            return SUBS.stream().filter(x -> x.startsWith(p)).collect(Collectors.toList());
        }
        if (args.length == 2 && args[0].equalsIgnoreCase("bypass")) return Arrays.asList("add", "remove");
        if (args.length == 2 && args[0].equalsIgnoreCase("list")) return Arrays.asList("manual", "bypass", "linked");
        return new ArrayList<>();
    }
}
