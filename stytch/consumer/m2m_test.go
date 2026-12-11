package consumer_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stytchauth/stytch-go/v19/stytch/stytcherror"

	"filippo.io/mldsa"
	"github.com/MicahParks/keyfunc/v2"
	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stytchauth/stytch-go/v19/stytch"
	"github.com/stytchauth/stytch-go/v19/stytch/config"
	"github.com/stytchauth/stytch-go/v19/stytch/consumer"
	"github.com/stytchauth/stytch-go/v19/stytch/consumer/m2m"
	"github.com/stytchauth/stytch-go/v19/stytch/shared"
)

func TestM2MClient_Token(t *testing.T) {
	client := &stytch.DefaultClient{
		Config: &config.Config{
			ProjectID: "some-project-id-0000-000-000-0000",
		},
		// In these tests, the keyset has already been downloaded, so no other network requests
		// should be made.
		HTTPClient: http.DefaultClient,
	}
	expectedClientID := "mock_client_id"
	expectedClientSecret := "mock_client_id"
	scopes := []string{"read:users", "write:users"}
	expectedScope := "read:users write:users"

	t.Run("sends token request", func(t *testing.T) {
		svr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "/v1/public/some-project-id-0000-000-000-0000/oauth2/token", r.URL.Path)
			assert.Equal(t, "application/x-www-form-urlencoded", r.Header.Get("content-type"))
			bytes, err := io.ReadAll(r.Body)
			require.NoError(t, err)

			params, err := url.ParseQuery(string(bytes))
			require.NoError(t, err)

			assert.Equal(t, expectedClientID, params.Get("client_id"))
			assert.Equal(t, expectedClientSecret, params.Get("client_secret"))
			assert.Equal(t, "client_credentials", params.Get("grant_type"))
			assert.Equal(t, expectedScope, params.Get("scope"))

			w.WriteHeader(http.StatusOK)
			_, err = w.Write([]byte(`{ "access_token": "mock-token", "expires_in": 3600, "token_type": "bearer" }`))
			assert.NoError(t, err)
		}))

		client.Config.BaseURI = config.BaseURI(svr.URL)

		res, err := consumer.NewM2MClient(client, nil).Token(context.Background(), &m2m.TokenParams{
			ClientID:     expectedClientID,
			ClientSecret: expectedClientSecret,
			Scopes:       scopes,
		})
		require.NoError(t, err)

		expected := &m2m.TokenResponse{
			AccessToken: "mock-token",
			ExpiresIn:   3600,
			TokenType:   "bearer",
		}
		assert.Equal(t, expected, res)
	})

	t.Run("handles error response", func(t *testing.T) {
		svr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
			_, err := w.Write([]byte(`{ "error":"invalid_client" }`))
			assert.NoError(t, err)
		}))

		client.Config.BaseURI = config.BaseURI(svr.URL)

		res, err := consumer.NewM2MClient(client, nil).Token(context.Background(), &m2m.TokenParams{
			ClientID:     expectedClientID,
			ClientSecret: expectedClientSecret,
			Scopes:       scopes,
		})
		assert.Nil(t, res)
		var stytchErr stytcherror.OAuth2Error
		assert.ErrorAs(t, err, &stytchErr)
	})
}

func TestM2MClient_AuthenticateToken(t *testing.T) {
	client := &stytch.DefaultClient{
		Config: &config.Config{
			Env:       config.EnvTest,
			BaseURI:   "https://example.test/v1",
			ProjectID: "project-test-00000000-0000-0000-0000-000000000000",
			Secret:    "secret-test-11111111-1111-1111-1111-111111111111",
		},
		// In these tests, the keyset has already been downloaded, so no other network requests
		// should be made.
		HTTPClient: nil,
	}

	key := rsaKey(t)
	keyID := "jwk-test-22222222-2222-2222-2222-222222222222"
	jwks := shared.NewJWKS(keyfunc.NewGiven(map[string]keyfunc.GivenKey{
		keyID: keyfunc.NewGivenRSA(&key.PublicKey, keyfunc.GivenKeyOptions{Algorithm: "RS256"}),
	}))

	m2mClient := consumer.NewM2MClient(client, jwks)

	t.Run("expired JWT", func(t *testing.T) {
		iat := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
		exp := iat.Add(time.Minute)

		claims := sandboxM2MClaims(t, iat, exp, "read:users")
		token := signJWT(t, keyID, key, claims)

		s, err := m2mClient.AuthenticateToken(context.Background(), &m2m.AuthenticateTokenParams{
			AccessToken: token,
		})
		assert.ErrorIs(t, err, jwt.ErrTokenExpired)
		assert.Nil(t, s)
	})

	t.Run("stale JWT", func(t *testing.T) {
		iat := time.Now().UTC().Add(-3 * time.Minute).Truncate(time.Second)
		exp := iat.Add(time.Hour)

		claims := sandboxM2MClaims(t, iat, exp, "read:users")
		token := signJWT(t, keyID, key, claims)

		s, err := m2mClient.AuthenticateToken(context.Background(), &m2m.AuthenticateTokenParams{
			AccessToken: token,
			MaxTokenAge: time.Minute,
		})
		assert.ErrorIs(t, err, m2m.ErrJWTTooOld)
		assert.Nil(t, s)
	})

	t.Run("incorrect audience", func(t *testing.T) {
		iat := time.Now().UTC().Truncate(time.Second)
		exp := iat.Add(time.Hour)

		claims := sandboxM2MClaims(t, iat, exp, "read:users")
		claims["aud"] = "not this project"

		token := signJWT(t, keyID, key, claims)

		s, err := m2mClient.AuthenticateToken(context.Background(), &m2m.AuthenticateTokenParams{
			AccessToken: token,
		})
		assert.ErrorIs(t, err, jwt.ErrTokenInvalidAudience)
		assert.Nil(t, s)
	})

	t.Run("incorrect issuer", func(t *testing.T) {
		iat := time.Now().UTC().Truncate(time.Second)
		exp := iat.Add(time.Hour)

		claims := sandboxM2MClaims(t, iat, exp, "read:users")
		claims["iss"] = "not this project"

		token := signJWT(t, keyID, key, claims)

		s, err := m2mClient.AuthenticateToken(context.Background(), &m2m.AuthenticateTokenParams{
			AccessToken: token,
		})
		assert.ErrorIs(t, err, jwt.ErrTokenInvalidIssuer)
		assert.Nil(t, s)
	})

	t.Run("fallback issuer matches", func(t *testing.T) {
		// We run into this case when a customer is using a custom base URI (usually a CNAME pointing at the Stytch API).
		// Instead of returning the `stytch.com/<project_id>` issuer for CNAMEd domains, we return the URL they used to
		// make the request. This is in line with the OIDC spec, which states that the issuer should match the URLs used to
		// make requests.
		iat := time.Now().UTC().Truncate(time.Second)
		exp := iat.Add(time.Hour)

		claims := sandboxM2MClaims(t, iat, exp, "read:users")
		claims["iss"] = "https://example.test/v1"

		token := signJWT(t, keyID, key, claims)

		_, err := m2mClient.AuthenticateToken(context.Background(), &m2m.AuthenticateTokenParams{
			AccessToken: token,
		})
		assert.NoError(t, err)
	})

	t.Run("missing scopes", func(t *testing.T) {
		iat := time.Now().UTC().Truncate(time.Second)
		exp := iat.Add(time.Hour)

		claims := sandboxM2MClaims(t, iat, exp, "read:users")

		token := signJWT(t, keyID, key, claims)

		s, err := m2mClient.AuthenticateToken(context.Background(), &m2m.AuthenticateTokenParams{
			AccessToken:    token,
			RequiredScopes: []string{"write:users"},
		})
		assert.ErrorContains(t, err, stytcherror.NewM2MPermissionError().Error())
		assert.Nil(t, s)
	})

	t.Run("valid JWT", func(t *testing.T) {
		iat := time.Now().UTC().Truncate(time.Second)
		exp := iat.Add(time.Hour)

		claims := sandboxM2MClaims(t, iat, exp, "read:users read:books write:penguins")

		token := signJWT(t, keyID, key, claims)

		tok, err := m2mClient.AuthenticateToken(context.Background(), &m2m.AuthenticateTokenParams{
			AccessToken:    token,
			RequiredScopes: []string{"write:penguins", "read:books"},
		})
		require.NoError(t, err)

		expected := &m2m.AuthenticateTokenResponse{
			Scopes:   []string{"read:users", "read:books", "write:penguins"},
			ClientID: "m2m-client-live-63532f0c-b600-425b-a5b5-3a42ead94a8e",
			CustomClaims: map[string]any{
				"custom key": "custom value",
			},
		}

		assert.Equal(t, expected, tok)
	})
}

func sandboxM2MClaims(t *testing.T, iat, exp time.Time, scope string) jwt.MapClaims {
	return jwt.MapClaims{
		"scope":      scope,
		"iss":        "stytch.com/project-test-00000000-0000-0000-0000-000000000000",
		"aud":        []string{"project-test-00000000-0000-0000-0000-000000000000"},
		"sub":        "m2m-client-live-63532f0c-b600-425b-a5b5-3a42ead94a8e",
		"iat":        jwt.NewNumericDate(iat),
		"nbf":        jwt.NewNumericDate(iat),
		"exp":        jwt.NewNumericDate(iat.Add(5 * time.Minute)),
		"custom key": "custom value",
	}
}

func TestM2MClient_AuthenticateToken_MLDSA44(t *testing.T) {
	client := &stytch.DefaultClient{
		Config: &config.Config{
			Env:       config.EnvTest,
			BaseURI:   "https://example.test/v1",
			ProjectID: "project-test-00000000-0000-0000-0000-000000000000",
			Secret:    "secret-test-11111111-1111-1111-1111-111111111111",
		},
		HTTPClient: nil,
	}

	rsaPrivateKey := rsaKey(t)
	rsaKeyID := "jwk-test-22222222-2222-2222-2222-222222222222"
	mldsaPrivateKey, err := mldsa.GenerateKey(mldsa.MLDSA44())
	require.NoError(t, err)
	mldsaKeyID := "jwk-test-33333333-3333-3333-3333-333333333333"

	// The keyset mixes an RSA key and an AKP key, as the API publishes them when "Publish PQ key"
	// is on for the project.
	keyset := map[string]any{
		"keys": []map[string]any{
			{
				"kty":     "AKP",
				"use":     "sig",
				"key_ops": []string{"verify"},
				"alg":     "ML-DSA-44",
				"kid":     mldsaKeyID,
				"pub":     base64.RawURLEncoding.EncodeToString(mldsaPrivateKey.PublicKey().Bytes()),
			},
			{
				"kty": "RSA",
				"use": "sig",
				"alg": "RS256",
				"kid": rsaKeyID,
				"n":   base64.RawURLEncoding.EncodeToString(rsaPrivateKey.N.Bytes()),
				"e":   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(rsaPrivateKey.E)).Bytes()),
			},
		},
	}
	svr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.NoError(t, json.NewEncoder(w).Encode(keyset))
	}))
	t.Cleanup(svr.Close)

	jwks, err := shared.GetJWKS(svr.URL, keyfunc.Options{})
	require.NoError(t, err)
	t.Cleanup(jwks.EndBackground)

	m2mClient := consumer.NewM2MClient(client, jwks)

	signMLDSA := func(t *testing.T, keyID string, claims jwt.Claims) string {
		token := jwt.NewWithClaims(shared.SigningMethodMLDSA44, claims)
		token.Header["kid"] = keyID
		signed, err := token.SignedString(mldsaPrivateKey)
		require.NoError(t, err)
		return signed
	}

	t.Run("valid ML-DSA-44 JWT", func(t *testing.T) {
		iat := time.Now().UTC().Truncate(time.Second)
		claims := sandboxM2MClaims(t, iat, iat.Add(time.Hour), "read:users")

		tok, err := m2mClient.AuthenticateToken(context.Background(), &m2m.AuthenticateTokenParams{
			AccessToken: signMLDSA(t, mldsaKeyID, claims),
		})
		require.NoError(t, err)
		assert.Equal(t, "m2m-client-live-63532f0c-b600-425b-a5b5-3a42ead94a8e", tok.ClientID)
	})

	t.Run("tampered ML-DSA-44 JWT", func(t *testing.T) {
		iat := time.Now().UTC().Truncate(time.Second)
		token := signMLDSA(t, mldsaKeyID, sandboxM2MClaims(t, iat, iat.Add(time.Hour), "read:users"))

		// Swap in claims with a wider scope, keeping the original signature.
		forged := signMLDSA(t, mldsaKeyID, sandboxM2MClaims(t, iat, iat.Add(time.Hour), "read:users write:users"))
		parts := strings.Split(token, ".")
		forgedParts := strings.Split(forged, ".")
		tampered := strings.Join([]string{parts[0], forgedParts[1], parts[2]}, ".")

		s, err := m2mClient.AuthenticateToken(context.Background(), &m2m.AuthenticateTokenParams{
			AccessToken: tampered,
		})
		assert.ErrorIs(t, err, jwt.ErrSignatureInvalid)
		assert.Nil(t, s)
	})

	t.Run("RS256 JWT from the same keyset", func(t *testing.T) {
		iat := time.Now().UTC().Truncate(time.Second)
		claims := sandboxM2MClaims(t, iat, iat.Add(time.Hour), "read:users")

		_, err := m2mClient.AuthenticateToken(context.Background(), &m2m.AuthenticateTokenParams{
			AccessToken: signJWT(t, rsaKeyID, rsaPrivateKey, claims),
		})
		assert.NoError(t, err)
	})

	t.Run("unknown key ID", func(t *testing.T) {
		iat := time.Now().UTC().Truncate(time.Second)
		claims := sandboxM2MClaims(t, iat, iat.Add(time.Hour), "read:users")

		s, err := m2mClient.AuthenticateToken(context.Background(), &m2m.AuthenticateTokenParams{
			AccessToken: signMLDSA(t, "jwk-test-unknown", claims),
		})
		assert.ErrorIs(t, err, keyfunc.ErrKIDNotFound)
		assert.Nil(t, s)

		s, err = m2mClient.AuthenticateToken(context.Background(), &m2m.AuthenticateTokenParams{
			AccessToken: signJWT(t, "jwk-test-unknown", rsaPrivateKey, claims),
		})
		assert.ErrorIs(t, err, keyfunc.ErrKIDNotFound)
		assert.Nil(t, s)
	})
}
