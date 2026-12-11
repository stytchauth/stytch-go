package shared

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"

	"filippo.io/mldsa"
	"github.com/MicahParks/keyfunc/v2"
	"github.com/golang-jwt/jwt/v5"
)

// JWKS is a project's JSON Web Key Set. keyfunc handles the RSA keys and drops the AKP keys that
// hold ML-DSA-44 public keys, so JWKS parses those itself from each response that keyfunc fetches.
type JWKS struct {
	keyfunc *keyfunc.JWKS

	mu        sync.RWMutex
	mldsaKeys map[string]*mldsa.PublicKey
}

// NewJWKS wraps a keyset that has no ML-DSA-44 keys, such as one from keyfunc.NewGiven.
func NewJWKS(jwks *keyfunc.JWKS) *JWKS {
	return &JWKS{keyfunc: jwks}
}

// GetJWKS fetches the JWKS at jwksURL and keeps it refreshed in the background, as keyfunc.Get does.
func GetJWKS(jwksURL string, options keyfunc.Options) (*JWKS, error) {
	j := &JWKS{}

	extract := options.ResponseExtractor
	if extract == nil {
		extract = keyfunc.ResponseExtractorStatusOK
	}
	options.ResponseExtractor = func(ctx context.Context, resp *http.Response) (json.RawMessage, error) {
		raw, err := extract(ctx, resp)
		if err != nil {
			return nil, err
		}
		keys, err := parseMLDSAKeys(raw)
		if err != nil {
			return nil, err
		}
		j.mu.Lock()
		j.mldsaKeys = keys
		j.mu.Unlock()
		return raw, nil
	}

	jwks, err := keyfunc.Get(jwksURL, options)
	if err != nil {
		return nil, err
	}
	j.keyfunc = jwks
	return j, nil
}

// Keyfunc matches the signature of jwt.Keyfunc. ML-DSA-44 tokens are checked against the AKP keys,
// and every other token is passed to keyfunc unchanged.
func (j *JWKS) Keyfunc(token *jwt.Token) (any, error) {
	if token.Method.Alg() != SigningMethodMLDSA44.Alg() {
		return j.keyfunc.Keyfunc(token)
	}

	kid, ok := token.Header["kid"].(string)
	if !ok {
		return nil, fmt.Errorf("%w: could not find kid in JWT header", keyfunc.ErrKID)
	}
	key := j.mldsaKey(kid)
	if key != nil {
		return key, nil
	}

	// For an unknown kid, keyfunc refreshes the keyset (subject to its rate limit), which also
	// refreshes the AKP keys. keyfunc reports the kid as not found either way, since it has no
	// AKP keys, so the result only matters if the refresh did not happen.
	_, err := j.keyfunc.Keyfunc(token)
	if err != nil && !errors.Is(err, keyfunc.ErrKIDNotFound) {
		return nil, err
	}
	key = j.mldsaKey(kid)
	if key != nil {
		return key, nil
	}
	return nil, keyfunc.ErrKIDNotFound
}

// EndBackground stops the background refresh of the keyset.
func (j *JWKS) EndBackground() {
	j.keyfunc.EndBackground()
}

func (j *JWKS) mldsaKey(kid string) *mldsa.PublicKey {
	j.mu.RLock()
	defer j.mu.RUnlock()
	return j.mldsaKeys[kid]
}

// parseMLDSAKeys returns the ML-DSA-44 public keys in a raw JWKS, by kid.
func parseMLDSAKeys(raw json.RawMessage) (map[string]*mldsa.PublicKey, error) {
	var keyset struct {
		Keys []struct {
			Kty string `json:"kty"`
			Alg string `json:"alg"`
			Kid string `json:"kid"`
			Pub string `json:"pub"`
		} `json:"keys"`
	}
	err := json.Unmarshal(raw, &keyset)
	if err != nil {
		return nil, err
	}

	keys := make(map[string]*mldsa.PublicKey)
	for _, k := range keyset.Keys {
		// The API serves an empty "pub" to projects without post-quantum signing, so that key
		// cannot be used and is ignored, like any key of a type we do not know.
		if k.Kty != "AKP" || k.Alg != SigningMethodMLDSA44.Alg() || k.Pub == "" {
			continue
		}
		pub, err := base64.RawURLEncoding.DecodeString(k.Pub)
		if err != nil {
			continue
		}
		key, err := mldsa.NewPublicKey(mldsa.MLDSA44(), pub)
		if err != nil {
			continue
		}
		keys[k.Kid] = key
	}
	return keys, nil
}
