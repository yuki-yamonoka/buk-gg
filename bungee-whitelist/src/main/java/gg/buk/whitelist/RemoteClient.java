package gg.buk.whitelist;

import com.google.gson.JsonElement;
import com.google.gson.JsonObject;
import com.google.gson.JsonParser;
import java.io.IOException;
import java.net.URI;
import java.net.http.HttpClient;
import java.net.http.HttpRequest;
import java.net.http.HttpResponse;
import java.time.Duration;
import java.util.List;

/** Fetches GET {url}/proxy/whitelist with the X-Proxy-Key header and ETag caching. */
public final class RemoteClient {
    public static final class Result {
        public final boolean notModified;
        public final String version;
        public final String etag;
        public final List<Entry> entries;

        Result(boolean notModified, String version, String etag, List<Entry> entries) {
            this.notModified = notModified;
            this.version = version;
            this.etag = etag;
            this.entries = entries;
        }
    }

    private final HttpClient http;
    private final URI endpoint;
    private final String apiKey;
    private final Duration timeout;

    public RemoteClient(String baseUrl, String apiKey, Duration timeout) {
        if (baseUrl == null || baseUrl.isBlank()) throw new IllegalArgumentException("backend.url is not set");
        if (apiKey == null || apiKey.isBlank()) throw new IllegalArgumentException("backend api key is not set");
        String b = baseUrl.endsWith("/") ? baseUrl.substring(0, baseUrl.length() - 1) : baseUrl;
        this.endpoint = URI.create(b + "/proxy/whitelist");
        if (!"https".equals(endpoint.getScheme()) && !isLocal(endpoint)) {
            throw new IllegalArgumentException("backend.url must use https (http only for localhost)");
        }
        this.apiKey = apiKey;
        this.timeout = timeout;
        this.http = HttpClient.newBuilder().connectTimeout(timeout).followRedirects(HttpClient.Redirect.NEVER).build();
    }

    private static boolean isLocal(URI u) {
        String h = u.getHost();
        return "http".equals(u.getScheme()) && ("localhost".equals(h) || "127.0.0.1".equals(h));
    }

    /** @param etag previous ETag or null */
    public Result fetch(String etag) throws IOException, InterruptedException {
        HttpRequest.Builder b = HttpRequest.newBuilder(endpoint)
                .timeout(timeout)
                .header("X-Proxy-Key", apiKey)
                .header("Accept", "application/json")
                .header("User-Agent", "BukWhitelist")
                .GET();
        if (etag != null && !etag.isEmpty()) b.header("If-None-Match", etag);
        HttpResponse<String> resp = http.send(b.build(), HttpResponse.BodyHandlers.ofString());
        String newEtag = resp.headers().firstValue("ETag").orElse(null);
        if (resp.statusCode() == 304) return new Result(true, null, etag, null);
        if (resp.statusCode() != 200) {
            throw new IOException("backend answered HTTP " + resp.statusCode());
        }
        JsonObject o;
        try {
            JsonElement el = JsonParser.parseString(resp.body());
            o = el.getAsJsonObject();
        } catch (RuntimeException e) {
            throw new IOException("backend sent invalid JSON", e);
        }
        if (!o.has("entries") || !o.get("entries").isJsonArray()) {
            throw new IOException("backend response has no entries array");
        }
        String version = o.has("version") ? o.get("version").getAsString() : "";
        return new Result(false, version, newEtag, LocalStore.parseEntries(o.getAsJsonArray("entries")));
    }
}
