CREATE TABLE IF NOT EXISTS parties (
    address VARCHAR(56) PRIMARY KEY,
    role VARCHAR(16),
    verified BOOLEAN NOT NULL DEFAULT FALSE,
    revoked BOOLEAN NOT NULL DEFAULT FALSE,
    registered_at BIGINT,
    verified_at BIGINT,
    revoked_at BIGINT,
    reinstated_at BIGINT,
    profile_updated_at BIGINT,
    updated_at BIGINT NOT NULL
);

INSERT INTO parties (address, role, verified, revoked, registered_at, updated_at)
SELECT DISTINCT ON (data ->> 'address')
    data ->> 'address' AS address,
    CASE WHEN event_type = 'issuer_registered' THEN 'issuer' ELSE 'buyer' END AS role,
    FALSE AS verified,
    FALSE AS revoked,
    ledger_closed_at AS registered_at,
    ledger_closed_at AS updated_at
FROM events_log
WHERE event_type IN ('issuer_registered', 'buyer_registered')
  AND LENGTH(COALESCE(data ->> 'address', '')) BETWEEN 1 AND 56
ORDER BY data ->> 'address', ledger DESC, id DESC
ON CONFLICT (address) DO NOTHING;
