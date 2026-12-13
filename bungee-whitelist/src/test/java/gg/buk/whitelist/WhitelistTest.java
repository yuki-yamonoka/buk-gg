package gg.buk.whitelist;

import static org.junit.jupiter.api.Assertions.*;

import com.sun.net.httpserver.HttpServer;
import java.io.IOException;
import java.io.OutputStream;
import java.net.InetSocketAddress;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.time.Clock;
import java.time.Duration;
import java.time.Instant;
import java.time.ZoneOffset;
import java.util.List;
import java.util.UUID;
import java.util.concurrent.atomic.AtomicInteger;
import java.util.concurrent.atomic.AtomicReference;
import java.util.logging.Logger;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;

class WhitelistTest {
    static final UUID NOTCH = UUID.fromString("069a79f4-44e9-4726-a5be-fca90e38aaf5");
    static final UUID BEDROCK = UUID.fromString("00000000-0000-0000-0009-01f57bfe1b6e");
    static final UUID STRANGER = UUID.fromString("11111111-2222-4333-8444-555555555555");
    static final Logger LOG = Logger.getLogger("test");

    @TempDir Path dir;
    HttpServer server;

    @AfterEach
    void stop() {
        if (server != null) server.stop(0);
    }

    @Test
    void floodgateUuidMatchesBackend() {
        assertEquals(BEDROCK, Floodgate.uuidFromXuid("2535428649261934"));
        assertTrue(Floodgate.isBedrockUuid(BEDROCK));
        assertFalse(Floodgate.isBedrockUuid(NOTCH));
        assertEquals(".Cool_Gamer", Floodgate.displayName(".", "Cool Gamer"));
        assertEquals(16, Floodgate.displayName(".", "ABCDEFGHIJKLMNOPQ").length());
        assertEquals(NOTCH, Floodgate.parseUuid("069a79f444e94726a5befca90e38aaf5"));
        assertNull(Floodgate.parseUuid("Notch"));
    }

    @Test
    void decisionOrderAndNoData() {
        WhitelistState s = new WhitelistState();
        assertEquals(WhitelistState.Result.DENIED_NO_DATA, s.check(NOTCH, false));
        assertEquals(WhitelistState.Result.ALLOWED_NO_DATA, s.check(NOTCH, true));
        s.add(WhitelistState.Source.BYPASS, new Entry(STRANGER, "op", null));
        assertEquals(WhitelistState.Result.ALLOWED_BYPASS, s.check(STRANGER, false));
        s.setRemote(List.of(new Entry(NOTCH, "Notch", "java"), new Entry(BEDROCK, ".Cool_Gamer", "bedrock")), "v1");
        assertEquals(WhitelistState.Result.ALLOWED_REMOTE, s.check(NOTCH, false));
        assertEquals(WhitelistState.Result.ALLOWED_REMOTE, s.check(BEDROCK, false));
        assertEquals(WhitelistState.Result.DENIED, s.check(UUID.randomUUID(), true));
        s.add(WhitelistState.Source.MANUAL, new Entry(NOTCH, "Notch", null));
        assertEquals(WhitelistState.Result.ALLOWED_MANUAL, s.check(NOTCH, false));
    }

    @Test
    void localStoreRoundTripAndVanillaImport() throws IOException {
        LocalStore st = new LocalStore(dir);
        assertNull(st.loadCache());
        st.saveCache(new LocalStore.Cache("v1", Instant.parse("2026-12-13T12:00:00Z"), List.of(new Entry(NOTCH, "Notch", "java"))));
        LocalStore.Cache c = st.loadCache();
        assertEquals("v1", c.version);
        assertEquals(List.of(new Entry(NOTCH, "Notch", "java")), c.entries);
        st.saveLists(new LocalStore.Lists(List.of(new Entry(BEDROCK, ".x", null)), List.of(new Entry(STRANGER, "op", null))));
        LocalStore.Lists l = st.loadLists();
        assertEquals(BEDROCK, l.manual.get(0).uuid);
        assertEquals("bedrock", l.manual.get(0).platform);
        assertEquals(STRANGER, l.bypass.get(0).uuid);
        assertFalse(Files.exists(dir.resolve("lists.json.tmp")));

        Path wl = dir.resolve("whitelist.json");
        Files.writeString(wl, "[{\"uuid\":\"069a79f4-44e9-4726-a5be-fca90e38aaf5\",\"name\":\"Notch\"},{\"uuid\":\"bad\",\"name\":\"x\"}]");
        List<Entry> imported = LocalStore.readVanillaWhitelist(wl);
        assertEquals(1, imported.size());
        assertEquals("java", imported.get(0).platform);

        Files.writeString(st.listsFile(), "{not json");
        assertThrows(IOException.class, st::loadLists);
    }

    private String startBackend(AtomicReference<String> body, AtomicInteger status, AtomicReference<String> gotKey, AtomicReference<String> gotInm) throws IOException {
        server = HttpServer.create(new InetSocketAddress("127.0.0.1", 0), 0);
        server.createContext("/proxy/whitelist", ex -> {
            gotKey.set(ex.getRequestHeaders().getFirst("X-Proxy-Key"));
            gotInm.set(ex.getRequestHeaders().getFirst("If-None-Match"));
            String b = body.get();
            String etag = "\"" + Integer.toHexString(b.hashCode()) + "\"";
            ex.getResponseHeaders().add("ETag", etag);
            if (status.get() == 200 && etag.equals(gotInm.get())) {
                ex.sendResponseHeaders(304, -1);
                ex.close();
                return;
            }
            byte[] out = b.getBytes(StandardCharsets.UTF_8);
            ex.sendResponseHeaders(status.get(), out.length);
            try (OutputStream os = ex.getResponseBody()) { os.write(out); }
        });
        server.start();
        return "http://127.0.0.1:" + server.getAddress().getPort();
    }

    @Test
    void syncerFetchCacheEtagAndOutage() throws IOException {
        AtomicReference<String> body = new AtomicReference<>("{\"version\":\"v1\",\"entries\":[{\"uuid\":\"069a79f4-44e9-4726-a5be-fca90e38aaf5\",\"name\":\"Notch\",\"platform\":\"java\"},{\"uuid\":\"00000000-0000-0000-0009-01f57bfe1b6e\",\"name\":\".Cool_Gamer\",\"platform\":\"bedrock\"}]}");
        AtomicInteger status = new AtomicInteger(200);
        AtomicReference<String> key = new AtomicReference<>();
        AtomicReference<String> inm = new AtomicReference<>();
        String url = startBackend(body, status, key, inm);

        WhitelistState state = new WhitelistState();
        LocalStore store = new LocalStore(dir);
        Clock clock = Clock.fixed(Instant.parse("2026-12-13T12:00:00Z"), ZoneOffset.UTC);
        Syncer sy = new Syncer(state, store, new RemoteClient(url, "s3cret", Duration.ofSeconds(5)), false, LOG, clock);

        assertTrue(sy.refresh().startsWith("updated (2"));
        assertEquals("s3cret", key.get());
        assertNull(inm.get());
        assertEquals(WhitelistState.Result.ALLOWED_REMOTE, state.check(BEDROCK, false));
        assertEquals(2, store.loadCache().entries.size());

        // Second fetch sends the ETag and gets 304.
        assertTrue(sy.refresh().startsWith("unchanged"));
        assertNotNull(inm.get());

        // Backend down: state is kept.
        status.set(500);
        body.set("oops");
        assertTrue(sy.refresh().startsWith("failed"));
        assertEquals(2, state.remoteSize());

        // Backend sends an empty list: refused while the cache has entries.
        status.set(200);
        body.set("{\"version\":\"v0\",\"entries\":[]}");
        assertTrue(sy.refresh().contains("empty list"));
        assertEquals(2, state.remoteSize());

        // Proxy restart while the backend is down: the cache is used.
        status.set(503);
        WhitelistState fresh = new WhitelistState();
        Syncer sy2 = new Syncer(fresh, store, new RemoteClient(url, "s3cret", Duration.ofSeconds(5)), false, LOG, clock);
        assertTrue(sy2.loadCache());
        assertTrue(sy2.refresh().startsWith("failed"));
        assertEquals(WhitelistState.Result.ALLOWED_REMOTE, fresh.check(NOTCH, false));
        assertEquals(WhitelistState.Result.DENIED, fresh.check(STRANGER, false));

        // Removal in the backend propagates.
        status.set(200);
        body.set("{\"version\":\"v2\",\"entries\":[{\"uuid\":\"069a79f4-44e9-4726-a5be-fca90e38aaf5\",\"name\":\"Notch\"}]}");
        assertTrue(sy2.refresh().startsWith("updated (1"));
        assertEquals(WhitelistState.Result.DENIED, fresh.check(BEDROCK, false));
    }

    @Test
    void remoteClientRejectsPlainHttpAndMissingKey() {
        assertThrows(IllegalArgumentException.class, () -> new RemoteClient("http://example.com", "k", Duration.ofSeconds(1)));
        assertThrows(IllegalArgumentException.class, () -> new RemoteClient("https://example.com", "", Duration.ofSeconds(1)));
        new RemoteClient("https://example.com/", "k", Duration.ofSeconds(1));
    }

    @Test
    void nameResolver() throws Exception {
        server = HttpServer.create(new InetSocketAddress("127.0.0.1", 0), 0);
        server.createContext("/mojang/", ex -> {
            String name = ex.getRequestURI().getPath().substring("/mojang/".length());
            byte[] out = "{\"id\":\"069a79f444e94726a5befca90e38aaf5\",\"name\":\"Notch\"}".getBytes();
            if (!name.equalsIgnoreCase("notch")) { ex.sendResponseHeaders(404, -1); ex.close(); return; }
            ex.sendResponseHeaders(200, out.length);
            try (OutputStream os = ex.getResponseBody()) { os.write(out); }
        });
        server.createContext("/xuid/", ex -> {
            String gt = ex.getRequestURI().getPath().substring("/xuid/".length());
            byte[] out = gt.equals("Cool Gamer") ? "{\"xuid\":2535428649261934}".getBytes() : "{}".getBytes();
            ex.sendResponseHeaders(200, out.length);
            try (OutputStream os = ex.getResponseBody()) { os.write(out); }
        });
        server.start();
        String base = "http://127.0.0.1:" + server.getAddress().getPort();
        NameResolver r = new NameResolver(base + "/mojang/", base + "/xuid/", ".", Duration.ofSeconds(5));
        assertEquals(new Entry(NOTCH, "Notch", "java"), r.javaByName("notch"));
        assertNull(r.javaByName("nobody"));
        assertThrows(IOException.class, () -> r.javaByName("bad name!"));
        Entry b = r.bedrockByGamertag("Cool Gamer");
        assertEquals(BEDROCK, b.uuid);
        assertEquals(".Cool_Gamer", b.name);
        assertNull(r.bedrockByGamertag("Unknown"));
    }

    @Test
    void backendUnreachableGivesReadableError() throws IOException {
        // Port 1 on localhost: connection refused, which has a null message in the JDK client.
        Syncer sy = new Syncer(new WhitelistState(), new LocalStore(dir), new RemoteClient("http://127.0.0.1:1", "k", Duration.ofSeconds(2)), false, LOG, Clock.systemUTC());
        String r = sy.refresh();
        assertTrue(r.startsWith("failed: "), r);
        assertFalse(r.contains("null"), r);
        assertFalse(sy.lastError().isEmpty());
    }

    @Test
    void kickMessageFormatting() {
        String plain = LoginListener.message("&cHi {name}\\nLink at &bbuk.gg", "Steve", "u").toPlainText();
        assertEquals("Hi Steve\nLink at buk.gg", plain);
    }
}
