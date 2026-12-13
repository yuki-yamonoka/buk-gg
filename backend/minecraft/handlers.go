package minecraft

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/fredrikved/buk-gg/backend/auth0"
	"github.com/fredrikved/buk-gg/backend/common"
	"github.com/fredrikved/buk-gg/backend/microsoft"
	"github.com/fredrikved/buk-gg/backend/ratelimit"
	"github.com/gin-gonic/gin"
)

// Resolver turns an OAuth code into identities (microsoft.Client in production).
type Resolver interface {
	Resolve(ctx context.Context, code, codeVerifier, redirectURI string) (*microsoft.Identity, error)
}

// Config for the Minecraft feature.
type Config struct {
	// ProxyAPIKey authenticates the BungeeCord plugin. Empty disables the proxy endpoint.
	ProxyAPIKey string
	// RequireMembership: only BCC logins with hasMembership may link.
	RequireMembership bool
	// MaxLinks per person (default 2).
	MaxLinks int
	// FloodgatePrefix and FloodgateReplaceSpaces must match floodgate's config.yml.
	FloodgatePrefix        string
	FloodgateReplaceSpaces bool
}

// Handlers serves the link endpoints and the proxy endpoint.
type Handlers struct {
	Resolver   Resolver
	Store      Store
	Config     Config
	LinkLimit  *ratelimit.Limiter
	ProxyLimit *ratelimit.Limiter
	Now        func() time.Time
}

// NewHandlers fills in defaults.
func NewHandlers(r Resolver, s Store, cfg Config) *Handlers {
	if cfg.MaxLinks <= 0 {
		cfg.MaxLinks = 2
	}
	return &Handlers{
		Resolver:   r,
		Store:      s,
		Config:     cfg,
		LinkLimit:  ratelimit.New(5, 10*time.Minute),
		ProxyLimit: ratelimit.New(30, time.Minute),
		Now:        time.Now,
	}
}

// Register adds the routes.
func (h *Handlers) Register(r gin.IRoutes) {
	r.POST("minecraft/link", h.Link)
	r.DELETE("minecraft/link/:xuid", h.Unlink)
	r.GET("proxy/whitelist", h.ProxyWhitelist)
}

type apiError struct {
	Error   string `json:"error"`
	Message string `json:"message"`
}

func fail(ctx *gin.Context, status int, code, msg string) {
	ctx.AbortWithStatusJSON(status, apiError{Error: code, Message: msg})
}

func personID(ctx *gin.Context) (string, bool) {
	v, ok := ctx.Get(auth0.CtxPersonID)
	if !ok {
		return "", false
	}
	s, _ := v.(string)
	if s == "" || s == "0" {
		return "", false
	}
	return s, true
}

type linkRequest struct {
	Code         string `json:"code"`
	CodeVerifier string `json:"codeVerifier"`
	RedirectURI  string `json:"redirectUri"`
}

// LinkResponse is returned by POST minecraft/link.
type LinkResponse struct {
	Settings *common.Settings      `json:"settings"`
	Link     *common.MinecraftLink `json:"link"`
	// JavaUnavailable is set when no Java profile could be linked (see microsoft.Java*).
	JavaUnavailable string `json:"javaUnavailable,omitempty"`
}

// Link handles POST minecraft/link.
func (h *Handlers) Link(ctx *gin.Context) {
	pid, ok := personID(ctx)
	if !ok {
		fail(ctx, http.StatusUnauthorized, "unauthenticated", "log in first")
		return
	}
	if h.Config.RequireMembership {
		if m, _ := ctx.Get(auth0.CtxIsBCCMember); m != true {
			fail(ctx, http.StatusForbidden, "not_member", "only BCC members can be whitelisted")
			return
		}
	}
	if !h.LinkLimit.Allow(pid) {
		fail(ctx, http.StatusTooManyRequests, "rate_limited", "too many attempts, wait a few minutes")
		return
	}
	var req linkRequest
	if err := json.NewDecoder(http.MaxBytesReader(ctx.Writer, ctx.Request.Body, 16<<10)).Decode(&req); err != nil {
		fail(ctx, http.StatusBadRequest, "bad_request", "invalid body")
		return
	}
	id, err := h.Resolver.Resolve(ctx.Request.Context(), req.Code, req.CodeVerifier, req.RedirectURI)
	if err != nil {
		var me *microsoft.Error
		if errors.As(err, &me) {
			if me.Status >= 500 {
				log.Printf("minecraft link for %s: %v", pid, err)
			}
			fail(ctx, me.Status, me.Code, me.Message)
			return
		}
		log.Printf("minecraft link for %s: %v", pid, err)
		fail(ctx, http.StatusBadGateway, "upstream_error", "could not reach Microsoft, try again")
		return
	}
	fuuid, err := FloodgateUUID(id.XUID)
	if err != nil {
		log.Printf("minecraft link for %s: %v", pid, err)
		fail(ctx, http.StatusBadGateway, "upstream_error", "Xbox Live returned an invalid account id")
		return
	}
	now := h.Now().UTC()
	link := common.MinecraftLink{
		XUID:          id.XUID,
		Gamertag:      id.Gamertag,
		FloodgateUUID: fuuid,
		FloodgateName: FloodgateName(h.Config.FloodgatePrefix, id.Gamertag, h.Config.FloodgateReplaceSpaces),
		JavaUUID:      id.JavaUUID,
		JavaName:      id.JavaName,
		LinkedAt:      now,
		UpdatedAt:     now,
	}
	settings, err := h.Store.Link(ctx.Request.Context(), pid, link, h.Config.MaxLinks)
	switch {
	case errors.Is(err, ErrLinkedElsewhere):
		fail(ctx, http.StatusConflict, "linked_elsewhere", "this Microsoft account is already linked to another user")
		return
	case errors.Is(err, ErrTooMany):
		fail(ctx, http.StatusBadRequest, "too_many", "you can link at most 2 Microsoft accounts")
		return
	case err != nil:
		log.Printf("minecraft link store for %s: %v", pid, err)
		fail(ctx, http.StatusInternalServerError, "store_error", "could not save the link")
		return
	}
	var stored *common.MinecraftLink
	for _, l := range settings.Minecraft {
		if l.XUID == link.XUID {
			stored = l
		}
	}
	ctx.JSON(http.StatusOK, LinkResponse{Settings: settings, Link: stored, JavaUnavailable: id.JavaUnavailable})
}

// Unlink handles DELETE minecraft/link/:xuid.
func (h *Handlers) Unlink(ctx *gin.Context) {
	pid, ok := personID(ctx)
	if !ok {
		fail(ctx, http.StatusUnauthorized, "unauthenticated", "log in first")
		return
	}
	xuid := ctx.Param("xuid")
	if _, err := FloodgateUUID(xuid); err != nil {
		fail(ctx, http.StatusBadRequest, "bad_request", "invalid xuid")
		return
	}
	settings, err := h.Store.Unlink(ctx.Request.Context(), pid, xuid)
	if err != nil {
		log.Printf("minecraft unlink for %s: %v", pid, err)
		fail(ctx, http.StatusInternalServerError, "store_error", "could not remove the link")
		return
	}
	ctx.JSON(http.StatusOK, settings)
}

// Entry is one whitelisted UUID as the proxy sees it.
type Entry struct {
	UUID     string `json:"uuid"`
	Name     string `json:"name"`
	Platform string `json:"platform"` // "java" or "bedrock"
}

// WhitelistResponse is the body of GET proxy/whitelist.
type WhitelistResponse struct {
	Version     string    `json:"version"`
	GeneratedAt time.Time `json:"generatedAt"`
	Entries     []Entry   `json:"entries"`
}

// BuildEntries flattens link records into sorted, de-duplicated proxy entries.
func BuildEntries(records []common.MinecraftLinkRecord) []Entry {
	seen := map[string]bool{}
	out := []Entry{}
	add := func(e Entry) {
		if e.UUID == "" || seen[e.UUID] {
			return
		}
		seen[e.UUID] = true
		out = append(out, e)
	}
	for _, r := range records {
		l := r.Link
		if l.JavaUUID != "" {
			add(Entry{UUID: strings.ToLower(l.JavaUUID), Name: l.JavaName, Platform: "java"})
		}
		if l.FloodgateUUID != "" {
			add(Entry{UUID: strings.ToLower(l.FloodgateUUID), Name: l.FloodgateName, Platform: "bedrock"})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UUID < out[j].UUID })
	return out
}

// Version is a content hash of the entries, used as ETag.
func Version(entries []Entry) string {
	b, _ := json.Marshal(entries)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:16])
}

func (h *Handlers) proxyKeyOK(got string) bool {
	want := h.Config.ProxyAPIKey
	if want == "" || got == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

// ProxyWhitelist handles GET proxy/whitelist (header X-Proxy-Key).
func (h *Handlers) ProxyWhitelist(ctx *gin.Context) {
	if h.Config.ProxyAPIKey == "" {
		fail(ctx, http.StatusNotFound, "disabled", "proxy endpoint is not configured")
		return
	}
	if !h.ProxyLimit.Allow(ctx.ClientIP()) {
		fail(ctx, http.StatusTooManyRequests, "rate_limited", "slow down")
		return
	}
	if !h.proxyKeyOK(ctx.GetHeader("X-Proxy-Key")) {
		fail(ctx, http.StatusUnauthorized, "bad_key", "invalid proxy key")
		return
	}
	records, err := h.Store.All(ctx.Request.Context())
	if err != nil {
		log.Printf("proxy whitelist: %v", err)
		fail(ctx, http.StatusInternalServerError, "store_error", "could not read the whitelist")
		return
	}
	entries := BuildEntries(records)
	version := Version(entries)
	etag := `"` + version + `"`
	ctx.Header("ETag", etag)
	ctx.Header("Cache-Control", "no-store")
	if inm := ctx.GetHeader("If-None-Match"); inm != "" && inm == etag {
		ctx.Status(http.StatusNotModified)
		return
	}
	ctx.JSON(http.StatusOK, WhitelistResponse{Version: version, GeneratedAt: h.Now().UTC(), Entries: entries})
}
