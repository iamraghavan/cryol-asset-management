package app

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/cryol/cryol-asset-management/apps/server/internal/auth"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/oauth2"
)

const oidcCookie = "cryol_oidc_state"

type oidcAttempt struct {
	nonce, verifier string
	expires         time.Time
}

type SSO struct {
	oauth    oauth2.Config
	verifier *oidc.IDTokenVerifier
	issuer   string
	client   *http.Client
	mu       sync.Mutex
	attempts map[string]oidcAttempt
}

func validOIDCURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	return u.Scheme == "https" || (u.Scheme == "http" && (u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback()))
}

// NewSSO leaves local login available when OIDC is not configured.
func NewSSO(ctx context.Context) (*SSO, error) {
	issuer := strings.TrimSpace(os.Getenv("CRYOL_OIDC_ISSUER"))
	id := strings.TrimSpace(os.Getenv("CRYOL_OIDC_CLIENT_ID"))
	secret := os.Getenv("CRYOL_OIDC_CLIENT_SECRET")
	redirect := strings.TrimSpace(os.Getenv("CRYOL_OIDC_REDIRECT_URL"))
	if issuer == "" && id == "" && secret == "" && redirect == "" {
		return nil, nil
	}
	if id == "" || !validOIDCURL(issuer) || !validOIDCURL(redirect) {
		return nil, errors.New("configure CRYOL_OIDC_ISSUER, CRYOL_OIDC_CLIENT_ID and CRYOL_OIDC_REDIRECT_URL; URLs require HTTPS except on loopback")
	}
	callback, _ := url.Parse(redirect)
	if callback.Path != "/api/v1/auth/sso/callback" {
		return nil, errors.New("OIDC redirect path must be /api/v1/auth/sso/callback")
	}
	client := &http.Client{Timeout: 10 * time.Second}
	provider, err := oidc.NewProvider(oidc.ClientContext(ctx, client), issuer)
	if err != nil {
		return nil, errors.New("OIDC discovery failed; check the issuer and Keycloak availability")
	}
	endpoint := provider.Endpoint()
	if !validEndpoint(endpoint.AuthURL) || !validEndpoint(endpoint.TokenURL) {
		return nil, errors.New("OIDC endpoints require HTTPS except on loopback")
	}
	return &SSO{
		oauth:    oauth2.Config{ClientID: id, ClientSecret: secret, RedirectURL: redirect, Endpoint: endpoint, Scopes: []string{oidc.ScopeOpenID, "profile"}},
		verifier: provider.Verifier(&oidc.Config{ClientID: id}), issuer: issuer, client: client,
		attempts: make(map[string]oidcAttempt),
	}, nil
}

func validEndpoint(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	u.RawQuery = ""
	return validOIDCURL(u.String())
}

func randomOIDCValue() string {
	raw := make([]byte, 32)
	rand.Read(raw)
	return base64.RawURLEncoding.EncodeToString(raw)
}

func (s *SSO) Mount(r chi.Router, pool *pgxpool.Pool) {
	r.Get("/api/v1/auth/config", func(w http.ResponseWriter, r *http.Request) {
		reply(w, 200, map[string]bool{"ssoEnabled": s != nil})
	})
	if s == nil {
		return
	}
	r.Get("/api/v1/auth/sso/login", s.login)
	r.Get("/api/v1/auth/sso/callback", func(w http.ResponseWriter, r *http.Request) { s.callback(w, r, pool) })
}

func (s *SSO) login(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	s.mu.Lock()
	defer s.mu.Unlock()
	for state, attempt := range s.attempts {
		if time.Now().After(attempt.expires) {
			delete(s.attempts, state)
		}
	}
	if len(s.attempts) >= 1024 {
		fail(w, r, 429, "SSO_BUSY", "Sign-in is busy. Try again shortly.")
		return
	}
	if old, err := r.Cookie(oidcCookie); err == nil {
		delete(s.attempts, old.Value)
	}
	state := randomOIDCValue()
	attempt := oidcAttempt{nonce: randomOIDCValue(), verifier: oauth2.GenerateVerifier(), expires: time.Now().Add(5 * time.Minute)}
	s.attempts[state] = attempt
	http.SetCookie(w, &http.Cookie{Name: oidcCookie, Value: state, Path: "/api/v1/auth/sso", MaxAge: 300, HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteLaxMode})
	http.Redirect(w, r, s.oauth.AuthCodeURL(state, oidc.Nonce(attempt.nonce), oauth2.S256ChallengeOption(attempt.verifier)), http.StatusFound)
}

func (s *SSO) callback(w http.ResponseWriter, r *http.Request, pool *pgxpool.Pool) {
	w.Header().Set("Cache-Control", "no-store")
	cookie, err := r.Cookie(oidcCookie)
	state := r.URL.Query().Get("state")
	if err != nil || state == "" || subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(state)) != 1 {
		fail(w, r, 400, "SSO_STATE_INVALID", "Sign-in expired or was not started in this browser. Start again.")
		return
	}
	s.mu.Lock()
	attempt, ok := s.attempts[state]
	delete(s.attempts, state)
	s.mu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: oidcCookie, Path: "/api/v1/auth/sso", MaxAge: -1, HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteLaxMode})
	if !ok || time.Now().After(attempt.expires) {
		fail(w, r, 400, "SSO_STATE_INVALID", "Sign-in expired. Start again.")
		return
	}
	if r.URL.Query().Get("error") != "" || r.URL.Query().Get("code") == "" {
		fail(w, r, 401, "SSO_CANCELLED", "Sign-in was cancelled. Return to Cryol to try again.")
		return
	}
	ctx := oidc.ClientContext(r.Context(), s.client)
	token, err := s.oauth.Exchange(ctx, r.URL.Query().Get("code"), oauth2.VerifierOption(attempt.verifier))
	if err != nil {
		fail(w, r, 401, "SSO_FAILED", "Keycloak sign-in failed. Return to Cryol to try again.")
		return
	}
	raw, _ := token.Extra("id_token").(string)
	id, err := s.verifier.Verify(ctx, raw)
	if err != nil || id.Subject == "" || subtle.ConstantTimeCompare([]byte(id.Nonce), []byte(attempt.nonce)) != 1 {
		fail(w, r, 401, "SSO_FAILED", "Keycloak identity could not be verified.")
		return
	}
	session, err := auth.LoginOIDC(ctx, pool, s.issuer, id.Subject, readToken(r))
	if errors.Is(err, auth.ErrCredentials) {
		fail(w, r, 403, "SSO_NOT_LINKED", "This Keycloak account has no active Cryol account. Contact your administrator.")
		return
	}
	if err != nil {
		fail(w, r, 503, "AUTH_UNAVAILABLE", "Sign-in is temporarily unavailable.")
		return
	}
	setCookie(w, r, session, int(auth.SessionLifetime.Seconds()))
	http.Redirect(w, r, "/console/dashboard", http.StatusSeeOther)
}
