// Package microsoft resolves a Microsoft OAuth authorization code into the Minecraft
// identities of that account: the Xbox XUID and gamertag (Bedrock) and, if the account
// owns Java Edition, the Java profile UUID and name.
//
// Tokens obtained on the way are used once and never stored.
package microsoft

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Config holds the Azure app registration and the upstream endpoints. The endpoint
// fields default to the real services and exist so tests can point them at a fake.
type Config struct {
	ClientID     string
	ClientSecret string
	// RedirectURIs is the allowlist of redirect URIs registered on the Azure app.
	RedirectURIs []string

	TokenURL      string
	XboxUserURL   string
	XSTSURL       string
	MinecraftURL  string // base, e.g. https://api.minecraftservices.com
	HTTPTimeout   time.Duration
	HTTPTransport http.RoundTripper
}

const (
	defaultTokenURL     = "https://login.microsoftonline.com/consumers/oauth2/v2.0/token"
	defaultXboxUserURL  = "https://user.auth.xboxlive.com/user/authenticate"
	defaultXSTSURL      = "https://xsts.auth.xboxlive.com/xsts/authorize"
	defaultMinecraftURL = "https://api.minecraftservices.com"

	// Scope requested by the web client. No offline_access: no refresh token is wanted.
	Scope = "XboxLive.signin"

	rpXboxLive  = "http://xboxlive.com"
	rpMinecraft = "rp://api.minecraftservices.com/"
)

// Identity is what one Microsoft account maps to.
type Identity struct {
	XUID     string
	Gamertag string
	// JavaUUID is the dashed Mojang profile UUID; empty if the account has no Java profile.
	JavaUUID string
	JavaName string
	// JavaUnavailable explains why the Java lookup gave nothing ("no_profile",
	// "minecraft_api_forbidden"); empty when JavaUUID is set.
	JavaUnavailable string
}

// Error is a user-facing failure with a stable code.
type Error struct {
	Code    string `json:"error"`
	Message string `json:"message"`
	// Status is the HTTP status the API should answer with.
	Status int    `json:"-"`
	cause  error  `json:"-"`
	detail string `json:"-"`
}

func (e *Error) Error() string {
	s := e.Code + ": " + e.Message
	if e.detail != "" {
		s += " (" + e.detail + ")"
	}
	if e.cause != nil {
		s += ": " + e.cause.Error()
	}
	return s
}

func (e *Error) Unwrap() error { return e.cause }

// Stable error codes.
const (
	ErrCodeNotConfigured   = "not_configured"
	ErrCodeBadRedirect     = "bad_redirect_uri"
	ErrCodeInvalidGrant    = "invalid_grant"
	ErrCodeNoXboxAccount   = "no_xbox_account"
	ErrCodeChildAccount    = "child_account"
	ErrCodeCountry         = "country_not_supported"
	ErrCodeAdultVerify     = "adult_verification_required"
	ErrCodeBanned          = "xbox_banned"
	ErrCodeUpstream        = "upstream_error"
	JavaNoProfile          = "no_profile"
	JavaAPIForbidden       = "minecraft_api_forbidden"
	JavaUpstreamUnavailble = "minecraft_api_unavailable"
)

// Client talks to Microsoft, Xbox Live and Minecraft services.
type Client struct {
	cfg  Config
	http *http.Client
}

// New returns a client with defaults filled in.
func New(cfg Config) *Client {
	if cfg.TokenURL == "" {
		cfg.TokenURL = defaultTokenURL
	}
	if cfg.XboxUserURL == "" {
		cfg.XboxUserURL = defaultXboxUserURL
	}
	if cfg.XSTSURL == "" {
		cfg.XSTSURL = defaultXSTSURL
	}
	if cfg.MinecraftURL == "" {
		cfg.MinecraftURL = defaultMinecraftURL
	}
	if cfg.HTTPTimeout == 0 {
		cfg.HTTPTimeout = 15 * time.Second
	}
	return &Client{cfg: cfg, http: &http.Client{Timeout: cfg.HTTPTimeout, Transport: cfg.HTTPTransport}}
}

// Configured reports whether the Azure app values are present.
func (c *Client) Configured() bool {
	return c.cfg.ClientID != "" && c.cfg.ClientSecret != "" && len(c.cfg.RedirectURIs) > 0
}

func (c *Client) redirectAllowed(uri string) bool {
	for _, u := range c.cfg.RedirectURIs {
		if u != "" && u == uri {
			return true
		}
	}
	return false
}

// Resolve exchanges the authorization code and returns the account's identities.
func (c *Client) Resolve(ctx context.Context, code, codeVerifier, redirectURI string) (*Identity, error) {
	if !c.Configured() {
		return nil, &Error{Code: ErrCodeNotConfigured, Message: "Microsoft login is not configured on the server", Status: 503}
	}
	if !c.redirectAllowed(redirectURI) {
		return nil, &Error{Code: ErrCodeBadRedirect, Message: "redirect URI is not allowed", Status: 400}
	}
	if code == "" {
		return nil, &Error{Code: ErrCodeInvalidGrant, Message: "missing authorization code", Status: 400}
	}

	msToken, err := c.exchangeCode(ctx, code, codeVerifier, redirectURI)
	if err != nil {
		return nil, err
	}
	userToken, err := c.xboxUserToken(ctx, msToken)
	if err != nil {
		return nil, err
	}

	xbl, err := c.xsts(ctx, userToken, rpXboxLive)
	if err != nil {
		return nil, err
	}
	if xbl.claims.XID == "" {
		return nil, &Error{Code: ErrCodeUpstream, Message: "Xbox Live did not return an XUID", Status: 502}
	}
	if _, perr := strconv.ParseUint(xbl.claims.XID, 10, 64); perr != nil {
		return nil, &Error{Code: ErrCodeUpstream, Message: "Xbox Live returned an invalid XUID", Status: 502}
	}
	id := &Identity{XUID: xbl.claims.XID, Gamertag: xbl.claims.Gamertag}

	// Java: failures here do not fail the link; Bedrock still works.
	mc, err := c.xsts(ctx, userToken, rpMinecraft)
	if err != nil {
		id.JavaUnavailable = JavaUpstreamUnavailble
		return id, nil
	}
	mcToken, status, err := c.minecraftLogin(ctx, mc.claims.UHS, mc.token)
	switch {
	case err != nil:
		id.JavaUnavailable = JavaUpstreamUnavailble
		return id, nil
	case status == http.StatusForbidden || status == http.StatusUnauthorized:
		id.JavaUnavailable = JavaAPIForbidden
		return id, nil
	case status != http.StatusOK:
		id.JavaUnavailable = JavaUpstreamUnavailble
		return id, nil
	}
	prof, status, err := c.minecraftProfile(ctx, mcToken)
	switch {
	case err != nil:
		id.JavaUnavailable = JavaUpstreamUnavailble
	case status == http.StatusNotFound:
		id.JavaUnavailable = JavaNoProfile
	case status != http.StatusOK || prof.ID == "":
		id.JavaUnavailable = JavaUpstreamUnavailble
	default:
		u, derr := DashUUID(prof.ID)
		if derr != nil {
			id.JavaUnavailable = JavaUpstreamUnavailble
		} else {
			id.JavaUUID = u
			id.JavaName = prof.Name
		}
	}
	return id, nil
}

func (c *Client) exchangeCode(ctx context.Context, code, verifier, redirectURI string) (string, error) {
	form := url.Values{}
	form.Set("client_id", c.cfg.ClientID)
	form.Set("client_secret", c.cfg.ClientSecret)
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", redirectURI)
	form.Set("scope", Scope)
	if verifier != "" {
		form.Set("code_verifier", verifier)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	var out struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
		Description string `json:"error_description"`
	}
	status, err := c.doJSON(req, &out)
	if err != nil {
		return "", &Error{Code: ErrCodeUpstream, Message: "could not reach Microsoft", Status: 502, cause: err}
	}
	if status != http.StatusOK || out.AccessToken == "" {
		if out.Error == "invalid_grant" || status == http.StatusBadRequest {
			return "", &Error{Code: ErrCodeInvalidGrant, Message: "the Microsoft login expired or was already used, please try again", Status: 400, detail: out.Error}
		}
		return "", &Error{Code: ErrCodeUpstream, Message: "Microsoft login failed", Status: 502, detail: fmt.Sprintf("status %d %s", status, out.Error)}
	}
	return out.AccessToken, nil
}

type xuiClaims struct {
	UHS      string `json:"uhs"`
	XID      string `json:"xid"`
	Gamertag string `json:"gtg"`
}

type xboxTokenResponse struct {
	Token         string `json:"Token"`
	DisplayClaims struct {
		XUI []xuiClaims `json:"xui"`
	} `json:"DisplayClaims"`
	XErr     json.Number `json:"XErr"`
	Message  string      `json:"Message"`
	Redirect string      `json:"Redirect"`
}

func (c *Client) xboxUserToken(ctx context.Context, msToken string) (string, error) {
	body := map[string]any{
		"Properties": map[string]any{
			"AuthMethod": "RPS",
			"SiteName":   "user.auth.xboxlive.com",
			"RpsTicket":  "d=" + msToken,
		},
		"RelyingParty": "http://auth.xboxlive.com",
		"TokenType":    "JWT",
	}
	var out xboxTokenResponse
	status, err := c.postJSON(ctx, c.cfg.XboxUserURL, body, nil, &out)
	if err != nil {
		return "", &Error{Code: ErrCodeUpstream, Message: "could not reach Xbox Live", Status: 502, cause: err}
	}
	if status != http.StatusOK || out.Token == "" {
		return "", &Error{Code: ErrCodeUpstream, Message: "Xbox Live sign-in failed", Status: 502, detail: fmt.Sprintf("status %d", status)}
	}
	return out.Token, nil
}

type xstsResult struct {
	token  string
	claims xuiClaims
}

func (c *Client) xsts(ctx context.Context, userToken, relyingParty string) (*xstsResult, error) {
	body := map[string]any{
		"Properties": map[string]any{
			"SandboxId":  "RETAIL",
			"UserTokens": []string{userToken},
		},
		"RelyingParty": relyingParty,
		"TokenType":    "JWT",
	}
	var out xboxTokenResponse
	status, err := c.postJSON(ctx, c.cfg.XSTSURL, body, nil, &out)
	if err != nil {
		return nil, &Error{Code: ErrCodeUpstream, Message: "could not reach Xbox Live", Status: 502, cause: err}
	}
	if status == http.StatusUnauthorized {
		return nil, xstsError(out.XErr.String())
	}
	if status != http.StatusOK || out.Token == "" || len(out.DisplayClaims.XUI) == 0 {
		return nil, &Error{Code: ErrCodeUpstream, Message: "Xbox Live authorization failed", Status: 502, detail: fmt.Sprintf("status %d", status)}
	}
	return &xstsResult{token: out.Token, claims: out.DisplayClaims.XUI[0]}, nil
}

// xstsError maps XSTS XErr codes to user-facing errors.
func xstsError(xerr string) *Error {
	switch xerr {
	case "2148916233":
		return &Error{Code: ErrCodeNoXboxAccount, Message: "this Microsoft account has no Xbox profile yet; sign in once at xbox.com or in Minecraft, then try again", Status: 400}
	case "2148916238":
		return &Error{Code: ErrCodeChildAccount, Message: "this is a child account; an adult must add it to a Microsoft family group first", Status: 400}
	case "2148916235":
		return &Error{Code: ErrCodeCountry, Message: "Xbox Live is not available in this account's country", Status: 400}
	case "2148916236", "2148916237":
		return &Error{Code: ErrCodeAdultVerify, Message: "the account needs adult verification on xbox.com", Status: 400}
	case "2148916227":
		return &Error{Code: ErrCodeBanned, Message: "this account is banned from Xbox Live", Status: 400}
	}
	return &Error{Code: ErrCodeUpstream, Message: "Xbox Live refused the sign-in", Status: 502, detail: "XErr " + xerr}
}

func (c *Client) minecraftLogin(ctx context.Context, uhs, xstsToken string) (string, int, error) {
	body := map[string]any{"identityToken": "XBL3.0 x=" + uhs + ";" + xstsToken}
	var out struct {
		AccessToken string `json:"access_token"`
	}
	status, err := c.postJSON(ctx, strings.TrimRight(c.cfg.MinecraftURL, "/")+"/authentication/login_with_xbox", body, nil, &out)
	if err != nil {
		return "", 0, err
	}
	if status == http.StatusOK && out.AccessToken == "" {
		return "", 502, nil
	}
	return out.AccessToken, status, nil
}

type mcProfile struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (c *Client) minecraftProfile(ctx context.Context, mcToken string) (*mcProfile, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(c.cfg.MinecraftURL, "/")+"/minecraft/profile", nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+mcToken)
	req.Header.Set("Accept", "application/json")
	var out mcProfile
	status, err := c.doJSON(req, &out)
	return &out, status, err
}

func (c *Client) postJSON(ctx context.Context, u string, body any, headers map[string]string, out any) (int, error) {
	b, err := json.Marshal(body)
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(b))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("x-xbl-contract-version", "1")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	return c.doJSON(req, out)
}

// doJSON sends the request and decodes a JSON body (if any) into out. Non-2xx statuses
// are returned, not turned into errors; err is only transport or decode failure on 2xx.
func (c *Client) doJSON(req *http.Request, out any) (int, error) {
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return resp.StatusCode, err
	}
	if len(bytes.TrimSpace(data)) > 0 {
		if derr := json.Unmarshal(data, out); derr != nil && resp.StatusCode/100 == 2 {
			return resp.StatusCode, derr
		}
	}
	return resp.StatusCode, nil
}

// DashUUID turns a 32 hex digit UUID into the dashed form; dashed input is normalised.
func DashUUID(s string) (string, error) {
	h := strings.ToLower(strings.ReplaceAll(s, "-", ""))
	if len(h) != 32 {
		return "", errors.New("uuid must have 32 hex digits")
	}
	for _, r := range h {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')) {
			return "", errors.New("uuid has non-hex characters")
		}
	}
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32], nil
}
