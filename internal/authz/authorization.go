package authz

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/thec1oud/billing/internal/auth"
	"github.com/thec1oud/billing/internal/infra/api/response"
	"github.com/thec1oud/billing/internal/infra/logger"
	"github.com/thec1oud/billing/internal/shared/sqlcgen"
)

type Role string

const (
	RoleOwner   Role = "owner"
	RoleAdmin   Role = "admin"
	RoleBilling Role = "billing"
	RoleViewer  Role = "viewer"
)

type Permission uint8

const (
	Read Permission = iota
	Write
	Manage
)

var (
	ErrNotFound  = errors.New("account resource not found")
	ErrNotMember = errors.New("principal is not a member of the account")
)

type Store interface {
	MembershipRole(ctx context.Context, subject string, accountID int64) (Role, error)
	InvoiceAccountID(ctx context.Context, invoiceID int64) (int64, error)
	SubscriptionAccountID(ctx context.Context, subscriptionID int64) (int64, error)
}

type Authorizer struct {
	store Store
	log   *slog.Logger
}

func New(pool *pgxpool.Pool) *Authorizer {
	if pool == nil {
		return NewWithStore(nil)
	}
	return NewWithStore(postgresStore{queries: sqlcgen.New(pool)})
}

func NewWithStore(store Store) *Authorizer {
	return &Authorizer{
		store: store,
		log:   logger.ForComponent("authorization"),
	}
}

func (a *Authorizer) AccountPath(next http.HandlerFunc, pathParam string, permission Permission) http.Handler {
	return a.protect(next, permission, func(r *http.Request) (int64, error) {
		return positiveID(r.PathValue(pathParam))
	})
}

func (a *Authorizer) InvoicePath(next http.HandlerFunc, pathParam string, permission Permission) http.Handler {
	return a.protect(next, permission, func(r *http.Request) (int64, error) {
		id, err := positiveID(r.PathValue(pathParam))
		if err != nil {
			return 0, err
		}
		accountID, err := a.store.InvoiceAccountID(r.Context(), id)
		if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, ErrNotFound) {
			return 0, ErrNotFound
		}
		if err != nil {
			return 0, err
		}
		return accountID, nil
	})
}

func (a *Authorizer) SubscriptionPath(
	next http.HandlerFunc,
	pathParam string,
	permission Permission,
) http.Handler {
	return a.protect(next, permission, func(r *http.Request) (int64, error) {
		id, err := positiveID(r.PathValue(pathParam))
		if err != nil {
			return 0, err
		}
		accountID, err := a.store.SubscriptionAccountID(r.Context(), id)
		if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, ErrNotFound) {
			return 0, ErrNotFound
		}
		if err != nil {
			return 0, err
		}
		return accountID, nil
	})
}

func (a *Authorizer) AccountBody(next http.HandlerFunc, permission Permission) http.Handler {
	return a.protect(next, permission, func(r *http.Request) (int64, error) {
		var input struct {
			AccountID int64 `json:"account_id"`
		}
		if err := readJSONBody(r, &input); err != nil {
			return 0, err
		}
		return positiveID(strconv.FormatInt(input.AccountID, 10))
	})
}

func (a *Authorizer) InvoiceBody(next http.HandlerFunc, permission Permission) http.Handler {
	return a.protect(next, permission, func(r *http.Request) (int64, error) {
		var input struct {
			InvoiceID int64 `json:"invoice_id"`
		}
		if err := readJSONBody(r, &input); err != nil {
			return 0, err
		}
		invoiceID, err := positiveID(strconv.FormatInt(input.InvoiceID, 10))
		if err != nil {
			return 0, err
		}
		accountID, err := a.store.InvoiceAccountID(r.Context(), invoiceID)
		if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, ErrNotFound) {
			return 0, ErrNotFound
		}
		if err != nil {
			return 0, err
		}
		return accountID, nil
	})
}

func (a *Authorizer) protect(
	next http.Handler,
	permission Permission,
	resolveAccountID func(*http.Request) (int64, error),
) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		principal, ok := auth.PrincipalFromContext(r.Context())
		if !ok || principal.Subject == "" {
			response.Write(w, http.StatusUnauthorized, &response.ErrorResponse{
				Code:    "UNAUTHENTICATED",
				Message: "A valid bearer access token is required",
			})
			return
		}

		if a.store == nil {
			response.Write(w, http.StatusServiceUnavailable, &response.ErrorResponse{
				Code:    "AUTHORIZATION_UNAVAILABLE",
				Message: "Account authorization is unavailable",
			})
			return
		}

		accountID, err := resolveAccountID(r)
		if err != nil {
			switch {
			case errors.Is(err, errInvalidRequest):
				response.Write(w, http.StatusBadRequest, &response.ErrorResponse{
					Code:    "INVALID_REQUEST",
					Message: err.Error(),
				})
			case errors.Is(err, ErrNotFound):
				writeNotFound(w)
			default:
				response.WriteError(w, a.log, "resolve account for authorization failed", err)
			}
			return
		}

		role, err := a.store.MembershipRole(r.Context(), principal.Subject, accountID)
		if errors.Is(err, ErrNotMember) || errors.Is(err, pgx.ErrNoRows) {
			writeNotFound(w)
			return
		}
		if err != nil {
			response.WriteError(w, a.log, "check account membership failed", err)
			return
		}
		if !roleAllows(role, permission) {
			response.Write(w, http.StatusForbidden, &response.ErrorResponse{
				Code:    "FORBIDDEN",
				Message: "Your account role does not permit this operation",
			})
			return
		}

		next.ServeHTTP(w, r)
	})
}

func roleAllows(role Role, permission Permission) bool {
	switch permission {
	case Read:
		return role == RoleOwner || role == RoleAdmin || role == RoleBilling || role == RoleViewer
	case Write:
		return role == RoleOwner || role == RoleAdmin || role == RoleBilling
	case Manage:
		return role == RoleOwner || role == RoleAdmin
	default:
		return false
	}
}

var errInvalidRequest = errors.New("invalid request")

func positiveID(value string) (int64, error) {
	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("%w: resource ID must be a positive integer", errInvalidRequest)
	}
	return id, nil
}

func readJSONBody(r *http.Request, target any) error {
	const maxBodyBytes = 1 << 20
	originalBody := r.Body
	body, err := io.ReadAll(io.LimitReader(originalBody, maxBodyBytes+1))
	_ = originalBody.Close()
	if err != nil {
		return fmt.Errorf("%w: failed to read request body", errInvalidRequest)
	}
	if len(body) > maxBodyBytes {
		return fmt.Errorf("%w: request body exceeds 1 MB", errInvalidRequest)
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	if err := json.Unmarshal(body, target); err != nil {
		return fmt.Errorf("%w: invalid JSON request body", errInvalidRequest)
	}
	return nil
}

func writeNotFound(w http.ResponseWriter) {
	response.Write(w, http.StatusNotFound, &response.ErrorResponse{
		Code:    "NOT_FOUND",
		Message: "Resource not found",
	})
}

type postgresStore struct {
	queries *sqlcgen.Queries
}

func (s postgresStore) MembershipRole(ctx context.Context, subject string, accountID int64) (Role, error) {
	role, err := s.queries.GetAccountMembershipRole(ctx, sqlcgen.GetAccountMembershipRoleParams{
		AccountID: accountID,
		Subject:   subject,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotMember
	}
	if err != nil {
		return "", fmt.Errorf("read account membership: %w", err)
	}
	return Role(role), nil
}

func (s postgresStore) InvoiceAccountID(ctx context.Context, invoiceID int64) (int64, error) {
	accountID, err := s.queries.GetInvoiceAccountID(ctx, invoiceID)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("read invoice account: %w", err)
	}
	return accountID, nil
}

func (s postgresStore) SubscriptionAccountID(ctx context.Context, subscriptionID int64) (int64, error) {
	accountID, err := s.queries.GetSubscriptionAccountID(ctx, subscriptionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("read subscription account: %w", err)
	}
	return accountID, nil
}
