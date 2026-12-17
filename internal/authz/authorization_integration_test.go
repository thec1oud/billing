package authz_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	accountrepository "github.com/thec1oud/billing/internal/account/repository"
	accountservice "github.com/thec1oud/billing/internal/account/service"
	"github.com/thec1oud/billing/internal/auth"
	"github.com/thec1oud/billing/internal/config"
	"github.com/thec1oud/billing/internal/infra/api"
	"github.com/thec1oud/billing/internal/shared/testutil"
)

type authorizationAuthenticator struct{}

func (authorizationAuthenticator) Authenticate(token string) (auth.Principal, error) {
	switch token {
	case "owner":
		return auth.Principal{Subject: "owner-sub"}, nil
	case "viewer":
		return auth.Principal{Subject: "viewer-sub"}, nil
	case "outsider":
		return auth.Principal{Subject: "outsider-sub"}, nil
	default:
		return auth.Principal{}, errors.New("invalid token")
	}
}

func TestAPIEnforcesDatabaseAccountMembershipAndRoles(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	pool := testutil.NewPostgresContainer(t)
	var accountID int64
	err := pool.QueryRow(ctx, `
		INSERT INTO accounts (account_status_code, currency, timezone, locale, net_terms)
		VALUES ('ACTIVE', 'ETB', 'UTC', 'en-US', 0)
		RETURNING account_id
	`).Scan(&accountID)
	if err != nil {
		t.Fatalf("create test account: %v", err)
	}

	accountRepo := accountrepository.New(pool)
	if err := accountRepo.CreateMembership(ctx, pool, accountID, "owner-sub", "owner"); err != nil {
		t.Fatalf("create owner membership: %v", err)
	}
	if err := accountRepo.CreateMembership(ctx, pool, accountID, "viewer-sub", "viewer"); err != nil {
		t.Fatalf("create viewer membership: %v", err)
	}

	handler := api.NewServer(&config.Config{AppPort: "0"}, api.Deps{
		Authenticator:  authorizationAuthenticator{},
		Pool:           pool,
		AccountService: accountservice.New(accountRepo),
	}).Handler()

	tests := []struct {
		name       string
		token      string
		method     string
		path       string
		body       string
		wantStatus int
	}{
		{name: "owner can read account", token: "owner", method: http.MethodGet, wantStatus: http.StatusOK},
		{name: "viewer can read account", token: "viewer", method: http.MethodGet, wantStatus: http.StatusOK},
		{name: "unassigned subject is hidden", token: "outsider", method: http.MethodGet, wantStatus: http.StatusNotFound},
		{name: "viewer cannot manage account", token: "viewer", method: http.MethodPost, path: "/suspend", body: `{"reason":"test"}`, wantStatus: http.StatusForbidden},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path := fmt.Sprintf("/api/v1/accounts/%d%s", accountID, test.path)
			request := httptest.NewRequest(test.method, path, strings.NewReader(test.body))
			request.Header.Set("Authorization", "Bearer "+test.token)
			response := httptest.NewRecorder()

			handler.ServeHTTP(response, request)

			if response.Code != test.wantStatus {
				t.Fatalf("status = %d, want %d; body=%s", response.Code, test.wantStatus, response.Body.String())
			}
		})
	}
}
