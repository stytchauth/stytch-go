package stytch

import (
	"fmt"
	"strings"

	"github.com/stytchauth/stytch-go/v18/stytch/stytcherror"
)

const maxPathDecodeLayers = 5

// ValidateRequestPath rejects paths that would not route to the intended endpoint. Callers pass the
// path without its query string.
func ValidateRequestPath(path string) error {
	if strings.ContainsAny(path, `?#\`) {
		return invalidPathError(path)
	}
	for _, segment := range strings.Split(path, "/") {
		if !validPathSegment(segment) {
			return invalidPathError(path)
		}
	}
	return nil
}

func validPathSegment(segment string) bool {
	layer := segment
	for i := 0; ; i++ {
		if layer == "." || layer == ".." || strings.ContainsAny(layer, `/?#\`) {
			return false
		}
		decoded := percentDecode(layer)
		if decoded == layer {
			return true
		}
		if i == maxPathDecodeLayers {
			return false
		}
		layer = decoded
	}
}

// percentDecode leaves malformed escapes in place instead of failing like url.PathUnescape.
func percentDecode(s string) string {
	if !strings.Contains(s, "%") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) && isHex(s[i+1]) && isHex(s[i+2]) {
			b.WriteByte(unhex(s[i+1])<<4 | unhex(s[i+2]))
			i += 2
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func isHex(c byte) bool {
	return ('0' <= c && c <= '9') || ('a' <= c && c <= 'f') || ('A' <= c && c <= 'F')
}

func unhex(c byte) byte {
	switch {
	case '0' <= c && c <= '9':
		return c - '0'
	case 'a' <= c && c <= 'f':
		return c - 'a' + 10
	default:
		return c - 'A' + 10
	}
}

func invalidPathError(path string) error {
	return fmt.Errorf("%w: %q", stytcherror.ErrInvalidRequestPath, path)
}
