package authz_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/thec1oud/billing/internal/auth"
	"github.com/thec1oud/billing/internal/authz"
)

type memoryStore struct {
	roles                map[string]authz.Role
	invoiceAccounts      map[int64]int64
	subscriptionAccounts map[int64]int64
}

func (s memoryStore) MembershipRole(_ context.Context, subject string, accountID int64) (authz.Role, error) {
	role, ok := s.roles[subject+":"+idString(accountID)]
	if !ok {
		return "", authz.ErrNotMember
	}
	return role, nil
}

func (s memoryStore) InvoiceAccountID(_ context.Context, invoiceID int64) (int64, error) {
	accountID, ok := s.invoiceAccounts[invoiceID]
	if !ok {
		return 0, authz.ErrNotFound
	}
	return accountID, nil
}

func (s memoryStore) SubscriptionAccountID(_ context.Context, subscriptionID int64) (int64, error) {
	accountID, ok := s.subscriptionAccounts[subscriptionID]
	if !ok {
		return 0, authz.ErrNotFound
	}
	return accountID, nil
}

func TestAccountPathEnforcesMembershipAndRole(t *testing.T) {
	t.Parallel()

	store := memoryStore{roles: map[string]authz.Role{
		"owner:7":  authz.RoleOwner,
		"viewer:7": authz.RoleViewer,
	}}
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	authorizer := authz.NewWithStore(store)

	tests := []struct {
		name       string
		subject    string
		permission authz.Permission
		wantStatus int
	}{
		{name: "owner can manage", subject: "owner", permission: authz.Manage, wantStatus: http.StatusNoContent},
		{name: "viewer can read", subject: "viewer", permission: authz.Read, wantStatus: http.StatusNoContent},
		{name: "viewer cannot write", subject: "viewer", permission: authz.Write, wantStatus: http.StatusForbidden},
		{name: "unassigned user is hidden", subject: "other", permission: authz.Read, wantStatus: http.StatusNotFound},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/accounts/7", nil)
			request.SetPathValue("accountID", "7")
			request = request.WithContext(auth.WithPrincipal(request.Context(), auth.Principal{Subject: test.subject}))
			response := httptest.NewRecorder()

			authorizer.AccountPath(next, "accountID", test.permission).ServeHTTP(response, request)

			if response.Code != test.wantStatus {
				t.Fatalf("status = %d, want %d", response.Code, test.wantStatus)
			}
		})
	}
}

func TestInvoicePathAuthorizesOwningAccount(t *testing.T) {
	t.Parallel()

	authorizer := authz.NewWithStore(memoryStore{
		roles:           map[string]authz.Role{"member:42": authz.RoleBilling},
		invoiceAccounts: map[int64]int64{100: 42},
	})
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})

	for _, test := range []struct {
		name       string
		subject    string
		invoiceID  string
		wantStatus int
	}{
		{name: "member can access invoice", subject: "member", invoiceID: "100", wantStatus: http.StatusNoContent},
		{name: "other tenant is hidden", subject: "other", invoiceID: "100", wantStatus: http.StatusNotFound},
		{name: "unknown invoice is hidden", subject: "member", invoiceID: "999", wantStatus: http.StatusNotFound},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/invoices/"+test.invoiceID, nil)
			request.SetPathValue("invoiceID", test.invoiceID)
			request = request.WithContext(auth.WithPrincipal(request.Context(), auth.Principal{Subject: test.subject}))
			response := httptest.NewRecorder()

			authorizer.InvoicePath(next, "invoiceID", authz.Read).ServeHTTP(response, request)

			if response.Code != test.wantStatus {
				t.Fatalf("status = %d, want %d", response.Code, test.wantStatus)
			}
		})
	}
}

func TestAccountBodyRestoresBodyForHandler(t *testing.T) {
	t.Parallel()

	authorizer := authz.NewWithStore(memoryStore{
		roles: map[string]authz.Role{"billing-user:42": authz.RoleBilling},
	})
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read downstream body: %v", err)
			return
		}
		_, _ = w.Write(body)
	})

	request := httptest.NewRequest(http.MethodPost, "/subscriptions", strings.NewReader(`{"account_id":42,"plan_id":3}`))
	request = request.WithContext(auth.WithPrincipal(request.Context(), auth.Principal{Subject: "billing-user"}))
	response := httptest.NewRecorder()

	authorizer.AccountBody(next, authz.Write).ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
	}
	if got, want := response.Body.String(), `{"account_id":42,"plan_id":3}`; got != want {
		t.Fatalf("downstream body = %q, want %q", got, want)
	}
}

func TestAuthorizationRequiresPrincipalAndStore(t *testing.T) {
	t.Parallel()

	next := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("handler should not run")
	})
	request := httptest.NewRequest(http.MethodGet, "/accounts/7", nil)
	request.SetPathValue("accountID", "7")
	response := httptest.NewRecorder()
	authz.NewWithStore(nil).AccountPath(next, "accountID", authz.Read).ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("missing principal status = %d, want %d", response.Code, http.StatusUnauthorized)
	}

	request = request.WithContext(auth.WithPrincipal(request.Context(), auth.Principal{Subject: "user"}))
	response = httptest.NewRecorder()
	authz.NewWithStore(nil).AccountPath(next, "accountID", authz.Read).ServeHTTP(response, request)
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("missing store status = %d, want %d", response.Code, http.StatusServiceUnavailable)
	}
}

func idString(id int64) string {
	return fmt.Sprintf("%d", id)
}
