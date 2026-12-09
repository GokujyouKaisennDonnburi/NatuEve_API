package repository

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/google/uuid"

	"github.com/GokujyouKaisennDonnburi/NatuEve_API/internal/model"
)

// PushSubscriptionRepository は Web Push の購読情報を保存する（ADR-0059）。
type PushSubscriptionRepository interface {
	// Upsert は購読を保存する。同じ endpoint の行があれば、profile_id を含めて上書きする。
	Upsert(ctx context.Context, sub model.PushSubscription) error
	// DeleteByProfileAndEndpoint は profileID の行のうち endpoint が一致する行を削除する。
	// 該当する行がなくてもエラーにしない。
	DeleteByProfileAndEndpoint(ctx context.Context, profileID uuid.UUID, endpoint string) error
	// DeleteByEndpoint は endpoint が一致する購読行を削除する。該当する行がなくてもエラーにしない。
	// Push Service が 404 / 410 を返した購読と、expirationTime を過ぎた購読の削除で使う（ADR-0059）。
	DeleteByEndpoint(ctx context.Context, endpoint string) error
}

type pushSubscriptionPostgres struct {
	db *sql.DB
}

// NewPushSubscriptionRepository は DB を使う PushSubscriptionRepository を生成する。
func NewPushSubscriptionRepository(db *sql.DB) PushSubscriptionRepository {
	return &pushSubscriptionPostgres{db: db}
}

func (r *pushSubscriptionPostgres) Upsert(ctx context.Context, sub model.PushSubscription) error {
	const query = `
		INSERT INTO push_subscriptions (profile_id, endpoint, p256dh, auth, expiration_time)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (endpoint) DO UPDATE SET
			profile_id      = EXCLUDED.profile_id,
			p256dh          = EXCLUDED.p256dh,
			auth            = EXCLUDED.auth,
			expiration_time = EXCLUDED.expiration_time,
			updated_at      = now()`
	if _, err := r.db.ExecContext(ctx, query,
		sub.ProfileID.String(), sub.Endpoint, sub.P256dh, sub.Auth, sub.ExpirationTime,
	); err != nil {
		return fmt.Errorf("upsert push subscription: %w", err)
	}
	return nil
}

func (r *pushSubscriptionPostgres) DeleteByProfileAndEndpoint(ctx context.Context, profileID uuid.UUID, endpoint string) error {
	const query = `DELETE FROM push_subscriptions WHERE profile_id = $1 AND endpoint = $2`
	if _, err := r.db.ExecContext(ctx, query, profileID.String(), endpoint); err != nil {
		return fmt.Errorf("delete push subscription: %w", err)
	}
	return nil
}

func (r *pushSubscriptionPostgres) DeleteByEndpoint(ctx context.Context, endpoint string) error {
	const query = `DELETE FROM push_subscriptions WHERE endpoint = $1`
	if _, err := r.db.ExecContext(ctx, query, endpoint); err != nil {
		return fmt.Errorf("delete push subscription: %w", err)
	}
	return nil
}
