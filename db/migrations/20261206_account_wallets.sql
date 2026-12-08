-- Wallets proven by signing a one-time challenge for an authenticated account.
CREATE TABLE IF NOT EXISTS account_wallets (
    account_id UUID NOT NULL,
    role user_role NOT NULL,
    wallet_address TEXT NOT NULL UNIQUE,
    linked_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (account_id, role)
);
