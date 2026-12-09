package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/GokujyouKaisennDonnburi/NatuEve_API/internal/model"
)

type stubPushSubscriptionRepository struct {
	upserted []model.PushSubscription
	deleted  []deletedPushSubscription
	// deletedByEndpoint は DeleteByEndpoint に渡した endpoint の記録。
	deletedByEndpoint []string
	err               error
}

func (r *stubPushSubscriptionRepository) Upsert(_ context.Context, sub model.PushSubscription) error {
	r.upserted = append(r.upserted, sub)
	return r.err
}

type deletedPushSubscription struct {
	profileID uuid.UUID
	endpoint  string
}

func (r *stubPushSubscriptionRepository) DeleteByProfileAndEndpoint(_ context.Context, profileID uuid.UUID, endpoint string) error {
	r.deleted = append(r.deleted, deletedPushSubscription{profileID, endpoint})
	return r.err
}

func (r *stubPushSubscriptionRepository) DeleteByEndpoint(_ context.Context, endpoint string) error {
	r.deletedByEndpoint = append(r.deletedByEndpoint, endpoint)
	return r.err
}

// テスト用の鍵。p256dh は 0x04 で始まる 65 バイト、auth は 16 バイトを base64url にしたもの。
var testPushProfileID = uuid.MustParse("a1b2c3d4-e5f6-7890-abcd-ef1234567890")

const (
	testPushP256dh = "BNcRdreALRFXTkOOUHK1EtK2wtaz5Ry4YfYCA_0QTpQtUbVlUls0VJXg7A8u-Ts1XbjhazAkj7I99e8QcYP7DkM"
	testPushAuth   = "tBHItJI5svbpez7KI4CCXg"
)

func validPushRequest(endpoint string) model.CreatePushSubscriptionRequest {
	return model.CreatePushSubscriptionRequest{
		Endpoint: endpoint,
		Keys:     model.PushSubscriptionKeys{P256dh: testPushP256dh, Auth: testPushAuth},
	}
}

func TestValidatePushEndpoint(t *testing.T) {
	tests := []struct {
		name     string
		endpoint string
		valid    bool
	}{
		{"FCM", "https://fcm.googleapis.com/fcm/send/abc:APA91b", true},
		{"Mozilla", "https://updates.push.services.mozilla.com/wpush/v2/gAAAA", true},
		{"Apple", "https://web.push.apple.com/QGuQyavXutnMbr", true},
		{"Windows のサブドメイン", "https://wns2-par02p.notify.windows.com/w/?token=BQYAAA", true},
		{"Windows の多段サブドメイン", "https://a.b.notify.windows.com/w/", true},
		{"大文字のホスト", "https://FCM.GoogleAPIs.com/fcm/send/abc", true},
		{"末尾ドットのホスト", "https://fcm.googleapis.com./fcm/send/abc", true},
		{"443 番ポートの明示", "https://fcm.googleapis.com:443/fcm/send/abc", true},
		{"http", "http://fcm.googleapis.com/fcm/send/abc", false},
		{"許可リスト外", "https://example.com/push", false},
		{"許可ホストを含む別ドメイン", "https://fcm.googleapis.com.example.com/fcm", false},
		{"許可ホストのサブドメイン", "https://evil.fcm.googleapis.com/fcm", false},
		{"ワイルドカードのドットの境目なし", "https://xnotify.windows.com/w/", false},
		{"ワイルドカードの親ドメインそのもの", "https://notify.windows.com/w/", false},
		{"ユーザー情報", "https://user@fcm.googleapis.com/fcm/send/abc", false},
		{"ユーザー情報とパスワード", "https://user:pass@fcm.googleapis.com/fcm/send/abc", false},
		{"443 以外のポート", "https://fcm.googleapis.com:8443/fcm/send/abc", false},
		{"IPv4", "https://203.0.113.1/push", false},
		{"IPv6", "https://[2001:db8::1]/push", false},
		{"ホストなし", "https:///push", false},
		{"相対 URL", "/fcm/send/abc", false},
		{"opaque", "https:fcm.googleapis.com/fcm", false},
		{"長すぎる", "https://fcm.googleapis.com/fcm/send/" + strings.Repeat("a", pushEndpointMaxLength), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validatePushEndpoint(tt.endpoint)
			if tt.valid && err != nil {
				t.Fatalf("受け付けるべき endpoint を拒否した: %v", err)
			}
			if !tt.valid {
				var ve *ValidationError
				if !errors.As(err, &ve) {
					t.Fatalf("拒否すべき endpoint を受け付けた: err=%v", err)
				}
			}
		})
	}
}

func TestPushSubscriptionServiceSubscribe(t *testing.T) {
	const endpoint = "https://fcm.googleapis.com/fcm/send/abc"
	expiration := float64(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli())
	zero := 0.0
	tooLarge := float64(pushExpirationMaxMillis)

	tests := []struct {
		name    string
		modify  func(*model.CreatePushSubscriptionRequest)
		wantErr bool
	}{
		{"有効期限なし", func(*model.CreatePushSubscriptionRequest) {}, false},
		{"有効期限あり", func(r *model.CreatePushSubscriptionRequest) { r.ExpirationTime = &expiration }, false},
		{"パディング付きの鍵", func(r *model.CreatePushSubscriptionRequest) { r.Keys.Auth += "==" }, false},
		{"p256dh が base64url でない", func(r *model.CreatePushSubscriptionRequest) { r.Keys.P256dh = "not base64!" }, true},
		{"p256dh が標準 base64", func(r *model.CreatePushSubscriptionRequest) {
			r.Keys.P256dh = strings.ReplaceAll(strings.ReplaceAll(testPushP256dh, "_", "/"), "-", "+")
		}, true},
		{"p256dh の長さ違い", func(r *model.CreatePushSubscriptionRequest) { r.Keys.P256dh = testPushAuth }, true},
		{"p256dh が非圧縮形式でない", func(r *model.CreatePushSubscriptionRequest) { r.Keys.P256dh = "A" + testPushP256dh[1:] }, true},
		{"auth の長さ違い", func(r *model.CreatePushSubscriptionRequest) { r.Keys.Auth = "AAAA" }, true},
		{"有効期限が 0", func(r *model.CreatePushSubscriptionRequest) { r.ExpirationTime = &zero }, true},
		{"有効期限が大きすぎる", func(r *model.CreatePushSubscriptionRequest) { r.ExpirationTime = &tooLarge }, true},
		{"endpoint が許可リスト外", func(r *model.CreatePushSubscriptionRequest) { r.Endpoint = "https://example.com/push" }, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &stubPushSubscriptionRepository{}
			svc := NewPushSubscriptionService(repo, true)
			req := validPushRequest(endpoint)
			tt.modify(&req)

			err := svc.Subscribe(context.Background(), testPushProfileID, req)
			if tt.wantErr {
				var ve *ValidationError
				if !errors.As(err, &ve) {
					t.Fatalf("ValidationError を期待したが err=%v", err)
				}
				if len(repo.upserted) != 0 {
					t.Fatal("不正な入力で保存した")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(repo.upserted) != 1 {
				t.Fatalf("保存回数 = %d, want 1", len(repo.upserted))
			}
			got := repo.upserted[0]
			if got.ProfileID != testPushProfileID || got.Endpoint != req.Endpoint || got.P256dh != req.Keys.P256dh || got.Auth != req.Keys.Auth {
				t.Fatalf("保存内容が違う: %+v", got)
			}
			if req.ExpirationTime == nil {
				if got.ExpirationTime != nil {
					t.Fatalf("有効期限 = %v, want nil", got.ExpirationTime)
				}
			} else if got.ExpirationTime == nil || got.ExpirationTime.UnixMilli() != int64(*req.ExpirationTime) {
				t.Fatalf("有効期限 = %v, want %v", got.ExpirationTime, *req.ExpirationTime)
			}
		})
	}
}

func TestPushSubscriptionServiceUnsubscribe(t *testing.T) {
	repo := &stubPushSubscriptionRepository{}
	svc := NewPushSubscriptionService(repo, true)
	if err := svc.Unsubscribe(context.Background(), testPushProfileID, model.DeletePushSubscriptionRequest{Endpoint: "https://example.com/push"}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(repo.deleted) != 1 || repo.deleted[0] != (deletedPushSubscription{testPushProfileID, "https://example.com/push"}) {
		t.Fatalf("削除の呼び出しが違う: %+v", repo.deleted)
	}

	err := svc.Unsubscribe(context.Background(), testPushProfileID, model.DeletePushSubscriptionRequest{Endpoint: strings.Repeat("a", pushEndpointMaxLength+1)})
	var ve *ValidationError
	if !errors.As(err, &ve) || len(repo.deleted) != 1 {
		t.Fatalf("長すぎる endpoint を拒否しなかった: err=%v deleted=%d", err, len(repo.deleted))
	}
}

func TestPushSubscriptionServiceDisabled(t *testing.T) {
	repo := &stubPushSubscriptionRepository{}
	svc := NewPushSubscriptionService(repo, false)
	if err := svc.Subscribe(context.Background(), testPushProfileID, validPushRequest("https://fcm.googleapis.com/fcm/send/abc")); !errors.Is(err, ErrPushUnavailable) {
		t.Fatalf("Subscribe err = %v, want ErrPushUnavailable", err)
	}
	if err := svc.Unsubscribe(context.Background(), testPushProfileID, model.DeletePushSubscriptionRequest{Endpoint: "https://fcm.googleapis.com/fcm/send/abc"}); !errors.Is(err, ErrPushUnavailable) {
		t.Fatalf("Unsubscribe err = %v, want ErrPushUnavailable", err)
	}
	if len(repo.upserted) != 0 || len(repo.deleted) != 0 {
		t.Fatal("無効なのに DB を操作した")
	}
}
