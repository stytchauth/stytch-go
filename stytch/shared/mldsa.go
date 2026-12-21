package shared

import (
	"filippo.io/mldsa"
	"github.com/golang-jwt/jwt/v5"
)

// SigningMethodMLDSA44 signs and verifies JWTs with ML-DSA-44, using the "ML-DSA-44" JWS
// algorithm from RFC 9964. golang-jwt has no built-in post-quantum methods, so this one is
// registered in init.
var SigningMethodMLDSA44 = signingMethodMLDSA{}

func init() {
	jwt.RegisterSigningMethod(SigningMethodMLDSA44.Alg(), func() jwt.SigningMethod {
		return SigningMethodMLDSA44
	})
}

type signingMethodMLDSA struct{}

func (m signingMethodMLDSA) Alg() string {
	return "ML-DSA-44"
}

// Sign expects a *mldsa.PrivateKey.
func (m signingMethodMLDSA) Sign(signingString string, key any) ([]byte, error) {
	privateKey, ok := key.(*mldsa.PrivateKey)
	if !ok {
		return nil, jwt.ErrInvalidKeyType
	}
	if privateKey.PublicKey().Parameters() != mldsa.MLDSA44() {
		return nil, jwt.ErrInvalidKey
	}
	// The JWS signature is pure ML-DSA over the signing input, with an empty context (RFC 9964).
	return privateKey.Sign(nil, []byte(signingString), nil)
}

// Verify expects a *mldsa.PublicKey.
func (m signingMethodMLDSA) Verify(signingString string, sig []byte, key any) error {
	publicKey, ok := key.(*mldsa.PublicKey)
	if !ok {
		return jwt.ErrInvalidKeyType
	}
	if publicKey.Parameters() != mldsa.MLDSA44() {
		return jwt.ErrInvalidKey
	}
	err := mldsa.Verify(publicKey, []byte(signingString), sig, nil)
	if err != nil {
		return jwt.ErrSignatureInvalid
	}
	return nil
}
