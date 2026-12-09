-- name: GetSubscription :one
SELECT id, user_id, plan, status, started_at, expires_at, auto_renew, created_at, updated_at
FROM subscriptions
WHERE user_id = $1;

-- name: UpsertSubscription :one
INSERT INTO subscriptions (id, user_id, plan, status, started_at, expires_at, auto_renew)
VALUES (sqlc.arg(id), sqlc.arg(user_id), sqlc.arg(plan), sqlc.arg(status),
        sqlc.arg(started_at), sqlc.arg(expires_at), sqlc.arg(auto_renew))
ON CONFLICT (user_id) DO UPDATE SET
    plan       = EXCLUDED.plan,
    status     = EXCLUDED.status,
    started_at = EXCLUDED.started_at,
    expires_at = EXCLUDED.expires_at,
    auto_renew = EXCLUDED.auto_renew,
    updated_at = now()
RETURNING id, user_id, plan, status, started_at, expires_at, auto_renew, created_at, updated_at;

-- name: CancelSubscription :execrows
UPDATE subscriptions SET status = 'canceled', auto_renew = FALSE, updated_at = now()
WHERE user_id = $1 AND status = 'active';

-- name: ExpireSubscriptions :execrows
UPDATE subscriptions SET status = 'expired', updated_at = now()
WHERE status = 'active' AND expires_at IS NOT NULL AND expires_at < $1;

-- name: ListPremiumFeatures :many
SELECT key, name, description, enabled, price, updated_at
FROM premium_features
ORDER BY key;

-- name: GetPremiumFeature :one
SELECT key, name, description, enabled, price, updated_at
FROM premium_features
WHERE key = $1;

-- name: UpdatePremiumFeature :exec
UPDATE premium_features SET enabled = $2, price = $3, updated_at = now()
WHERE key = $1;

-- name: InsertPaymentIntent :one
INSERT INTO payment_intents (user_id, provider, amount, currency, status, external_id, payload)
VALUES ($1, $2, $3, $4, $5, $6, sqlc.arg(payload)::jsonb)
RETURNING id, user_id, provider, amount, currency, status, external_id, created_at, paid_at;

-- name: GetPaymentIntentByExternal :one
SELECT id, user_id, provider, amount, currency, status, external_id, created_at, paid_at
FROM payment_intents
WHERE external_id = $1;

-- name: MarkPaymentIntentPaid :execrows
UPDATE payment_intents SET status = 'paid', paid_at = $2
WHERE external_id = $1 AND status <> 'paid';

-- name: InsertRefund :exec
INSERT INTO refunds (payment_intent_id, amount, reason)
VALUES ($1, $2, $3);
