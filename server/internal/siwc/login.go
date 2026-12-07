package siwc

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

const dynamicClient = "dynamic_agent_client"
const callbackPath = "/auth/callback"
const loginScopes = "openid profile email offline_access resource.invoke chatgpt.tokens.use.direct"

type authAttempt struct {
	state, nonce, verifier, redirect, issuedClient, host string
}

func (a authAttempt) authorizationURL() string {
	client := a.issuedClient
	if client == "" {
		client = dynamicClient
	}
	hash := sha256.Sum256([]byte(a.verifier))
	q := url.Values{
		"client_id": {client}, "ext_agent_host_id": {a.host},
		"redirect_uri": {a.redirect}, "response_type": {"code"}, "scope": {loginScopes},
		"resource": {resource}, "state": {a.state}, "nonce": {a.nonce},
		"code_challenge_method": {"S256"}, "code_challenge": {base64.RawURLEncoding.EncodeToString(hash[:])},
	}
	if a.issuedClient == "" {
		q.Set("agent_name_hint", "Stoneage AI Game")
	}
	return issuer + "/api/accounts/authorize?" + q.Encode()
}

type callback struct {
	code, clientID string
	err            error
}

func (a authAttempt) validate(q url.Values) callback {
	if !onlyValue(q, "state") || subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(a.state)) != 1 {
		return callback{err: errors.New("incorrect authorization state")}
	}
	if q.Has("error") {
		return callback{err: errors.New("authorization was not completed in the browser")}
	}
	client := q.Get("client_id")
	if a.issuedClient != "" {
		if q.Has("client_id") && (!onlyValue(q, "client_id") || client != a.issuedClient) {
			return callback{err: errors.New("authorization returned a different registration")}
		}
		client = a.issuedClient
	} else if !onlyValue(q, "client_id") || !validClientID(client) {
		return callback{err: errors.New("authorization did not return an issued client ID")}
	}
	if !onlyValue(q, "code") || len(q.Get("code")) > 8192 || q.Get("code") == "" {
		return callback{err: errors.New("authorization did not return a valid code")}
	}
	return callback{code: q.Get("code"), clientID: client}
}

func validClientID(id string) bool {
	return id != "" && id != dynamicClient && len(id) <= 256 &&
		!strings.ContainsFunc(id, func(c rune) bool {
			return !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_')
		})
}

func onlyValue(q url.Values, key string) bool { return len(q[key]) == 1 }

func randomSecret() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func newHostID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("urn:uuid:%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:]), nil
}

func (s *Session) Login(ctx context.Context, callbackPort int, present func(string)) error {
	if callbackPort < 0 || callbackPort > 65535 {
		return errors.New("ChatGPT authorization callback port must be between 0 and 65535")
	}
	if err := os.MkdirAll(filepath.Dir(s.Path), 0700); err != nil {
		return err
	}
	unlock, err := s.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	c, err := s.load()
	if errors.Is(err, os.ErrNotExist) {
		c.HostID, err = newHostID()
		if err == nil {
			err = s.save(c)
		}
	}
	if err != nil {
		return err
	}
	if c.HostID == "" || (c.ClientID != "" && !validClientID(c.ClientID)) {
		return errors.New("invalid saved ChatGPT registration")
	}
	a := authAttempt{issuedClient: c.ClientID, host: c.HostID}
	if a.state, err = randomSecret(); err != nil {
		return err
	}
	if a.nonce, err = randomSecret(); err != nil {
		return err
	}
	if a.verifier, err = randomSecret(); err != nil {
		return err
	}

	listener, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(callbackPort)))
	if err != nil {
		return fmt.Errorf("could not listen for the local authorization callback: %w", err)
	}
	defer listener.Close()
	a.redirect = "http://" + listener.Addr().String() + callbackPath
	callbacks := make(chan callback, 1)
	var received atomic.Bool
	server := &http.Server{ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second, MaxHeaderBytes: 32 * 1024,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Referrer-Policy", "no-referrer")
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			if r.Method != http.MethodGet || r.URL.Path != callbackPath || r.Host != listener.Addr().String() {
				http.NotFound(w, r)
				return
			}
			query := r.URL.Query()
			if !onlyValue(query, "state") || subtle.ConstantTimeCompare([]byte(query.Get("state")), []byte(a.state)) != 1 {
				http.Error(w, "无效的授权请求。", http.StatusBadRequest)
				return
			}
			if !received.CompareAndSwap(false, true) {
				http.Error(w, "授权请求已接收。", http.StatusConflict)
				return
			}
			result := a.validate(query)
			if result.err != nil {
				http.Error(w, "未完成授权。请回到终端查看。", http.StatusBadRequest)
			} else {
				fmt.Fprintln(w, "已收到授权，请回到终端查看验证结果。")
			}
			callbacks <- result
		}),
	}
	defer server.Close()
	serveErr := make(chan error, 1)
	go func() { serveErr <- server.Serve(listener) }()
	present(a.authorizationURL())
	var result callback
	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-serveErr:
		return err
	case result = <-callbacks:
	}
	if result.err != nil {
		return result.err
	}
	out, err := s.exchange(ctx, url.Values{
		"grant_type": {"authorization_code"}, "client_id": {result.clientID},
		"code": {result.code}, "code_verifier": {a.verifier},
		"redirect_uri": {a.redirect}, "resource": {resource},
	})
	if err != nil {
		return err
	}
	subject, err := s.verifyIdentity(ctx, out.IDToken, out.AccessToken, result.clientID, a.nonce)
	if err != nil {
		return err
	}
	if c.Subject != "" && c.Subject != subject {
		return errors.New("the signed-in ChatGPT account differs from this session's owner")
	}
	if err := c.replaceTokens(out, false); err != nil {
		return err
	}
	c.ClientID, c.Subject, c.IDToken = result.clientID, subject, out.IDToken
	return s.save(c)
}

func (s *Session) Models(ctx context.Context) ([]string, error) {
	token, err := s.AccessToken(ctx)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, resource+"/models", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	res, err := s.client.Do(req)
	if err != nil {
		return nil, errors.New("could not list ChatGPT plan models")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("model list returned HTTP %d", res.StatusCode)
	}
	var list struct {
		Models []struct {
			Slug       string
			Visibility string
		} `json:"models"`
		Data []struct{ ID string } `json:"data"`
	}
	const maxCatalogBytes = 8 << 20
	body, err := io.ReadAll(io.LimitReader(res.Body, maxCatalogBytes+1))
	if err != nil {
		return nil, errors.New("could not read ChatGPT model list")
	}
	if len(body) > maxCatalogBytes {
		return nil, errors.New("ChatGPT model list exceeds 8 MiB")
	}
	if err := json.Unmarshal(body, &list); err != nil {
		var syntax *json.SyntaxError
		var fieldType *json.UnmarshalTypeError
		switch {
		case errors.As(err, &syntax):
			return nil, fmt.Errorf("invalid model list JSON (%d bytes, error near byte %d)", len(body), syntax.Offset)
		case errors.As(err, &fieldType):
			return nil, fmt.Errorf("unexpected model list structure (JSON %s, expected %s, near byte %d)", fieldType.Value, fieldType.Type, fieldType.Offset)
		default:
			return nil, errors.New("invalid model list")
		}
	}
	var ids []string
	if list.Models != nil {
		for _, model := range list.Models {
			if slug := strings.TrimSpace(model.Slug); model.Visibility == "list" && slug != "" && !slices.Contains(ids, slug) {
				ids = append(ids, slug)
			}
		}
	} else {
		for _, model := range list.Data {
			if id := strings.TrimSpace(model.ID); id != "" {
				ids = append(ids, id)
			}
		}
		slices.Sort(ids)
		ids = slices.Compact(ids)
	}
	if len(ids) == 0 {
		return nil, errors.New("no visible models for this ChatGPT registration")
	}
	return ids, nil
}
