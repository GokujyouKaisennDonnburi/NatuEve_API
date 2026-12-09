package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/SherClockHolmes/webpush-go"

	"github.com/GokujyouKaisennDonnburi/NatuEve_API/internal/model"
)

const testPushSubject = "mailto:test@example.com"

// pushSenderFixture は Push Service をモックした httptest サーバーと PushSender を束ねる。
type pushSenderFixture struct {
	repo     *stubPushSubscriptionRepository
	endpoint string // モックした Push Service の URL
	sender   *PushSender
}

// newPushSenderFixture は handler で応答する Push Service をモックし、PushSender を返す。
func newPushSenderFixture(t *testing.T, handler http.HandlerFunc) *pushSenderFixture {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	priv, pub, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		t.Fatalf("VAPID 鍵の生成: %v", err)
	}
	repo := &stubPushSubscriptionRepository{}
	return &pushSenderFixture{
		repo:     repo,
		endpoint: srv.URL,
		sender:   NewPushSender(repo, nil, pub, priv, testPushSubject),
	}
}

// subscription は fixture の endpoint を向いた購読を返す。
func (f *pushSenderFixture) subscription() model.PushSubscription {
	return model.PushSubscription{
		Endpoint: f.endpoint,
		P256dh:   testPushP256dh,
		Auth:     testPushAuth,
	}
}

func TestPushSenderSendSuccess(t *testing.T) {
	var got http.Header
	f := newPushSenderFixture(t, func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		w.WriteHeader(http.StatusCreated)
	})
	if err := f.sender.Send(context.Background(), f.subscription(), PushMessage{Title: "t", Body: "b", URL: "u"}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(f.repo.deletedByEndpoint) != 0 {
		t.Fatalf("成功したのに購読を削除した: %v", f.repo.deletedByEndpoint)
	}

	if want := "43200"; got.Get("TTL") != want {
		t.Errorf("TTL = %q, want %q", got.Get("TTL"), want)
	}
	if want := string(webpush.UrgencyNormal); got.Get("Urgency") != want {
		t.Errorf("Urgency = %q, want %q", got.Get("Urgency"), want)
	}
	if want := "aes128gcm"; got.Get("Content-Encoding") != want {
		t.Errorf("Content-Encoding = %q, want %q", got.Get("Content-Encoding"), want)
	}
	if want := "application/octet-stream"; got.Get("Content-Type") != want {
		t.Errorf("Content-Type = %q, want %q", got.Get("Content-Type"), want)
	}

	// VAPID JWT の sub が mailto: の二重になっていないことを確認する。
	parts := strings.SplitN(got.Get("Authorization"), " ", 3)
	if len(parts) != 3 || parts[0] != "vapid" || !strings.HasPrefix(parts[1], "t=") || !strings.HasPrefix(parts[2], "k=") {
		t.Fatalf("Authorization = %q, want vapid t=..., k=... の形", got.Get("Authorization"))
	}
	token := strings.TrimSuffix(strings.TrimPrefix(parts[1], "t="), ",")
	decoded, err := base64.RawURLEncoding.DecodeString(strings.Split(token, ".")[1])
	if err != nil {
		t.Fatalf("JWT payload のデコード: %v", err)
	}
	var claims struct {
		Sub string `json:"sub"`
		Aud string `json:"aud"`
	}
	if err := json.Unmarshal(decoded, &claims); err != nil {
		t.Fatalf("JWT payload のパース: %v", err)
	}
	if want := "mailto:test@example.com"; claims.Sub != want {
		t.Errorf("sub = %q, want %q（mailto: が二重になっていないこと）", claims.Sub, want)
	}
	if !strings.HasPrefix(claims.Aud, "http://") {
		t.Errorf("aud = %q, want endpoint の scheme://host", claims.Aud)
	}
}

func TestPushSenderSendStatuses(t *testing.T) {
	tests := []struct {
		name       string
		status     int
		wantGone   bool
		wantDelete bool
	}{
		{name: "404 は購読を削除する", status: http.StatusNotFound, wantGone: true, wantDelete: true},
		{name: "410 は購読を削除する", status: http.StatusGone, wantGone: true, wantDelete: true},
		{name: "500 はエラーで購読を残す", status: http.StatusInternalServerError, wantDelete: false},
		{name: "429 はエラーで購読を残す", status: http.StatusTooManyRequests, wantDelete: false},
		{name: "403 はエラーで購読を残す", status: http.StatusForbidden, wantDelete: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newPushSenderFixture(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
			})
			err := f.sender.Send(context.Background(), f.subscription(), PushMessage{})
			if tt.wantGone {
				if !errors.Is(err, ErrPushSubscriptionGone) {
					t.Fatalf("err = %v, want ErrPushSubscriptionGone", err)
				}
			} else {
				if err == nil || errors.Is(err, ErrPushSubscriptionGone) {
					t.Fatalf("err = %v, want 一時的な失敗のエラー", err)
				}
			}
			if tt.wantDelete && (len(f.repo.deletedByEndpoint) != 1 || f.repo.deletedByEndpoint[0] != f.endpoint) {
				t.Fatalf("削除の呼び出しが違う: %v", f.repo.deletedByEndpoint)
			}
			if !tt.wantDelete && len(f.repo.deletedByEndpoint) != 0 {
				t.Fatalf("削除してはいらないのに削除した: %v", f.repo.deletedByEndpoint)
			}
		})
	}
}

// TestPushSenderDoesNotFollowRedirect は、Push Service が 302 を返しても
// リダイレクト先へリクエストを送らないことを検証する（ADR-0059 決定 2）。
func TestPushSenderDoesNotFollowRedirect(t *testing.T) {
	redirectHits := 0
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		redirectHits++
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(target.Close)

	f := newPushSenderFixture(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", target.URL)
		w.WriteHeader(http.StatusFound)
	})
	err := f.sender.Send(context.Background(), f.subscription(), PushMessage{})
	if err == nil || errors.Is(err, ErrPushSubscriptionGone) {
		t.Fatalf("err = %v, want リダイレクトを追わないエラー", err)
	}
	if redirectHits != 0 {
		t.Fatal("リダイレクト先へリクエストを送った")
	}
	if len(f.repo.deletedByEndpoint) != 0 {
		t.Fatalf("リダイレクト応答で購読を削除した: %v", f.repo.deletedByEndpoint)
	}
}

// TestPushSenderNetworkError は、Push Service に届かないとき、エラーを返し購読を残すことを検証する。
func TestPushSenderNetworkError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	srv.Close() // 閉じたサーバーの URL は接続エラーになる。

	priv, pub, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		t.Fatalf("VAPID 鍵の生成: %v", err)
	}
	repo := &stubPushSubscriptionRepository{}
	sender := NewPushSender(repo, nil, pub, priv, testPushSubject)
	sub := model.PushSubscription{Endpoint: srv.URL, P256dh: testPushP256dh, Auth: testPushAuth}

	if err := sender.Send(context.Background(), sub, PushMessage{}); err == nil || errors.Is(err, ErrPushSubscriptionGone) {
		t.Fatalf("err = %v, want ネットワークエラー", err)
	}
	if len(repo.deletedByEndpoint) != 0 {
		t.Fatalf("ネットワークエラーで購読を削除した: %v", repo.deletedByEndpoint)
	}
}

func TestPushSenderSendExpired(t *testing.T) {
	tests := []struct {
		name       string
		expiration time.Time
		wantGone   bool
	}{
		{name: "期限切れの購読には送らず削除する", expiration: time.Now().Add(-time.Minute), wantGone: true},
		{name: "有効な購読は送る", expiration: time.Now().Add(time.Hour), wantGone: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			requests := 0
			f := newPushSenderFixture(t, func(w http.ResponseWriter, _ *http.Request) {
				requests++
				w.WriteHeader(http.StatusCreated)
			})
			sub := f.subscription()
			sub.ExpirationTime = &tt.expiration

			err := f.sender.Send(context.Background(), sub, PushMessage{})
			if tt.wantGone {
				if !errors.Is(err, ErrPushSubscriptionGone) {
					t.Fatalf("err = %v, want ErrPushSubscriptionGone", err)
				}
				if requests != 0 {
					t.Fatal("期限切れの購読に送信した")
				}
				if len(f.repo.deletedByEndpoint) != 1 || f.repo.deletedByEndpoint[0] != sub.Endpoint {
					t.Fatalf("削除の呼び出しが違う: %v", f.repo.deletedByEndpoint)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if requests != 1 {
				t.Fatalf("リクエスト数 = %d, want 1", requests)
			}
		})
	}
}
