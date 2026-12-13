package gg.buk.whitelist;

import com.google.gson.JsonObject;
import com.google.gson.JsonParser;
import java.io.IOException;
import java.net.URI;
import java.net.URLEncoder;
import java.net.http.HttpClient;
import java.net.http.HttpRequest;
import java.net.http.HttpResponse;
import java.nio.charset.StandardCharsets;
import java.time.Duration;
import java.util.UUID;

/** Name lookups for admin commands: Java names via Mojang, Bedrock gamertags via the GeyserMC API. */
public final class NameResolver {
    private final HttpClient http;
    private final String mojangUrl;
    private final String geyserXuidUrl;
    private final String floodgatePrefix;
    private final Duration timeout;

    public NameResolver(String mojangUrl, String geyserXuidUrl, String floodgatePrefix, Duration timeout) {
        this.mojangUrl = mojangUrl;
        this.geyserXuidUrl = geyserXuidUrl;
        this.floodgatePrefix = floodgatePrefix;
        this.timeout = timeout;
        this.http = HttpClient.newBuilder().connectTimeout(timeout).build();
    }

    /** Java name to entry, or null if no such player. */
    public Entry javaByName(String name) throws IOException, InterruptedException {
        if (!name.matches("[A-Za-z0-9_]{1,16}")) throw new IOException("not a valid Java name: " + name);
        HttpResponse<String> r = get(mojangUrl + name);
        if (r.statusCode() == 404 || r.statusCode() == 204) return null;
        if (r.statusCode() != 200) throw new IOException("Mojang API answered HTTP " + r.statusCode());
        JsonObject o = JsonParser.parseString(r.body()).getAsJsonObject();
        UUID uuid = Floodgate.parseUuid(o.get("id").getAsString());
        if (uuid == null) throw new IOException("Mojang API returned an invalid id");
        return new Entry(uuid, o.get("name").getAsString(), "java");
    }

    /** Bedrock gamertag to Floodgate entry, or null if unknown. */
    public Entry bedrockByGamertag(String gamertag) throws IOException, InterruptedException {
        if (gamertag.isBlank() || gamertag.length() > 16) throw new IOException("not a valid gamertag: " + gamertag);
        HttpResponse<String> r = get(geyserXuidUrl + URLEncoder.encode(gamertag, StandardCharsets.UTF_8).replace("+", "%20"));
        if (r.statusCode() == 404 || r.statusCode() == 204) return null;
        if (r.statusCode() != 200) throw new IOException("GeyserMC API answered HTTP " + r.statusCode());
        JsonObject o = JsonParser.parseString(r.body()).getAsJsonObject();
        if (!o.has("xuid") || o.get("xuid").isJsonNull()) return null;
        long xuid = o.get("xuid").getAsLong();
        return new Entry(Floodgate.uuidFromXuid(xuid), Floodgate.displayName(floodgatePrefix, gamertag), "bedrock");
    }

    private HttpResponse<String> get(String url) throws IOException, InterruptedException {
        HttpRequest req = HttpRequest.newBuilder(URI.create(url)).timeout(timeout)
                .header("Accept", "application/json").header("User-Agent", "BukWhitelist").GET().build();
        return http.send(req, HttpResponse.BodyHandlers.ofString());
    }
}
