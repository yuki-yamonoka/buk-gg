package microsoft

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
)

type fake struct {
	t              *testing.T
	mu             sync.Mutex
	tokenStatus    int
	xstsErr        map[string]string // relying party -> XErr
	mcLoginStatus  int
	profileStatus  int
	gotForm        url.Values
	gotIdentity    string
	gotProfileAuth string
}

func (f *fake) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		f.mu.Lock()
		f.gotForm = r.PostForm
		f.mu.Unlock()
		if f.tokenStatus != 0 && f.tokenStatus != 200 {
			w.WriteHeader(f.tokenStatus)
			_, _ = io.WriteString(w, `{"error":"invalid_grant"}`)
			return
		}
		_, _ = io.WriteString(w, `{"access_token":"ms-token","token_type":"Bearer"}`)
	})
	mux.HandleFunc("/user", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		props := body["Properties"].(map[string]any)
		if props["RpsTicket"] != "d=ms-token" {
			w.WriteHeader(400)
			return
		}
		_, _ = io.WriteString(w, `{"Token":"user-token","DisplayClaims":{"xui":[{"uhs":"hash1"}]}}`)
	})
	mux.HandleFunc("/xsts", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			RelyingParty string
			Properties   struct{ UserTokens []string }
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if len(body.Properties.UserTokens) != 1 || body.Properties.UserTokens[0] != "user-token" {
			w.WriteHeader(400)
			return
		}
		if x := f.xstsErr[body.RelyingParty]; x != "" {
			w.WriteHeader(401)
			_, _ = io.WriteString(w, `{"Identity":"0","XErr":`+x+`,"Message":""}`)
			return
		}
		switch body.RelyingParty {
		case "http://xboxlive.com":
			_, _ = io.WriteString(w, `{"Token":"xbl-xsts","DisplayClaims":{"xui":[{"uhs":"hash1","xid":"2535428649261934","gtg":"Cool Gamer"}]}}`)
		case "rp://api.minecraftservices.com/":
			_, _ = io.WriteString(w, `{"Token":"mc-xsts","DisplayClaims":{"xui":[{"uhs":"hash1"}]}}`)
		default:
			w.WriteHeader(400)
		}
	})
	mux.HandleFunc("/mc/authentication/login_with_xbox", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		f.gotIdentity = body["identityToken"]
		f.mu.Unlock()
		if f.mcLoginStatus != 0 && f.mcLoginStatus != 200 {
			w.WriteHeader(f.mcLoginStatus)
			_, _ = io.WriteString(w, `{"path":"/authentication/login_with_xbox","errorMessage":"Invalid app registration"}`)
			return
		}
		_, _ = io.WriteString(w, `{"username":"x","access_token":"mc-token","token_type":"Bearer","expires_in":86400}`)
	})
	mux.HandleFunc("/mc/minecraft/profile", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.gotProfileAuth = r.Header.Get("Authorization")
		f.mu.Unlock()
		if f.profileStatus != 0 && f.profileStatus != 200 {
			w.WriteHeader(f.profileStatus)
			_, _ = io.WriteString(w, `{"error":"NOT_FOUND"}`)
			return
		}
		_, _ = io.WriteString(w, `{"id":"069a79f444e94726a5befca90e38aaf5","name":"Notch"}`)
	})
	return mux
}

func newTestClient(t *testing.T, f *fake) *Client {
	srv := httptest.NewServer(f.handler())
	t.Cleanup(srv.Close)
	return New(Config{
		ClientID:     "cid",
		ClientSecret: "secret",
		RedirectURIs: []string{"https://buk.gg/minecraft"},
		TokenURL:     srv.URL + "/token",
		XboxUserURL:  srv.URL + "/user",
		XSTSURL:      srv.URL + "/xsts",
		MinecraftURL: srv.URL + "/mc",
	})
}

func TestResolveFullAccount(t *testing.T) {
	f := &fake{t: t}
	c := newTestClient(t, f)
	id, err := c.Resolve(context.Background(), "code1", "verifier1", "https://buk.gg/minecraft")
	if err != nil {
		t.Fatal(err)
	}
	if id.XUID != "2535428649261934" || id.Gamertag != "Cool Gamer" {
		t.Fatalf("xbox identity wrong: %+v", id)
	}
	if id.JavaUUID != "069a79f4-44e9-4726-a5be-fca90e38aaf5" || id.JavaName != "Notch" || id.JavaUnavailable != "" {
		t.Fatalf("java identity wrong: %+v", id)
	}
	if f.gotForm.Get("code_verifier") != "verifier1" || f.gotForm.Get("client_secret") != "secret" ||
		f.gotForm.Get("redirect_uri") != "https://buk.gg/minecraft" || f.gotForm.Get("grant_type") != "authorization_code" {
		t.Fatalf("token form wrong: %v", f.gotForm)
	}
	if f.gotIdentity != "XBL3.0 x=hash1;mc-xsts" {
		t.Fatalf("identity token wrong: %q", f.gotIdentity)
	}
	if f.gotProfileAuth != "Bearer mc-token" {
		t.Fatalf("profile auth wrong: %q", f.gotProfileAuth)
	}
}

func TestResolveBedrockOnly(t *testing.T) {
	f := &fake{t: t, profileStatus: 404}
	id, err := newTestClient(t, f).Resolve(context.Background(), "c", "v", "https://buk.gg/minecraft")
	if err != nil {
		t.Fatal(err)
	}
	if id.XUID == "" || id.JavaUUID != "" || id.JavaUnavailable != JavaNoProfile {
		t.Fatalf("want bedrock-only identity, got %+v", id)
	}
}

func TestResolveAppNotApprovedStillLinksBedrock(t *testing.T) {
	f := &fake{t: t, mcLoginStatus: 403}
	id, err := newTestClient(t, f).Resolve(context.Background(), "c", "v", "https://buk.gg/minecraft")
	if err != nil {
		t.Fatal(err)
	}
	if id.XUID == "" || id.JavaUUID != "" || id.JavaUnavailable != JavaAPIForbidden {
		t.Fatalf("got %+v", id)
	}
}

func TestResolveErrors(t *testing.T) {
	cases := []struct {
		name string
		f    *fake
		uri  string
		code string
	}{
		{"redirect not allowed", &fake{}, "https://evil.example/minecraft", ErrCodeBadRedirect},
		{"invalid grant", &fake{tokenStatus: 400}, "https://buk.gg/minecraft", ErrCodeInvalidGrant},
		{"no xbox", &fake{xstsErr: map[string]string{"http://xboxlive.com": "2148916233"}}, "https://buk.gg/minecraft", ErrCodeNoXboxAccount},
		{"child", &fake{xstsErr: map[string]string{"http://xboxlive.com": "2148916238"}}, "https://buk.gg/minecraft", ErrCodeChildAccount},
		{"unknown xerr", &fake{xstsErr: map[string]string{"http://xboxlive.com": "1"}}, "https://buk.gg/minecraft", ErrCodeUpstream},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.f.t = t
			_, err := newTestClient(t, tc.f).Resolve(context.Background(), "c", "v", tc.uri)
			var me *Error
			if !errors.As(err, &me) || me.Code != tc.code {
				t.Fatalf("want %s, got %v", tc.code, err)
			}
			if strings.Contains(me.Message, "secret") {
				t.Fatal("message leaks config")
			}
		})
	}
}

func TestNotConfigured(t *testing.T) {
	_, err := New(Config{}).Resolve(context.Background(), "c", "v", "x")
	var me *Error
	if !errors.As(err, &me) || me.Code != ErrCodeNotConfigured || me.Status != 503 {
		t.Fatalf("got %v", err)
	}
}

func TestDashUUID(t *testing.T) {
	if u, _ := DashUUID("069A79F444E94726A5BEFCA90E38AAF5"); u != "069a79f4-44e9-4726-a5be-fca90e38aaf5" {
		t.Fatal(u)
	}
	if _, err := DashUUID("zz"); err == nil {
		t.Fatal("want error")
	}
}
