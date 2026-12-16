-- +goose Up

CREATE TABLE logins (
    id          text PRIMARY KEY,
    version     bigint NOT NULL,
    data        text NOT NULL,
    refresh_at  timestamptz NULL,
    expires_at  timestamptz NULL,
    ends_at     timestamptz NULL,
    lease_until timestamptz NULL,
    ended_at    timestamptz NULL
);
COMMENT ON TABLE logins IS 'writer: sign-in (internal/oidcsession through store.Logins). One web login per row, id is the SHA-256 of the cookie. data is the identity and the tokens sealed with AES-GCM, never plain. The package purges ended rows at each login.';

-- +goose Down
DROP TABLE logins;
