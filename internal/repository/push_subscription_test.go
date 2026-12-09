package repository

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/GokujyouKaisennDonnburi/NatuEve_API/internal/model"
)

// cleanupTestPushSubscription は、テスト後に endpoint の購読行を消すよう登録する。
func cleanupTestPushSubscription(t *testing.T, db *sql.DB, endpoint string) {
	t.Helper()

	t.Cleanup(func() {
		if _, err := db.ExecContext(context.Background(), `DELETE FROM push_subscriptions WHERE endpoint = $1`, endpoint); err != nil {
			t.Errorf("delete test push subscription: %v", err)
		}
	})
}

type pushSubscriptionRow struct {
	profileID      uuid.UUID
	p256dh, auth   string
	expirationTime sql.NullTime
	createdAt      time.Time
	updatedAt      time.Time
}

// selectPushSubscriptions は endpoint の購読行をすべて返す。
func selectPushSubscriptions(t *testing.T, db *sql.DB, endpoint string) []pushSubscriptionRow {
	t.Helper()

	rows, err := db.QueryContext(context.Background(), `
		SELECT profile_id, p256dh, auth, expiration_time, created_at, updated_at
		FROM push_subscriptions WHERE endpoint = $1`, endpoint)
	if err != nil {
		t.Fatalf("select push subscriptions: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var out []pushSubscriptionRow
	for rows.Next() {
		var r pushSubscriptionRow
		if err := rows.Scan(&r.profileID, &r.p256dh, &r.auth, &r.expirationTime, &r.createdAt, &r.updatedAt); err != nil {
			t.Fatalf("scan push subscription: %v", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
	return out
}

func TestPushSubscriptionUpsert(t *testing.T) {
	db := requireTestDB(t)
	repo := NewPushSubscriptionRepository(db)
	ctx := context.Background()
	first := insertTestProfile(t, db)
	second := insertTestProfile(t, db)
	endpoint := "https://fcm.googleapis.com/fcm/send/" + uuid.NewString()
	cleanupTestPushSubscription(t, db, endpoint)

	expiration := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := repo.Upsert(ctx, model.PushSubscription{
		ProfileID: first, Endpoint: endpoint, P256dh: "p1", Auth: "a1", ExpirationTime: &expiration,
	}); err != nil {
		t.Fatalf("first upsert: %v", err)
	}
	got := selectPushSubscriptions(t, db, endpoint)
	if len(got) != 1 || got[0].profileID != first || got[0].p256dh != "p1" || got[0].auth != "a1" ||
		!got[0].expirationTime.Valid || !got[0].expirationTime.Time.Equal(expiration) {
		t.Fatalf("登録した行が違う: %+v", got)
	}
	createdAt := got[0].createdAt

	// 同じ endpoint を別のユーザーが登録すると、行は増えずに上書きされる。
	if err := repo.Upsert(ctx, model.PushSubscription{
		ProfileID: second, Endpoint: endpoint, P256dh: "p2", Auth: "a2",
	}); err != nil {
		t.Fatalf("second upsert: %v", err)
	}
	got = selectPushSubscriptions(t, db, endpoint)
	if len(got) != 1 {
		t.Fatalf("行数 = %d, want 1", len(got))
	}
	if got[0].profileID != second || got[0].p256dh != "p2" || got[0].auth != "a2" || got[0].expirationTime.Valid {
		t.Fatalf("上書きした行が違う: %+v", got[0])
	}
	if !got[0].createdAt.Equal(createdAt) || got[0].updatedAt.Before(createdAt) {
		t.Fatalf("created_at = %v（元 %v）, updated_at = %v", got[0].createdAt, createdAt, got[0].updatedAt)
	}
}

func TestPushSubscriptionDeleteByProfileAndEndpoint(t *testing.T) {
	db := requireTestDB(t)
	repo := NewPushSubscriptionRepository(db)
	ctx := context.Background()
	owner := insertTestProfile(t, db)
	other := insertTestProfile(t, db)
	endpoint := "https://fcm.googleapis.com/fcm/send/" + uuid.NewString()
	cleanupTestPushSubscription(t, db, endpoint)

	if err := repo.Upsert(ctx, model.PushSubscription{ProfileID: owner, Endpoint: endpoint, P256dh: "p", Auth: "a"}); err != nil {
		t.Fatalf("upsert: %v", err)
	}

	// 他人の endpoint を指定しても削除されない。
	if err := repo.DeleteByProfileAndEndpoint(ctx, other, endpoint); err != nil {
		t.Fatalf("delete by other: %v", err)
	}
	if got := selectPushSubscriptions(t, db, endpoint); len(got) != 1 {
		t.Fatalf("他人の指定で削除された: 行数 = %d", len(got))
	}

	// 存在しない endpoint の削除はエラーにならない。
	if err := repo.DeleteByProfileAndEndpoint(ctx, owner, endpoint+"-missing"); err != nil {
		t.Fatalf("delete missing: %v", err)
	}

	if err := repo.DeleteByProfileAndEndpoint(ctx, owner, endpoint); err != nil {
		t.Fatalf("delete by owner: %v", err)
	}
	if got := selectPushSubscriptions(t, db, endpoint); len(got) != 0 {
		t.Fatalf("本人の指定で削除されない: 行数 = %d", len(got))
	}
}

func TestPushSubscriptionCascadeOnProfileDelete(t *testing.T) {
	db := requireTestDB(t)
	repo := NewPushSubscriptionRepository(db)
	ctx := context.Background()
	profileID := insertTestProfile(t, db)
	endpoint := "https://fcm.googleapis.com/fcm/send/" + uuid.NewString()
	cleanupTestPushSubscription(t, db, endpoint)

	if err := repo.Upsert(ctx, model.PushSubscription{ProfileID: profileID, Endpoint: endpoint, P256dh: "p", Auth: "a"}); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM profiles WHERE id = $1`, profileID); err != nil {
		t.Fatalf("delete profile: %v", err)
	}
	if got := selectPushSubscriptions(t, db, endpoint); len(got) != 0 {
		t.Fatalf("プロフィール削除後も購読が残っている: 行数 = %d", len(got))
	}
}

func TestPushSubscriptionDeleteByEndpoint(t *testing.T) {
	db := requireTestDB(t)
	repo := NewPushSubscriptionRepository(db)
	ctx := context.Background()
	owner := insertTestProfile(t, db)
	endpoint := "https://fcm.googleapis.com/fcm/send/" + uuid.NewString()
	cleanupTestPushSubscription(t, db, endpoint)

	if err := repo.Upsert(ctx, model.PushSubscription{ProfileID: owner, Endpoint: endpoint, P256dh: "p", Auth: "a"}); err != nil {
		t.Fatalf("upsert: %v", err)
	}

	// 存在しない endpoint の削除はエラーにならない。
	if err := repo.DeleteByEndpoint(ctx, endpoint+"-missing"); err != nil {
		t.Fatalf("delete missing: %v", err)
	}

	if err := repo.DeleteByEndpoint(ctx, endpoint); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if got := selectPushSubscriptions(t, db, endpoint); len(got) != 0 {
		t.Fatalf("削除されない: 行数 = %d", len(got))
	}
}
