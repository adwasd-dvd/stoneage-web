// Package siwc manages the owner-authorized Sign in with ChatGPT session.
package siwc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

const (
	issuer    = "https://auth.openai.com"
	resource  = "https://api.openai.com/v1"
	tokenURL  = issuer + "/api/accounts/oauth/token"
	planScope = "chatgpt.tokens.use.direct"
)

var errSessionUnavailable = errors.New("ChatGPT plan session unavailable; run --ai-login")
var errRefreshRejected = errors.New("ChatGPT refresh token expired or was rejected; run --ai-login")

type Session struct {
	Path   string
	client *http.Client
}

func New(path string) *Session {
	return &Session{Path: path, client: &http.Client{
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

type credential struct {
	HostID       string    `json:"host_id"`
	ClientID     string    `json:"client_id,omitempty"`
	Subject      string    `json:"subject,omitempty"`
	IDToken      string    `json:"id_token,omitempty"`
	AccessToken  string    `json:"access_token,omitempty"`
	RefreshToken string    `json:"refresh_token,omitempty"`
	Scope        string    `json:"scope,omitempty"`
	Expires      time.Time `json:"expires_at,omitempty"`
}

type tokenResponse struct {
	IDToken      string `json:"id_token"`
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	Scope        string `json:"scope"`
	Type         string `json:"token_type"`
	Expires      int64  `json:"expires_in"`
}

func (s *Session) AccessToken(ctx context.Context) (string, error) {
	c, err := s.load()
	if errors.Is(err, os.ErrNotExist) {
		return "", errSessionUnavailable
	}
	if err != nil {
		return "", err
	}
	if !c.authorized() {
		return "", errSessionUnavailable
	}
	if time.Until(c.Expires) > time.Minute {
		return c.AccessToken, nil
	}
	unlock, err := s.lock(ctx)
	if err != nil {
		return "", err
	}
	defer unlock()
	// Another process may have already rotated the token while we waited.
	c, err = s.load()
	if err != nil {
		return "", err
	}
	if !c.authorized() {
		return "", errSessionUnavailable
	}
	if time.Until(c.Expires) > time.Minute {
		return c.AccessToken, nil
	}
	out, err := s.exchange(ctx, url.Values{
		"grant_type": {"refresh_token"}, "client_id": {c.ClientID},
		"refresh_token": {c.RefreshToken}, "resource": {resource},
	})
	if errors.Is(err, errRefreshRejected) {
		c.AccessToken, c.RefreshToken, c.IDToken = "", "", ""
		c.Scope, c.Expires = "", time.Time{}
		if saveErr := s.save(c); saveErr != nil {
			return "", errors.Join(err, fmt.Errorf("clear expired ChatGPT credentials: %w", saveErr))
		}
	}
	if err != nil {
		return "", err
	}
	if err := c.replaceTokens(out, true); err != nil {
		return "", err
	}
	if err := s.save(c); err != nil {
		return "", err
	}
	return c.AccessToken, nil
}

func (c credential) authorized() bool {
	return c.Subject != "" && c.AccessToken != "" && c.RefreshToken != "" && c.ClientID != "" &&
		slices.Contains(strings.Fields(c.Scope), planScope)
}

func (c *credential) replaceTokens(t tokenResponse, refresh bool) error {
	scope := t.Scope
	if refresh && scope == "" {
		scope = c.Scope
	}
	scopes := strings.Fields(scope)
	if !slices.Contains(scopes, planScope) || !slices.Contains(scopes, "resource.invoke") {
		return errors.New("ChatGPT plan access was not granted")
	}
	if !strings.EqualFold(t.Type, "Bearer") || t.AccessToken == "" || t.RefreshToken == "" || t.Expires <= 0 || t.Expires > 86400 {
		return errors.New("OpenAI returned incomplete session credentials")
	}
	c.Scope, c.AccessToken, c.RefreshToken = scope, t.AccessToken, t.RefreshToken
	c.Expires = time.Now().UTC().Add(time.Duration(t.Expires) * time.Second)
	return nil
}

func (s *Session) exchange(ctx context.Context, form url.Values) (tokenResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return tokenResponse{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := s.client.Do(req)
	if err != nil {
		return tokenResponse{}, errors.New("could not reach the OpenAI token service")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		var failure struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(res.Body, 64*1024)).Decode(&failure)
		switch failure.Error {
		case "invalid_grant", "invalid_refresh_token", "token_expired", "refresh_token_expired", "refresh_token_invalidated", "refresh_token_reused":
			if form.Get("grant_type") == "refresh_token" {
				return tokenResponse{}, errRefreshRejected
			}
			return tokenResponse{}, errors.New("ChatGPT authorization expired or was rejected; run --ai-login again")
		case "invalid_client":
			return tokenResponse{}, errors.New("OpenAI rejected this ChatGPT client registration (invalid_client)")
		}
		return tokenResponse{}, fmt.Errorf("OpenAI token service returned HTTP %d", res.StatusCode)
	}
	var out tokenResponse
	if err := json.NewDecoder(io.LimitReader(res.Body, 64*1024)).Decode(&out); err != nil {
		return tokenResponse{}, errors.New("invalid response from the OpenAI token service")
	}
	return out, nil
}

func (s *Session) load() (credential, error) {
	info, err := os.Lstat(s.Path)
	if err != nil {
		return credential{}, err
	}
	if !info.Mode().IsRegular() || (runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0) {
		return credential{}, errors.New("ChatGPT credential path must be a private regular file (0600)")
	}
	f, err := os.Open(s.Path)
	if err != nil {
		return credential{}, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return credential{}, errors.New("ChatGPT credential file changed while opening; retry")
	}
	var c credential
	if err := json.NewDecoder(io.LimitReader(f, 64*1024)).Decode(&c); err != nil {
		return credential{}, errors.New("invalid ChatGPT credential file")
	}
	return c, nil
}

func (s *Session) save(c credential) error {
	dir := filepath.Dir(s.Path)
	f, err := os.CreateTemp(dir, ".stoneage-session-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err := json.NewEncoder(f).Encode(c); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), s.Path)
}

// Both the login command and game server use this lock around rotating credentials.
func (s *Session) lock(ctx context.Context) (func(), error) {
	dir := s.Path + ".lock"
	ticker := time.NewTicker(120 * time.Millisecond)
	defer ticker.Stop()
	for {
		if err := os.Mkdir(dir, 0700); err == nil {
			return func() { _ = os.Remove(dir) }, nil
		} else if !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, errors.New("ChatGPT session is locked by another login or refresh")
		case <-ticker.C:
		}
	}
}
