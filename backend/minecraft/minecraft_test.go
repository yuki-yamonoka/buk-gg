package minecraft

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/fredrikved/buk-gg/backend/auth0"
	"github.com/fredrikved/buk-gg/backend/common"
	"github.com/fredrikved/buk-gg/backend/microsoft"
	"github.com/gin-gonic/gin"
)

func TestFloodgateUUID(t *testing.T) {
	// Matches Java's new UUID(0, 2535428649261934L).
	got, err := FloodgateUUID("2535428649261934")
	if err != nil || got != "00000000-0000-0000-0009-01f57bfe1b6e" {
		t.Fatalf("got %q %v", got, err)
	}
	if _, err := FloodgateUUID("abc"); err == nil {
		t.Fatal("want error for non-numeric xuid")
	}
	if _, err := FloodgateUUID("-1"); err == nil {
		t.Fatal("want error for negative xuid")
	}
}

func TestFloodgateName(t *testing.T) {
	if n := FloodgateName(".", "Cool Gamer", true); n != ".Cool_Gamer" {
		t.Fatal(n)
	}
	if n := FloodgateName(".", "Cool Gamer", false); n != ".Cool Gamer" {
		t.Fatal(n)
	}
	if n := FloodgateName(".", "ABCDEFGHIJKLMNOPQ", true); n != ".ABCDEFGHIJKLMNO" || len(n) != 16 {
		t.Fatal(n)
	}
}

func TestMemoryStoreLinkRules(t *testing.T) {
	ctx := context.Background()
	s := NewMemoryStore()
	t0 := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
	l := common.MinecraftLink{XUID: "1", Gamertag: "a", FloodgateUUID: "f1", LinkedAt: t0, UpdatedAt: t0}
	if _, err := s.Link(ctx, "p1", l, 2); err != nil {
		t.Fatal(err)
	}
	// Same account to another person is refused.
	if _, err := s.Link(ctx, "p2", l, 2); !errors.Is(err, ErrLinkedElsewhere) {
		t.Fatalf("want ErrLinkedElsewhere, got %v", err)
	}
	// Relink by the same person refreshes, keeps LinkedAt, no duplicate.
	l2 := l
	l2.Gamertag = "renamed"
	l2.LinkedAt = t0.Add(time.Hour)
	l2.UpdatedAt = t0.Add(time.Hour)
	st, err := s.Link(ctx, "p1", l2, 2)
	if err != nil || len(st.Minecraft) != 1 || st.Minecraft[0].Gamertag != "renamed" || !st.Minecraft[0].LinkedAt.Equal(t0) {
		t.Fatalf("relink wrong: %+v %v", st, err)
	}
	if _, err := s.Link(ctx, "p1", common.MinecraftLink{XUID: "2"}, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Link(ctx, "p1", common.MinecraftLink{XUID: "3"}, 2); !errors.Is(err, ErrTooMany) {
		t.Fatalf("want ErrTooMany, got %v", err)
	}
	// Unlink frees the account for someone else.
	if _, err := s.Unlink(ctx, "p1", "1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Link(ctx, "p2", l, 2); err != nil {
		t.Fatalf("after unlink: %v", err)
	}
	// p1 unlinking an account owned by p2 does nothing to p2.
	if _, err := s.Unlink(ctx, "p1", "1"); err != nil {
		t.Fatal(err)
	}
	all, _ := s.All(ctx)
	if len(all) != 2 || all[0].PersonID != "p2" {
		t.Fatalf("index wrong: %+v", all)
	}
}

func TestBuildEntries(t *testing.T) {
	recs := []common.MinecraftLinkRecord{
		{PersonID: "p1", Link: common.MinecraftLink{XUID: "1", FloodgateUUID: "00000000-0000-0000-0000-000000000001", FloodgateName: ".a", JavaUUID: "069A79F4-44E9-4726-A5BE-FCA90E38AAF5", JavaName: "Notch"}},
		{PersonID: "p2", Link: common.MinecraftLink{XUID: "2", FloodgateUUID: "00000000-0000-0000-0000-000000000002", FloodgateName: ".b"}},
	}
	e := BuildEntries(recs)
	if len(e) != 3 {
		t.Fatalf("want 3 entries, got %+v", e)
	}
	if e[2].UUID != "069a79f4-44e9-4726-a5be-fca90e38aaf5" || e[2].Platform != "java" {
		t.Fatalf("java entry wrong (lowercase, sorted): %+v", e)
	}
	if Version(e) != Version(BuildEntries(recs)) {
		t.Fatal("version not stable")
	}
}

type fakeResolver struct {
	id  *microsoft.Identity
	err error
}

func (f *fakeResolver) Resolve(context.Context, string, string, string) (*microsoft.Identity, error) {
	return f.id, f.err
}

func newRouter(h *Handlers, person string, member bool) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		if person != "" {
			c.Set(auth0.CtxPersonID, person)
			c.Set(auth0.CtxIsBCCMember, member)
		}
	})
	h.Register(r)
	return r
}

func do(r http.Handler, method, path string, body any, headers map[string]string) *httptest.ResponseRecorder {
	var b []byte
	if body != nil {
		b, _ = json.Marshal(body)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(b))
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestLinkAndProxyFlow(t *testing.T) {
	store := NewMemoryStore()
	res := &fakeResolver{id: &microsoft.Identity{XUID: "2535428649261934", Gamertag: "Cool Gamer", JavaUUID: "069a79f4-44e9-4726-a5be-fca90e38aaf5", JavaName: "Notch"}}
	h := NewHandlers(res, store, Config{ProxyAPIKey: "k3y", RequireMembership: true, FloodgatePrefix: ".", FloodgateReplaceSpaces: true})

	// Not logged in.
	if w := do(newRouter(h, "", false), "POST", "/minecraft/link", map[string]string{"code": "c"}, nil); w.Code != 401 {
		t.Fatalf("anon link: %d", w.Code)
	}
	// Not a member.
	if w := do(newRouter(h, "42", false), "POST", "/minecraft/link", map[string]string{"code": "c"}, nil); w.Code != 403 {
		t.Fatalf("non-member link: %d", w.Code)
	}

	r := newRouter(h, "42", true)
	w := do(r, "POST", "/minecraft/link", map[string]string{"code": "c", "codeVerifier": "v", "redirectUri": "https://buk.gg/minecraft"}, nil)
	if w.Code != 200 {
		t.Fatalf("link: %d %s", w.Code, w.Body)
	}
	var lr LinkResponse
	_ = json.Unmarshal(w.Body.Bytes(), &lr)
	if lr.Link == nil || lr.Link.FloodgateUUID != "00000000-0000-0000-0009-01f57bfe1b6e" || lr.Link.FloodgateName != ".Cool_Gamer" || len(lr.Settings.Minecraft) != 1 {
		t.Fatalf("link response wrong: %s", w.Body)
	}

	// Proxy endpoint: key required.
	if w := do(r, "GET", "/proxy/whitelist", nil, nil); w.Code != 401 {
		t.Fatalf("no key: %d", w.Code)
	}
	if w := do(r, "GET", "/proxy/whitelist", nil, map[string]string{"X-Proxy-Key": "wrong"}); w.Code != 401 {
		t.Fatalf("wrong key: %d", w.Code)
	}
	w = do(r, "GET", "/proxy/whitelist", nil, map[string]string{"X-Proxy-Key": "k3y"})
	if w.Code != 200 {
		t.Fatalf("proxy: %d", w.Code)
	}
	var wl WhitelistResponse
	_ = json.Unmarshal(w.Body.Bytes(), &wl)
	if len(wl.Entries) != 2 || wl.Version == "" {
		t.Fatalf("proxy body wrong: %s", w.Body)
	}
	if bytes.Contains(w.Body.Bytes(), []byte("42")) {
		t.Fatal("proxy response leaks the BCC person id")
	}
	etag := w.Header().Get("ETag")
	if w := do(r, "GET", "/proxy/whitelist", nil, map[string]string{"X-Proxy-Key": "k3y", "If-None-Match": etag}); w.Code != 304 {
		t.Fatalf("etag: %d", w.Code)
	}

	// Another person cannot take the same Microsoft account.
	if w := do(newRouter(h, "43", true), "POST", "/minecraft/link", map[string]string{"code": "c", "redirectUri": "x"}, nil); w.Code != 409 {
		t.Fatalf("conflict: %d %s", w.Code, w.Body)
	}

	// Unlink, then the proxy list is empty and the ETag changes.
	if w := do(r, "DELETE", "/minecraft/link/2535428649261934", nil, nil); w.Code != 200 {
		t.Fatalf("unlink: %d", w.Code)
	}
	w = do(r, "GET", "/proxy/whitelist", nil, map[string]string{"X-Proxy-Key": "k3y", "If-None-Match": etag})
	_ = json.Unmarshal(w.Body.Bytes(), &wl)
	if w.Code != 200 || len(wl.Entries) != 0 {
		t.Fatalf("after unlink: %d %s", w.Code, w.Body)
	}
}

func TestLinkUpstreamErrorAndRateLimit(t *testing.T) {
	res := &fakeResolver{err: &microsoft.Error{Code: microsoft.ErrCodeChildAccount, Message: "child", Status: 400}}
	h := NewHandlers(res, NewMemoryStore(), Config{})
	r := newRouter(h, "7", false)
	w := do(r, "POST", "/minecraft/link", map[string]string{"code": "c"}, nil)
	if w.Code != 400 || !bytes.Contains(w.Body.Bytes(), []byte(microsoft.ErrCodeChildAccount)) {
		t.Fatalf("got %d %s", w.Code, w.Body)
	}
	for i := 0; i < 4; i++ {
		do(r, "POST", "/minecraft/link", map[string]string{"code": "c"}, nil)
	}
	if w := do(r, "POST", "/minecraft/link", map[string]string{"code": "c"}, nil); w.Code != 429 {
		t.Fatalf("want 429 after 5 attempts, got %d", w.Code)
	}
}

func TestProxyDisabledWithoutKey(t *testing.T) {
	h := NewHandlers(&fakeResolver{}, NewMemoryStore(), Config{})
	if w := do(newRouter(h, "", false), "GET", "/proxy/whitelist", nil, map[string]string{"X-Proxy-Key": ""}); w.Code != 404 {
		t.Fatalf("got %d", w.Code)
	}
}

func TestProxyRateLimit(t *testing.T) {
	h := NewHandlers(&fakeResolver{}, NewMemoryStore(), Config{ProxyAPIKey: "k"})
	r := newRouter(h, "", false)
	for i := 0; i < 30; i++ {
		do(r, "GET", "/proxy/whitelist", nil, map[string]string{"X-Proxy-Key": "bad"})
	}
	if w := do(r, "GET", "/proxy/whitelist", nil, map[string]string{"X-Proxy-Key": "k"}); w.Code != 429 {
		t.Fatalf("got %d", w.Code)
	}
}
