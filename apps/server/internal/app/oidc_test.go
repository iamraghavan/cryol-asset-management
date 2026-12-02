package app

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/go-chi/chi/v5"
	"github.com/go-jose/go-jose/v4"
	"golang.org/x/oauth2"
)

func TestSSOOnlyRejectsPasswordLogin(t *testing.T) {
	r := chi.NewRouter()
	MountIdentity(r, nil, &SSO{})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/auth/login", strings.NewReader(`{"username":"admin","password":"any-password"}`)))
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "LOCAL_LOGIN_DISABLED") {
		t.Fatalf("password login must be disabled with SSO: %d %s", w.Code, w.Body.String())
	}
}

func TestSSODisabledAndConfiguration(t *testing.T) {
	for _, key := range []string{"CRYOL_OIDC_ISSUER", "CRYOL_OIDC_CLIENT_ID", "CRYOL_OIDC_CLIENT_SECRET", "CRYOL_OIDC_REDIRECT_URL"} {
		t.Setenv(key, "")
	}
	s, err := NewSSO(context.Background())
	if s != nil || err != nil {
		t.Fatal("SSO should be optional", err)
	}
	r := chi.NewRouter()
	s.Mount(r, nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/auth/config", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"ssoEnabled":false`) {
		t.Fatal(w.Body.String())
	}
	t.Setenv("CRYOL_OIDC_ISSUER", "http://keycloak.example/realms/cryol")
	t.Setenv("CRYOL_OIDC_CLIENT_ID", "cryol")
	t.Setenv("CRYOL_OIDC_REDIRECT_URL", "https://cryol.example/api/v1/auth/sso/callback")
	if _, err := NewSSO(context.Background()); err == nil {
		t.Fatal("insecure remote issuer accepted")
	}
}

func TestSSORejectsInvalidCallbacks(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var claims map[string]any
	var expectedVerifier string
	tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		if r.Form.Get("code_verifier") != expectedVerifier {
			t.Error("missing PKCE verifier")
		}
		payload, _ := json.Marshal(claims)
		signed, err := signer.Sign(payload)
		if err != nil {
			t.Error(err)
			w.WriteHeader(500)
			return
		}
		raw, _ := signed.CompactSerialize()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "unused", "token_type": "Bearer", "id_token": raw})
	}))
	defer tokenServer.Close()
	for _, test := range []string{"missing-cookie", "wrong-state", "expired-state", "cancelled", "wrong-nonce", "wrong-audience", "wrong-issuer", "expired-token", "bad-signature"} {
		t.Run(test, func(t *testing.T) {
			s := &SSO{issuer: "https://issuer.test", client: tokenServer.Client(),
				oauth:    oauth2.Config{ClientID: "cryol", RedirectURL: "https://cryol.test/api/v1/auth/sso/callback", Endpoint: oauth2.Endpoint{AuthURL: "https://issuer.test/auth", TokenURL: tokenServer.URL, AuthStyle: oauth2.AuthStyleInParams}},
				verifier: oidc.NewVerifier("https://issuer.test", &oidc.StaticKeySet{PublicKeys: []crypto.PublicKey{&key.PublicKey}}, &oidc.Config{ClientID: "cryol"}),
				attempts: make(map[string]oidcAttempt),
			}
			w := httptest.NewRecorder()
			s.login(w, httptest.NewRequest("GET", "https://cryol.test/api/v1/auth/sso/login", nil))
			location, _ := url.Parse(w.Header().Get("Location"))
			state := location.Query().Get("state")
			attempt, ok := s.attempts[state]
			if !ok || location.Query().Get("nonce") != attempt.nonce || location.Query().Get("code_challenge") == "" || location.Query().Get("code_challenge_method") != "S256" {
				t.Fatal("missing state, nonce, or PKCE")
			}
			cookie := w.Result().Cookies()[0]
			if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteLaxMode {
				t.Fatal("incorrect correlation cookie flags")
			}
			expectedVerifier = attempt.verifier
			claims = map[string]any{"iss": s.issuer, "sub": "subject", "aud": "cryol", "exp": time.Now().Add(time.Hour).Unix(), "iat": time.Now().Unix(), "nonce": attempt.nonce}
			want := 401
			switch test {
			case "missing-cookie":
				want = 400
			case "wrong-state":
				cookie.Value = "different"
				want = 400
			case "expired-state":
				attempt.expires = time.Now().Add(-time.Second)
				s.attempts[state] = attempt
				want = 400
			case "wrong-nonce":
				claims["nonce"] = "wrong"
			case "wrong-audience":
				claims["aud"] = "another-app"
			case "wrong-issuer":
				claims["iss"] = "https://other.test"
			case "expired-token":
				claims["exp"] = time.Now().Add(-time.Hour).Unix()
			case "bad-signature":
				other, _ := rsa.GenerateKey(rand.Reader, 2048)
				s.verifier = oidc.NewVerifier(s.issuer, &oidc.StaticKeySet{PublicKeys: []crypto.PublicKey{&other.PublicKey}}, &oidc.Config{ClientID: "cryol"})
			}
			path := "https://cryol.test/api/v1/auth/sso/callback?code=code&state=" + url.QueryEscape(state)
			if test == "cancelled" {
				path += "&error=access_denied"
			}
			request := httptest.NewRequest("GET", path, nil)
			if test != "missing-cookie" {
				request.AddCookie(cookie)
			}
			result := httptest.NewRecorder()
			s.callback(result, request, nil)
			if result.Code != want {
				t.Fatalf("got %d, want %d: %s", result.Code, want, result.Body.String())
			}
			// Every callback with a matching cookie consumes its state, including failed exchanges.
			if test != "missing-cookie" && test != "wrong-state" {
				replay := httptest.NewRecorder()
				s.callback(replay, request, nil)
				if replay.Code != 400 {
					t.Fatal("callback replay accepted")
				}
			}
		})
	}
}
