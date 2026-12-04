package siwc

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"slices"
	"strings"
	"time"
)

func (s *Session) verifyIdentity(ctx context.Context, token, accessToken, clientID, nonce string) (string, error) {
	parts := strings.Split(token, ".")
	invalid := errors.New("OpenAI ID token did not pass verification")
	if len(parts) != 3 || len(token) > 48*1024 {
		return "", invalid
	}
	var header struct {
		Alg string `json:"alg"`
		Key string `json:"kid"`
	}
	if !decodeJWTPart(parts[0], &header) || header.Alg != "RS256" || header.Key == "" {
		return "", invalid
	}
	var claims struct {
		Issuer          string          `json:"iss"`
		Subject         string          `json:"sub"`
		Audience        json.RawMessage `json:"aud"`
		AuthorizedParty string          `json:"azp"`
		Nonce           string          `json:"nonce"`
		Expires         int64           `json:"exp"`
		Issued          int64           `json:"iat"`
		NotBefore       int64           `json:"nbf"`
		AccessHash      string          `json:"at_hash"`
	}
	if !decodeJWTPart(parts[1], &claims) {
		return "", invalid
	}
	if claims.AccessHash != "" {
		hash := sha256.Sum256([]byte(accessToken))
		if base64.RawURLEncoding.EncodeToString(hash[:16]) != claims.AccessHash {
			return "", invalid
		}
	}
	var audience []string
	if len(claims.Audience) > 0 && claims.Audience[0] == '"' {
		var single string
		if json.Unmarshal(claims.Audience, &single) != nil {
			return "", invalid
		}
		audience = []string{single}
	} else if json.Unmarshal(claims.Audience, &audience) != nil {
		return "", invalid
	}
	now := time.Now().Unix()
	if claims.Issuer != issuer || claims.Subject == "" || claims.Nonce != nonce || nonce == "" ||
		claims.Expires <= now-5 || claims.Issued <= 0 || claims.Issued > now+5 || claims.NotBefore > now+5 ||
		!slices.Contains(audience, clientID) || ((len(audience) > 1 || claims.AuthorizedParty != "") && claims.AuthorizedParty != clientID) {
		return "", invalid
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, issuer+"/.well-known/jwks.json", nil)
	if err != nil {
		return "", invalid
	}
	res, err := s.client.Do(req)
	if err != nil {
		return "", errors.New("could not fetch OpenAI identity verification keys")
	}
	defer res.Body.Close()
	var keys struct {
		Keys []struct {
			Key  string `json:"kid"`
			Type string `json:"kty"`
			Alg  string `json:"alg"`
			Use  string `json:"use"`
			N    string `json:"n"`
			E    string `json:"e"`
		} `json:"keys"`
	}
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 128*1024)).Decode(&keys) != nil {
		return "", invalid
	}
	var pub *rsa.PublicKey
	for _, k := range keys.Keys {
		if k.Key != header.Key {
			continue
		}
		if pub != nil || k.Type != "RSA" || (k.Alg != "" && k.Alg != "RS256") || (k.Use != "" && k.Use != "sig") {
			return "", invalid
		}
		mod, nErr := base64.RawURLEncoding.DecodeString(k.N)
		exp, eErr := base64.RawURLEncoding.DecodeString(k.E)
		if nErr != nil || eErr != nil || len(mod) < 256 || len(mod) > 1024 || len(exp) == 0 || len(exp) > 4 {
			return "", invalid
		}
		n, e := new(big.Int).SetBytes(mod), new(big.Int).SetBytes(exp).Int64()
		if n.BitLen() < 2048 || e < 3 || e > 1<<31-1 || e%2 == 0 {
			return "", invalid
		}
		pub = &rsa.PublicKey{N: n, E: int(e)}
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	hash := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if pub == nil || err != nil || rsa.VerifyPKCS1v15(pub, crypto.SHA256, hash[:], sig) != nil {
		return "", invalid
	}
	return claims.Subject, nil
}

func decodeJWTPart(part string, target any) bool {
	raw, err := base64.RawURLEncoding.DecodeString(part)
	return err == nil && json.Unmarshal(raw, target) == nil
}
