package core

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

// SSO is one OpenID Connect provider. It only signs in people an administrator
// has already added; it never creates an account or sets a role.
type SSO struct {
	Issuer, ClientID, ClientSecret string
	Name                           string // shown on the sign-in button
	// TrustEmail accepts an address the provider does not say it has checked.
	TrustEmail bool

	mu       sync.Mutex
	provider *oidc.Provider
}

func (s *SSO) client(ctx context.Context) context.Context {
	return oidc.ClientContext(ctx, &http.Client{Timeout: 10 * time.Second})
}

// connect looks the provider up on first use, so that the kit still starts when it is down.
func (s *SSO) connect(ctx context.Context) (*oidc.Provider, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.provider == nil {
		p, err := oidc.NewProvider(s.client(ctx), s.Issuer)
		if err != nil {
			return nil, err
		}
		s.provider = p
	}
	return s.provider, nil
}

func (a *App) ssoConfig(p *oidc.Provider) *oauth2.Config {
	return &oauth2.Config{ClientID: a.SSO.ClientID, ClientSecret: a.SSO.ClientSecret, Endpoint: p.Endpoint(),
		RedirectURL: a.URL + "/login/sso/callback", Scopes: []string{oidc.ScopeOpenID, "email", "profile"}}
}

// ssoTrip is what the browser holds, sealed, while its owner is at the provider.
type ssoTrip struct{ State, Nonce, Verifier, Until string }

func (a *App) ssoFailed(why error) error {
	log.Printf("single sign-on: %v", why)
	return UserErr("Signing in with " + a.SSO.Name + " did not work. Try again, or ask an administrator.")
}

// StartSSO returns the provider's address to send the browser to, and a sealed
// note for the browser to bring back.
func (a *App) StartSSO(ctx context.Context) (to, trip string, err error) {
	if a.SSO == nil {
		return "", "", ErrNotFound
	}
	p, err := a.SSO.connect(ctx)
	if err != nil {
		return "", "", a.ssoFailed(err)
	}
	t := ssoTrip{NewToken(), NewToken(), oauth2.GenerateVerifier(), time.Now().UTC().Add(10 * time.Minute).Format(stamp)}
	b, _ := json.Marshal(t)
	return a.ssoConfig(p).AuthCodeURL(t.State, oidc.Nonce(t.Nonce), oauth2.S256ChallengeOption(t.Verifier)),
		base64.RawURLEncoding.EncodeToString(a.Keys.Seal("sso", string(b))), nil
}

// FinishSSO checks the provider's answer and opens a session.
func (a *App) FinishSSO(ctx context.Context, trip, state, code string) (string, error) {
	if a.SSO == nil {
		return "", ErrNotFound
	}
	var t ssoTrip
	raw, err := base64.RawURLEncoding.DecodeString(trip)
	if err == nil {
		var s string
		if s, err = a.Keys.Open("sso", raw); err == nil {
			err = json.Unmarshal([]byte(s), &t)
		}
	}
	if err != nil || t.State == "" || t.State != state || t.Until < now() {
		return "", a.ssoFailed(errors.New("the answer does not match a sign-in this browser started in the last ten minutes"))
	}
	p, err := a.SSO.connect(ctx)
	if err != nil {
		return "", a.ssoFailed(err)
	}
	ctx = a.SSO.client(ctx)
	tokens, err := a.ssoConfig(p).Exchange(ctx, code, oauth2.VerifierOption(t.Verifier))
	if err != nil {
		return "", a.ssoFailed(errors.New("the provider refused the code"))
	}
	rawID, _ := tokens.Extra("id_token").(string)
	id, err := p.Verifier(&oidc.Config{ClientID: a.SSO.ClientID}).Verify(ctx, rawID)
	if err != nil {
		return "", a.ssoFailed(err)
	}
	if id.Nonce != t.Nonce || id.Subject == "" {
		return "", a.ssoFailed(errors.New("the identity was not issued for this sign-in"))
	}
	var c struct {
		Email    string `json:"email"`
		Verified any    `json:"email_verified"`
		AMR      any    `json:"amr"`
	}
	if err := id.Claims(&c); err != nil {
		return "", a.ssoFailed(err)
	}
	u, err := a.ssoUser(ctx, id.Issuer+" "+id.Subject, c.Email, c.Verified)
	if err != nil {
		return "", err
	}
	policy, err := a.Policy(ctx)
	if err != nil {
		return "", err
	}
	methods, _ := c.AMR.([]any)
	second := policy.On("sso_second_step") || slices.Contains(methods, any("mfa"))
	token := NewToken()
	return token, a.tx(ctx, func(tx *sql.Tx) error {
		if u.SSOSubject == "" {
			u.SSOSubject = id.Issuer + " " + id.Subject
			res, err := tx.ExecContext(ctx, "UPDATE users SET sso_subject=? WHERE id=? AND sso_subject=''", u.SSOSubject, u.ID)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n == 0 {
				return a.ssoFailed(errors.New("another identity was tied to the account first"))
			}
			if err := a.audit(ctx, tx, u.Actor(ViaWeb), "user.sso_link", fmt.Sprintf("user %d", u.ID), ""); err != nil {
				return err
			}
		}
		return a.openSession(ctx, tx, u, token, "signin.sso", second)
	})
}

// ssoUser finds the account for an identity. The provider's own number for the
// person decides, once it is known; an email address can be reassigned.
func (a *App) ssoUser(ctx context.Context, subject, email string, verified any) (User, error) {
	none := UserErr("There is no account here for you. Ask an administrator to add you.")
	u, err := one[User](ctx, a.DB, "SELECT * FROM users WHERE sso_subject=?", subject)
	if errors.Is(err, ErrNotFound) {
		ok := verified == true || verified == "true" || verified == nil && a.SSO.TrustEmail
		if !ok {
			return u, a.ssoFailed(errors.New("the provider does not say that it has checked the email address (see PARTICIPANTS_OIDC_TRUST_EMAIL)"))
		}
		u, err = one[User](ctx, a.DB, "SELECT * FROM users WHERE email=? AND sso_subject=''", strings.TrimSpace(email))
	}
	if errors.Is(err, ErrNotFound) || err == nil && u.Disabled {
		if err := a.Log(ctx, Actor{Name: "unknown", Via: ViaWeb}, "signin.sso_refused", "single sign-on", ""); err != nil {
			return u, err
		}
		return u, none
	}
	return u, err
}
