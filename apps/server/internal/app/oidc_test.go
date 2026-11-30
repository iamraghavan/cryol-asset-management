package app

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/cryol/cryol-asset-management/apps/server/internal/auth"
	"github.com/go-chi/chi/v5"
	"github.com/go-jose/go-jose/v4"
	"github.com/jackc/pgx/v5/pgxpool"
)

func testOrganizationOIDC(t *testing.T, a, b *pgxpool.Pool) {
	t.Helper()
	ctx := context.Background()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, (&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", "test"))
	if err != nil {
		t.Fatal(err)
	}
	nonce, challenge, mode := "", "", "valid"
	var issuer *httptest.Server
	issuer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(map[string]any{"issuer": issuer.URL, "authorization_endpoint": issuer.URL + "/authorize", "token_endpoint": issuer.URL + "/token", "jwks_uri": issuer.URL + "/keys", "id_token_signing_alg_values_supported": []string{"RS256"}})
		case "/keys":
			_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "test", Algorithm: "RS256", Use: "sig"}}})
		case "/token":
			_ = r.ParseForm()
			sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
			if base64.RawURLEncoding.EncodeToString(sum[:]) != challenge {
				t.Error("token exchange missing correct PKCE verifier")
				http.Error(w, "bad verifier", 400)
				return
			}
			claims := map[string]any{"iss": issuer.URL, "sub": "approved-subject", "aud": "cryol-test", "exp": time.Now().Add(time.Hour).Unix(), "iat": time.Now().Unix(), "nonce": nonce}
			switch mode {
			case "audience":
				claims["aud"] = "another-client"
			case "nonce":
				claims["nonce"] = "wrong"
			case "expired":
				claims["exp"] = time.Now().Add(-time.Hour).Unix()
			case "unlinked":
				claims["sub"] = "unapproved-subject"
			case "issuer":
				claims["iss"] = "https://other.invalid"
			}
			data, _ := json.Marshal(claims)
			signed, err := signer.Sign(data)
			if err != nil {
				t.Error(err)
				return
			}
			raw, err := signed.CompactSerialize()
			if err != nil {
				t.Error(err)
				return
			}
			if mode == "signature" {
				pieces := strings.Split(raw, ".")
				pieces[2] = strings.Repeat("A", len(pieces[2]))
				raw = strings.Join(pieces, ".")
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "provider-token-not-stored", "token_type": "Bearer", "id_token": raw})
		default:
			http.NotFound(w, r)
		}
	}))
	defer issuer.Close()
	var userID string
	if err := a.QueryRow(ctx, "SELECT id::text FROM app_user LIMIT 1").Scan(&userID); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Exec(ctx, "INSERT INTO sso_identity(user_id,issuer,subject) VALUES($1,$2,'approved-subject')", userID, issuer.URL); err != nil {
		t.Fatal(err)
	}
	settings := OIDCSettings{Issuer: issuer.URL, ClientID: "cryol-test", Origin: "http://127.0.0.1:8080"}
	if err := settings.validate(); err != nil {
		t.Fatal(err)
	}
	router := chi.NewRouter()
	MountOIDC(router, a, "default", &settings)
	start := func() (string, *http.Cookie) {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1:8080/api/v1/auth/oidc/start", nil))
		if w.Code != 302 {
			t.Fatalf("start: %d %s", w.Code, w.Body)
		}
		location, err := url.Parse(w.Header().Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		query := location.Query()
		nonce = query.Get("nonce")
		challenge = query.Get("code_challenge")
		if nonce == "" || challenge == "" || query.Get("code_challenge_method") != "S256" || query.Get("redirect_uri") != "http://127.0.0.1:8080/api/v1/auth/oidc/callback?organization=default" {
			t.Fatalf("unsafe authorization request: %s", location)
		}
		cookie := w.Result().Cookies()[0]
		if !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode {
			t.Fatal("unsafe OIDC cookie")
		}
		return query.Get("state"), cookie
	}
	callback := func(state string, cookie *http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "http://127.0.0.1:8080/api/v1/auth/oidc/callback?code=test&state="+url.QueryEscape(state), nil)
		if cookie != nil {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	for _, rejection := range []string{"audience", "nonce", "expired", "unlinked", "issuer", "signature"} {
		mode = rejection
		state, cookie := start()
		if w := callback(state, cookie); w.Code != 401 {
			t.Fatalf("%s token accepted: %d %s", mode, w.Code, w.Body)
		}
	}
	mode = "valid"
	state, cookie := start()
	if w := callback(state, nil); w.Code != 401 {
		t.Fatal("callback accepted without matching browser cookie")
	}
	if w := callback(oidcRandom(), cookie); w.Code != 401 {
		t.Fatal("callback accepted mismatched state")
	}
	result := callback(state, cookie)
	if result.Code != 303 || result.Header().Get("Location") != "/console/dashboard?organization=default" {
		t.Fatalf("valid SSO failed: %d %s", result.Code, result.Body)
	}
	var session string
	for _, cookie := range result.Result().Cookies() {
		if cookie.Name == sessionCookie {
			session = cookie.Value
		}
	}
	if _, err := auth.Current(ctx, a, session); err != nil {
		t.Fatal(err)
	}
	if _, err := auth.Current(ctx, b, session); !errors.Is(err, auth.ErrCredentials) {
		t.Fatalf("SSO session crossed organization: %v", err)
	}
	if _, err := auth.LoginSSO(ctx, b, issuer.URL, "approved-subject", ""); !errors.Is(err, auth.ErrCredentials) {
		t.Fatalf("SSO binding crossed organization: %v", err)
	}
	if w := callback(state, cookie); w.Code != 401 {
		t.Fatal("SSO callback replay accepted")
	}
	if _, err := a.Exec(ctx, "UPDATE app_user SET active=false WHERE id=$1", userID); err != nil {
		t.Fatal(err)
	}
	if _, err := auth.LoginSSO(ctx, a, issuer.URL, "approved-subject", ""); !errors.Is(err, auth.ErrCredentials) {
		t.Fatal("disabled SSO account accepted")
	}
	if _, err := a.Exec(ctx, "UPDATE app_user SET active=true WHERE id=$1", userID); err != nil {
		t.Fatal(err)
	}
}

func TestOIDCConfiguration(t *testing.T) {
	for _, settings := range []OIDCSettings{
		{Issuer: "http://idp.example.test", ClientID: "client", Origin: "https://cryol.test"},
		{Issuer: "https://idp.example.test", ClientID: "client", Origin: "http://cryol.test"},
		{Issuer: "https://idp.example.test", ClientID: "client", Origin: "https://cryol.test/path"},
		{Issuer: "https://idp.example.test", ClientID: "client", Origin: "https://cryol.test", ClientSecretEnvironment: "CRYOL_TEST_SECRET_MISSING"},
	} {
		if err := settings.validate(); err == nil {
			t.Fatalf("unsafe OIDC config accepted: %+v", settings)
		}
	}
}
