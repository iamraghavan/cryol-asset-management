package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/cryol/cryol-asset-management/apps/server/internal/auth"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/oauth2"
)

type OIDCSettings struct {
	Issuer                  string `json:"issuer"`
	ClientID                string `json:"clientId"`
	ClientSecretEnvironment string `json:"clientSecretEnvironment"`
	Origin                  string `json:"origin"`
	CallbackPath            string `json:"callbackPath,omitempty"`
	BackchannelAddress      string `json:"backchannelAddress,omitempty"`
}

func (s OIDCSettings) validate() error {
	if s.BackchannelAddress != "" {
		if _, _, err := net.SplitHostPort(s.BackchannelAddress); err != nil {
			return errors.New("invalid OIDC backchannel address")
		}
	}
	if s.CallbackPath != "" && s.CallbackPath != "/api/v1/auth/oidc/callback" && s.CallbackPath != "/api/v1/auth/sso/callback" {
		return errors.New("unsupported OIDC callback path")
	}
	issuer, e1 := url.Parse(s.Issuer)
	origin, e2 := url.Parse(s.Origin)
	if e1 != nil || e2 != nil || issuer.Host == "" || origin.Host == "" || issuer.User != nil || origin.User != nil || issuer.RawQuery != "" || issuer.Fragment != "" || origin.RawQuery != "" || origin.Fragment != "" || (origin.Path != "" && origin.Path != "/") || s.ClientID == "" || len(s.ClientID) > 512 {
		return errors.New("invalid OpenID Connect issuer, client or origin")
	}
	local := func(u *url.URL) bool { return u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback() }
	if issuer.Scheme != "https" && !(issuer.Scheme == "http" && local(issuer) && local(origin)) {
		return errors.New("OIDC issuer requires HTTPS; loopback development is permitted")
	}
	if origin.Scheme != "https" && !(origin.Scheme == "http" && local(origin) && local(issuer)) {
		return errors.New("OIDC callback origin requires HTTPS")
	}
	if s.ClientSecretEnvironment != "" && (!regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,127}$`).MatchString(s.ClientSecretEnvironment) || os.Getenv(s.ClientSecretEnvironment) == "") {
		return errors.New("OIDC client secret environment variable is missing")
	}
	return nil
}
func oidcRandom() string {
	raw := make([]byte, 32)
	rand.Read(raw)
	return base64.RawURLEncoding.EncodeToString(raw)
}

func MountOIDC(r chi.Router, pool *pgxpool.Pool, slug string, settings *OIDCSettings) {
	r.Get("/api/v1/auth/methods", func(w http.ResponseWriter, r *http.Request) { reply(w, 200, map[string]bool{"oidc": settings != nil}) })
	r.Get("/api/v1/auth/config", func(w http.ResponseWriter, r *http.Request) {
		reply(w, 200, map[string]bool{"ssoEnabled": settings != nil})
	})
	if settings == nil {
		return
	}
	var mu sync.Mutex
	var provider *oidc.Provider
	var oauthConfig oauth2.Config
	var failedAt time.Time
	client := &http.Client{Timeout: 10 * time.Second}
	if settings.BackchannelAddress != "" {
		origin, _ := url.Parse(settings.Origin)
		port := origin.Port()
		if port == "" {
			port = "443"
		}
		publicAddress := net.JoinHostPort(origin.Hostname(), port)
		transport := http.DefaultTransport.(*http.Transport).Clone()
		dialer := &net.Dialer{Timeout: 5 * time.Second}
		transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
			if address == publicAddress {
				address = settings.BackchannelAddress
			}
			return dialer.DialContext(ctx, network, address)
		}
		client.Transport = transport
	}
	providerContext := oidc.ClientContext(context.Background(), client)
	discover := func(ctx context.Context) (*oidc.Provider, oauth2.Config, error) {
		mu.Lock()
		defer mu.Unlock()
		if provider != nil {
			return provider, oauthConfig, nil
		}
		if !failedAt.IsZero() && time.Since(failedAt) < 30*time.Second {
			return nil, oauthConfig, errors.New("provider discovery temporarily unavailable")
		}
		limited, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		p, err := oidc.NewProvider(oidc.ClientContext(limited, client), settings.Issuer)
		if err != nil {
			failedAt = time.Now()
			return nil, oauthConfig, err
		}
		endpoint := p.Endpoint()
		for _, address := range []string{endpoint.AuthURL, endpoint.TokenURL} {
			u, err := url.Parse(address)
			if err != nil || u.Host == "" || u.User != nil || (u.Scheme != "https" && !strings.HasPrefix(settings.Issuer, "http://")) {
				failedAt = time.Now()
				return nil, oauthConfig, errors.New("provider endpoints require HTTPS")
			}
		}
		// Keep the key-set's context alive after discovery for background refreshes.
		provider, err = oidc.NewProvider(providerContext, settings.Issuer)
		if err != nil {
			failedAt = time.Now()
			return nil, oauthConfig, err
		}
		callbackPath := settings.CallbackPath
		if callbackPath == "" {
			callbackPath = "/api/v1/auth/oidc/callback"
		}
		callbackURL := strings.TrimRight(settings.Origin, "/") + callbackPath
		if slug != "default" {
			callbackURL += "?organization=" + url.QueryEscape(slug)
		}
		oauthConfig = oauth2.Config{ClientID: settings.ClientID, ClientSecret: os.Getenv(settings.ClientSecretEnvironment), Endpoint: endpoint,
			RedirectURL: callbackURL,
			Scopes:      []string{oidc.ScopeOpenID, "profile"}}
		return provider, oauthConfig, nil
	}
	limit := loginBudget{slots: make(chan struct{}, 4)}
	r.Get("/api/v1/auth/oidc/start", func(w http.ResponseWriter, r *http.Request) {
		if !limit.allow() {
			fail(w, r, 429, "LOGIN_BUSY", "Too many sign-in attempts. Try again shortly.")
			return
		}
		_, config, err := discover(r.Context())
		if err != nil {
			if strings.Contains(r.Header.Get("Accept"), "text/html") {
				http.Redirect(w, r, "/console/dashboard?signInError=unavailable&organization="+url.QueryEscape(slug), http.StatusSeeOther)
				return
			}
			fail(w, r, 503, "SSO_UNAVAILABLE", "Keycloak is unavailable. Retry later or contact your administrator.")
			return
		}
		state, nonce, verifier := oidcRandom(), oidcRandom(), oauth2.GenerateVerifier()
		digest := sha256.Sum256([]byte(state))
		err = pgx.BeginFunc(r.Context(), pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(r.Context(), "DELETE FROM oidc_auth_request WHERE expires_at<=now()"); err != nil {
				return err
			}
			_, err := tx.Exec(r.Context(), "INSERT INTO oidc_auth_request(state_digest,nonce,verifier,expires_at,return_to) VALUES($1,$2,$3,now()+interval '10 minutes',$4)", digest[:], nonce, verifier, safeSignInReturn(r.URL.Query().Get("returnTo")))
			return err
		})
		if err != nil {
			fail(w, r, 503, "SSO_UNAVAILABLE", "Cannot begin sign-in.")
			return
		}
		http.SetCookie(w, &http.Cookie{Name: cookieName(r) + "_oidc", Value: state, Path: "/api/v1/auth/", MaxAge: 600, HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteLaxMode})
		w.Header().Set("Cache-Control", "no-store")
		http.Redirect(w, r, config.AuthCodeURL(state, oauth2.S256ChallengeOption(verifier), oidc.Nonce(nonce)), http.StatusFound)
	})
	callback := func(w http.ResponseWriter, r *http.Request) {
		select {
		case limit.slots <- struct{}{}:
			defer func() { <-limit.slots }()
		default:
			fail(w, r, 429, "LOGIN_BUSY", "Sign-in is busy. Try again shortly.")
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		bad := func() {
			if strings.Contains(r.Header.Get("Accept"), "text/html") {
				http.Redirect(w, r, "/console/dashboard?signInError=rejected&organization="+url.QueryEscape(slug), http.StatusSeeOther)
				return
			}
			fail(w, r, 401, "SSO_REJECTED", "SSO sign-in failed or no active linked account exists in this organization. Start sign-in again or contact your administrator.")
		}
		cookie, err := r.Cookie(cookieName(r) + "_oidc")
		state := r.URL.Query().Get("state")
		if err != nil || len(state) != 43 || subtle.ConstantTimeCompare([]byte(state), []byte(cookie.Value)) != 1 {
			bad()
			return
		}
		http.SetCookie(w, &http.Cookie{Name: cookieName(r) + "_oidc", Value: "", Path: "/api/v1/auth/", MaxAge: -1, HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteLaxMode})
		digest := sha256.Sum256([]byte(state))
		var nonce, verifier, returnTo string
		err = pool.QueryRow(r.Context(), "DELETE FROM oidc_auth_request WHERE state_digest=$1 AND expires_at>now() RETURNING nonce,verifier,return_to", digest[:]).Scan(&nonce, &verifier, &returnTo)
		if err != nil || r.URL.Query().Get("error") != "" || r.URL.Query().Get("code") == "" || len(r.URL.Query().Get("code")) > 4096 {
			bad()
			return
		}
		p, config, err := discover(r.Context())
		if err != nil {
			bad()
			return
		}
		ctx := oidc.ClientContext(r.Context(), client)
		token, err := config.Exchange(ctx, r.URL.Query().Get("code"), oauth2.VerifierOption(verifier))
		if err != nil {
			bad()
			return
		}
		raw, ok := token.Extra("id_token").(string)
		if !ok {
			bad()
			return
		}
		idToken, err := p.Verifier(&oidc.Config{ClientID: settings.ClientID}).Verify(ctx, raw)
		if err != nil || subtle.ConstantTimeCompare([]byte(nonce), []byte(idToken.Nonce)) != 1 || idToken.Subject == "" || len(idToken.Subject) > 255 {
			bad()
			return
		}
		session, err := auth.LoginSSO(ctx, pool, settings.Issuer, idToken.Subject, readToken(r))
		if err != nil {
			bad()
			return
		}
		setCookie(w, r, session, int(auth.SessionLifetime.Seconds()))
		destination, _ := url.Parse(safeSignInReturn(returnTo))
		query := destination.Query()
		query.Set("organization", slug)
		destination.RawQuery = query.Encode()
		http.Redirect(w, r, destination.String(), http.StatusSeeOther)
	}
	r.Get("/api/v1/auth/oidc/callback", callback)
	r.Get("/api/v1/auth/sso/callback", callback)
	r.Group(func(r chi.Router) {
		r.Use(http.NewCrossOriginProtection().Handler)
		r.Get("/api/v1/administration/accounts/{id}/oidc", func(w http.ResponseWriter, r *http.Request) {
			if _, ok := authorize(w, r, pool, "accounts.manage"); !ok {
				return
			}
			id := chi.URLParam(r, "id")
			if !validOperationID(id) {
				fail(w, r, 400, "INVALID_ID", "Invalid account identifier.")
				return
			}
			var subject string
			err := pool.QueryRow(r.Context(), "SELECT subject FROM sso_identity WHERE user_id=$1 AND issuer=$2", id, settings.Issuer).Scan(&subject)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				agentUnavailable(w, r)
				return
			}
			reply(w, 200, map[string]string{"issuer": settings.Issuer, "subject": subject})
		})
		r.Put("/api/v1/administration/accounts/{id}/oidc", func(w http.ResponseWriter, r *http.Request) {
			user, ok := authorize(w, r, pool, "accounts.manage")
			if !ok {
				return
			}
			id := chi.URLParam(r, "id")
			var input struct{ Subject string }
			if !validOperationID(id) {
				fail(w, r, 400, "INVALID_ID", "Invalid account identifier.")
				return
			}
			if !decode(w, r, &input) {
				return
			}
			if len(input.Subject) > 255 || strings.ContainsAny(input.Subject, "\x00\r\n") {
				fail(w, r, 422, "INVALID_SUBJECT", "Use the exact subject identifier from your identity provider.")
				return
			}
			err := pgx.BeginFunc(r.Context(), pool, func(tx pgx.Tx) error {
				var found string
				if err := tx.QueryRow(r.Context(), "SELECT id::text FROM app_user WHERE id=$1 FOR UPDATE", id).Scan(&found); err != nil {
					return err
				}
				if input.Subject == "" {
					if _, err := tx.Exec(r.Context(), "DELETE FROM sso_identity WHERE user_id=$1", id); err != nil {
						return err
					}
				} else {
					if _, err := tx.Exec(r.Context(), `INSERT INTO sso_identity(user_id,issuer,subject) VALUES($1,$2,$3)
 ON CONFLICT(organization_id,user_id) DO UPDATE SET issuer=excluded.issuer,subject=excluded.subject`, id, settings.Issuer, input.Subject); err != nil {
						return err
					}
				}
				if _, err := tx.Exec(r.Context(), "DELETE FROM user_session WHERE user_id=$1", id); err != nil {
					return err
				}
				_, err := tx.Exec(r.Context(), "INSERT INTO audit_log(actor_id,event) VALUES($1,$2)", user.ID, "account.sso.updated:"+id)
				return err
			})
			if err != nil {
				fail(w, r, 409, "SSO_LINK_REJECTED", "Account is unavailable or this provider subject is already linked.")
				return
			}
			reply(w, 200, map[string]string{"status": "saved"})
		})
	})
}

func safeSignInReturn(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.IsAbs() || u.Host != "" || !strings.HasPrefix(u.Path, "/console/") || strings.ContainsAny(u.Path, "\\\r\n") {
		return "/console/dashboard"
	}
	q := u.Query()
	q.Del("organization")
	q.Del("signedOut")
	q.Del("signInError")
	u.RawQuery = q.Encode()
	u.Fragment = ""
	return u.String()
}
