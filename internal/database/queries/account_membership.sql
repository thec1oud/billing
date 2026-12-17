-- name: CreateAccountMembership :exec
INSERT INTO account_memberships (account_id, subject, role)
VALUES ($1, $2, $3);

-- name: GetAccountMembershipRole :one
SELECT role
FROM account_memberships
WHERE account_id = $1 AND subject = $2;

-- name: GetInvoiceAccountID :one
SELECT account_id
FROM invoices
WHERE invoice_id = $1;

-- name: GetSubscriptionAccountID :one
SELECT account_id
FROM subscriptions
WHERE subscription_id = $1;
