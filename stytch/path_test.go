package stytch_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stytchauth/stytch-go/v18/stytch"
	"github.com/stytchauth/stytch-go/v18/stytch/config"
	"github.com/stytchauth/stytch-go/v18/stytch/consumer/stytchapi"
	"github.com/stytchauth/stytch-go/v18/stytch/consumer/users"
	"github.com/stytchauth/stytch-go/v18/stytch/stytcherror"
)

func TestValidateRequestPath_RejectsMalformedPaths(t *testing.T) {
	for _, id := range []string{
		"../x", "..", ".", "a/../b", "%2e%2e", "%2e%2e/x", "%2E", "a%2Fb", "a?b=1", "a#b", `a\b`,
		"%252e%252e/x", "%25252e%25252e/x", "%25%32%65%25%32%65/x", "a%252Fb", "a%5Cb", "a%3Fb", "a%23b",
		"%2525252525252e",
	} {
		path := "/v1/b2b/organizations/" + id + "/members"
		assert.ErrorIs(t, stytch.ValidateRequestPath(path), stytcherror.ErrInvalidRequestPath, path)
	}
}

func TestValidateRequestPath_AllowsNormalPaths(t *testing.T) {
	for _, path := range []string{
		"/v1/users/user-test-123",
		"/v1/b2b/organizations/organization-test-1/members/member-test-2",
		"/v1/users/a.b",
		"/v1/users/a%20b/x.y",
		"/v1/users/a%2Bb%40c",
		"/v1/users/%25zz",
		"/v1/users/",
	} {
		assert.NoError(t, stytch.ValidateRequestPath(path), path)
	}
}

func TestUsers_RejectsMalformedIDsWithoutSending(t *testing.T) {
	sent := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent = true
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	client := &stytch.DefaultClient{
		Config:     &config.Config{BaseURI: config.BaseURI(srv.URL)},
		HTTPClient: srv.Client(),
	}
	api, err := stytchapi.NewClient("project-test-00000000-0000-0000-0000-000000000000", "secret",
		stytchapi.WithClient(client), stytchapi.WithSkipJWKSInitialization())
	require.NoError(t, err)

	for _, id := range []string{"..", ".", "%2e%2e"} {
		_, err := api.Users.Get(context.Background(), &users.GetParams{UserID: id})
		assert.ErrorIs(t, err, stytcherror.ErrInvalidRequestPath)
		_, err = api.Users.Delete(context.Background(), &users.DeleteParams{UserID: id})
		assert.ErrorIs(t, err, stytcherror.ErrInvalidRequestPath)
	}
	assert.False(t, sent)

	_, err = api.Users.Get(context.Background(), &users.GetParams{UserID: "user-test-123"})
	require.NoError(t, err)
	assert.True(t, sent)
}
