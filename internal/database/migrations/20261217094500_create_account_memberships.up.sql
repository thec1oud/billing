CREATE TABLE account_memberships (
    account_id BIGINT NOT NULL REFERENCES accounts(account_id) ON DELETE CASCADE,
    subject TEXT NOT NULL CHECK (length(btrim(subject)) > 0),
    role TEXT NOT NULL CHECK (role IN ('owner', 'admin', 'billing', 'viewer')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (account_id, subject)
);

CREATE INDEX account_memberships_subject_account_idx
    ON account_memberships (subject, account_id);
