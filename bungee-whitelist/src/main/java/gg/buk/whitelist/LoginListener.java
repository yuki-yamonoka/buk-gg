package gg.buk.whitelist;

import java.util.UUID;
import java.util.function.Supplier;
import java.util.logging.Logger;
import net.md_5.bungee.api.ChatColor;
import net.md_5.bungee.api.chat.BaseComponent;
import net.md_5.bungee.api.chat.TextComponent;
import net.md_5.bungee.api.event.LoginEvent;
import net.md_5.bungee.api.plugin.Listener;
import net.md_5.bungee.event.EventHandler;
import net.md_5.bungee.event.EventPriority;

/**
 * Checks every login by UUID. Runs at LoginEvent: with online_mode the UUID is the Mojang
 * one, and with Floodgate on the proxy a Bedrock player already has the Floodgate UUID.
 */
public final class LoginListener implements Listener {
    private final WhitelistState state;
    private final Logger log;
    private final Supplier<Settings> settings;

    public LoginListener(WhitelistState state, Logger log, Supplier<Settings> settings) {
        this.state = state;
        this.log = log;
        this.settings = settings;
    }

    @EventHandler(priority = EventPriority.LOW)
    public void onLogin(LoginEvent event) {
        if (event.isCancelled()) return;
        UUID uuid = event.getConnection().getUniqueId();
        String name = event.getConnection().getName();
        Settings s = settings.get();
        if (uuid == null) {
            // Should not happen with online_mode; refuse rather than guess by name.
            if (s.enforce) deny(event, s.kickMessage, name, "?");
            log.warning("Login without UUID for " + name + (s.enforce ? ", denied" : ", would be denied"));
            return;
        }
        WhitelistState.Result r = state.check(uuid, s.failOpenWithoutData);
        if (WhitelistState.allowed(r)) {
            if (r == WhitelistState.Result.ALLOWED_NO_DATA) {
                log.warning("No whitelist data yet; let " + name + " in (fail-open-without-data)");
            }
            return;
        }
        String kind = Floodgate.isBedrockUuid(uuid) ? "Bedrock" : "Java";
        if (!s.enforce) {
            log.info("[dry run] would deny " + kind + " player " + name + " " + uuid);
            return;
        }
        log.info("Denied " + kind + " player " + name + " " + uuid
                + (r == WhitelistState.Result.DENIED_NO_DATA ? " (no whitelist data yet)" : ""));
        deny(event, r == WhitelistState.Result.DENIED_NO_DATA ? s.noDataMessage : s.kickMessage, name, uuid.toString());
    }

    private static void deny(LoginEvent event, String template, String name, String uuid) {
        event.setCancelled(true);
        event.setReason(message(template, name, uuid));
    }

    static BaseComponent message(String template, String name, String uuid) {
        String text = template.replace("{name}", name == null ? "" : name).replace("{uuid}", uuid)
                .replace("\\n", "\n");
        return new TextComponent(TextComponent.fromLegacyText(ChatColor.translateAlternateColorCodes('&', text)));
    }
}
