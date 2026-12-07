package siwc

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func jsonResponse(v any) (*http.Response, error) {
	raw, err := json.Marshal(v)
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(raw)))}, err
}

func TestAuthorizationParametersAndCallback(t *testing.T) {
	a := authAttempt{state: "state", nonce: "nonce", verifier: "pkce", redirect: "http://127.0.0.1:12345/auth/callback", host: "urn:uuid:host"}
	endpoint, err := url.Parse(a.authorizationURL())
	if err != nil {
		t.Fatal(err)
	}
	q := endpoint.Query()
	hash := sha256.Sum256([]byte(a.verifier))
	if endpoint.Host != "auth.openai.com" || q.Get("client_id") != dynamicClient ||
		q.Get("redirect_uri") != a.redirect || q.Get("scope") != loginScopes ||
		q.Get("code_challenge") != base64.RawURLEncoding.EncodeToString(hash[:]) {
		t.Fatal("invalid authorization URL")
	}
	cb := url.Values{"state": {"state"}, "code": {"code"}, "client_id": {"oaiapp_sample"}}
	if got := a.validate(cb); got.err != nil || got.clientID != "oaiapp_sample" || got.code != "code" {
		t.Fatalf("new client callback failed: %v", got.err)
	}
	cb.Set("state", "other")
	if a.validate(cb).err == nil {
		t.Error("accepted wrong state")
	}
	cb.Set("state", "state")
	a.issuedClient = "oaiapp_existing"
	if a.validate(cb).err == nil {
		t.Error("accepted a callback for another client")
	}
	cb.Del("client_id")
	if a.validate(cb).clientID != a.issuedClient {
		t.Error("returning authorization lost client ID")
	}
}

func TestRefreshSerializesRotation(t *testing.T) {
	ctx := context.Background()
	s1 := New(filepath.Join(t.TempDir(), "session.json"))
	s2 := New(s1.Path)
	c := credential{HostID: "host", ClientID: "oaiapp_sample", Subject: "test", AccessToken: "old-access", RefreshToken: "old-refresh",
		Scope: loginScopes, Expires: time.Now().Add(-time.Minute)}
	if err := s1.save(c); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	transport := transportFunc(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		if err := r.ParseForm(); err != nil {
			return nil, err
		}
		if r.URL.String() != tokenURL || r.Form.Get("client_id") != c.ClientID || r.Form.Get("grant_type") != "refresh_token" ||
			r.Form.Get("refresh_token") != c.RefreshToken || r.Form.Get("resource") != resource || r.Form.Has("scope") {
			return nil, fmt.Errorf("invalid refresh request")
		}
		return jsonResponse(tokenResponse{AccessToken: "new-access", RefreshToken: "new-refresh", Type: "Bearer", Expires: 3600})
	})
	s1.client.Transport, s2.client.Transport = transport, transport
	var wg sync.WaitGroup
	for _, s := range []*Session{s1, s2} {
		wg.Go(func() {
			got, err := s.AccessToken(ctx)
			if err != nil || got != "new-access" {
				t.Errorf("refresh did not return rotated token: %v", err)
			}
		})
	}
	wg.Wait()
	saved, err := s1.load()
	if err != nil || calls.Load() != 1 || saved.RefreshToken != "new-refresh" || saved.Scope != loginScopes {
		t.Fatalf("refresh rotation was not persisted once: calls=%d error=%v", calls.Load(), err)
	}
}

func TestChatGPTPlanModelCatalog(t *testing.T) {
	s := New(filepath.Join(t.TempDir(), "session.json"))
	c := credential{HostID: "host", ClientID: "oaiapp_catalog", Subject: "test", AccessToken: "plan-access", RefreshToken: "plan-refresh",
		Scope: loginScopes, Expires: time.Now().Add(time.Hour)}
	if err := s.save(c); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		body string
		want []string
	}{
		{`{"models":[{"slug":"gpt-z","visibility":"list"},{"slug":"hidden","visibility":"hide"},{"slug":"gpt-a","visibility":"list"},{"slug":"gpt-z","visibility":"list"}]}`, []string{"gpt-z", "gpt-a"}},
		{`{"data":[{"id":"raw-z"},{"id":"raw-a"}]}`, []string{"raw-a", "raw-z"}},
		{`{"models":[{"slug":"hidden","visibility":"hide"}],"data":[{"id":"raw-a"}]}`, nil},
		{`{"models":[{"slug":"gpt-large-catalog","visibility":"list","instructions":"` + strings.Repeat("x", 600*1024) + `"}]}`, []string{"gpt-large-catalog"}},
	} {
		s.client.Transport = transportFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.String() != resource+"/models" || r.Header.Get("Authorization") != "Bearer plan-access" {
				return nil, fmt.Errorf("model discovery did not use the ChatGPT owner session")
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
		})
		got, err := s.Models(context.Background())
		if !slices.Equal(got, tc.want) || (err != nil) != (tc.want == nil) {
			t.Fatalf("Models() = %v, %v, want %v", got, err, tc.want)
		}
	}
}

func TestChatGPTRefreshClearsOnlyRejectedCredentials(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		status     int
		rejected   bool
	}{
		{"revoked", `{"error":"refresh_token_invalidated"}`, http.StatusBadRequest, true},
		{"temporary", `{"error":"temporarily_unavailable"}`, http.StatusServiceUnavailable, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := New(filepath.Join(t.TempDir(), "session.json"))
			c := credential{HostID: "host", ClientID: "oaiapp_existing", Subject: "test", IDToken: "old-id", AccessToken: "old-access",
				RefreshToken: "old-refresh", Scope: loginScopes, Expires: time.Now().Add(-time.Minute)}
			if err := s.save(c); err != nil {
				t.Fatal(err)
			}
			var requests int
			s.client.Transport = transportFunc(func(*http.Request) (*http.Response, error) {
				requests++
				return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})
			if got, err := s.AccessToken(context.Background()); err == nil || got != "" {
				t.Fatal("failed refresh returned a usable token")
			}
			saved, err := s.load()
			if err != nil || saved.ClientID != c.ClientID || saved.HostID != c.HostID || saved.Subject != c.Subject {
				t.Fatalf("refresh failure lost the registration: %v", err)
			}
			if tc.rejected {
				if saved.AccessToken != "" || saved.RefreshToken != "" || saved.IDToken != "" || saved.authorized() {
					t.Fatal("revoked tokens remained in the saved registration")
				}
				_, _ = s.AccessToken(context.Background())
				if requests != 1 {
					t.Fatal("retried a refresh with revoked credentials")
				}
			} else if saved.AccessToken != c.AccessToken || saved.RefreshToken != c.RefreshToken || !saved.authorized() {
				t.Fatal("temporary failure cleared reusable credentials")
			}
		})
	}
}

func TestIdentitySignatureAndClaims(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	encode := func(value any) string {
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		return base64.RawURLEncoding.EncodeToString(raw)
	}
	s := New("")
	s.client.Transport = transportFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != issuer+"/.well-known/jwks.json" {
			return nil, fmt.Errorf("wrong JWKS endpoint")
		}
		return jsonResponse(map[string]any{"keys": []map[string]string{{
			"kid": "test-key", "kty": "RSA", "alg": "RS256", "use": "sig",
			"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
		}}})
	})
	now := time.Now().Unix()
	hash := sha256.Sum256([]byte("test-access"))
	payload := encode(map[string]any{"iss": issuer, "sub": "test-subject", "aud": "oaiapp_example",
		"nonce": "test-nonce", "iat": now, "exp": now + 60, "at_hash": base64.RawURLEncoding.EncodeToString(hash[:16])})
	unsigned := encode(map[string]string{"alg": "RS256", "kid": "test-key"}) + "." + payload
	digest := sha256.Sum256([]byte(unsigned))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	token := unsigned + "." + base64.RawURLEncoding.EncodeToString(sig)
	ctx := context.Background()
	if sub, err := s.verifyIdentity(ctx, token, "test-access", "oaiapp_example", "test-nonce"); sub != "test-subject" || err != nil {
		t.Fatalf("valid token was rejected: %v", err)
	}
	for _, bad := range []struct{ label, token, access, client, nonce string }{
		{"signature", unsigned + ".AAAAAAAA", "test-access", "oaiapp_example", "test-nonce"},
		{"nonce", token, "test-access", "oaiapp_example", "other"},
		{"audience", token, "test-access", "oaiapp_other", "test-nonce"},
		{"access binding", token, "other", "oaiapp_example", "test-nonce"},
	} {
		t.Run(bad.label, func(t *testing.T) {
			if _, err := s.verifyIdentity(ctx, bad.token, bad.access, bad.client, bad.nonce); err == nil {
				t.Error("invalid identity accepted")
			}
		})
	}
}
