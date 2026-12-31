package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/GokujyouKaisennDonnburi/NatuEve_API/internal/middleware"
	"github.com/GokujyouKaisennDonnburi/NatuEve_API/internal/model"
	"github.com/GokujyouKaisennDonnburi/NatuEve_API/internal/repository"
	"github.com/GokujyouKaisennDonnburi/NatuEve_API/internal/service"
)

type stubPushSubscriptionRepository struct {
	upserts int
	deletes int
	err     error
}

func (r *stubPushSubscriptionRepository) Upsert(context.Context, model.PushSubscription) error {
	r.upserts++
	return r.err
}

func (r *stubPushSubscriptionRepository) DeleteByProfileAndEndpoint(context.Context, uuid.UUID, string) error {
	r.deletes++
	return r.err
}

func (r *stubPushSubscriptionRepository) DeleteByEndpoint(context.Context, string) error {
	r.deletes++
	return r.err
}

// stubPushProfileRepo は GetByID・Upsert・Update だけを実装するスタブ。err は Upsert と Update が返す。
// 他のメソッドは埋め込んだ nil インターフェースを経由するため、呼ばれると panic する。
type stubPushProfileRepo struct {
	repository.ProfileRepository
	err error
}

func (r *stubPushProfileRepo) GetByID(context.Context, string) (*model.Profile, error) {
	return &model.Profile{}, nil
}

func (r *stubPushProfileRepo) Upsert(context.Context, *model.Profile) error {
	return r.err
}

func (r *stubPushProfileRepo) Update(context.Context, *model.Profile) error {
	return r.err
}

const testPushSubscribeBody = `{
	"endpoint": "https://fcm.googleapis.com/fcm/send/abc",
	"keys": {
		"p256dh": "BNcRdreALRFXTkOOUHK1EtK2wtaz5Ry4YfYCA_0QTpQtUbVlUls0VJXg7A8u-Ts1XbjhazAkj7I99e8QcYP7DkM",
		"auth": "tBHItJI5svbpez7KI4CCXg"
	},
	"expirationTime": null
}`

func TestPushSubscriptionHandler(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const (
		subscribePath   = "/api/v1/push/subscriptions"
		unsubscribePath = "/api/v1/push/subscriptions/unsubscribe"
		unsubscribeBody = `{"endpoint":"https://fcm.googleapis.com/fcm/send/abc"}`
	)
	tests := []struct {
		name        string
		path        string
		body        string
		loggedIn    bool
		userID      string
		disabled    bool
		repoErr     error
		profileErr  error
		wantStatus  int
		wantCode    string
		wantUpserts int
		wantDeletes int
	}{
		{name: "登録", path: subscribePath, body: testPushSubscribeBody, loggedIn: true, wantStatus: 201, wantUpserts: 1},
		{name: "登録: 未認証", path: subscribePath, body: testPushSubscribeBody, wantStatus: 401, wantCode: "unauthorized"},
		{name: "登録: ユーザーIDが UUID でない", path: subscribePath, body: testPushSubscribeBody, loggedIn: true, userID: "not-a-uuid", wantStatus: 401, wantCode: "unauthorized"},
		{name: "登録: VAPID 未設定", path: subscribePath, body: testPushSubscribeBody, loggedIn: true, disabled: true, wantStatus: 503, wantCode: "push_unavailable"},
		{name: "登録: keys なし", path: subscribePath, body: `{"endpoint":"https://fcm.googleapis.com/fcm/send/abc"}`, loggedIn: true, wantStatus: 400, wantCode: "invalid_request"},
		{name: "登録: endpoint なし", path: subscribePath, body: `{"keys":{"p256dh":"a","auth":"b"}}`, loggedIn: true, wantStatus: 400, wantCode: "invalid_request"},
		{name: "登録: 許可リスト外", path: subscribePath, body: strings.Replace(testPushSubscribeBody, "fcm.googleapis.com", "example.com", 1), loggedIn: true, wantStatus: 400, wantCode: "invalid_request"},
		{name: "登録: 境目なしのワイルドカード", path: subscribePath, body: strings.Replace(testPushSubscribeBody, "fcm.googleapis.com", "xnotify.windows.com", 1), loggedIn: true, wantStatus: 400, wantCode: "invalid_request"},
		{name: "登録: http", path: subscribePath, body: strings.Replace(testPushSubscribeBody, "https://", "http://", 1), loggedIn: true, wantStatus: 400, wantCode: "invalid_request"},
		{name: "登録: expirationTime の型不正", path: subscribePath, body: strings.Replace(testPushSubscribeBody, "null", `"x"`, 1), loggedIn: true, wantStatus: 400, wantCode: "invalid_request"},
		{name: "登録: JSON 不正", path: subscribePath, body: `{"endpoint":`, loggedIn: true, wantStatus: 400, wantCode: "invalid_request"},
		{name: "登録: プロフィール作成失敗", path: subscribePath, body: testPushSubscribeBody, loggedIn: true, profileErr: errors.New("private database error"), wantStatus: 500, wantCode: "internal_error"},
		{name: "登録: アカウントが削除済み", path: subscribePath, body: testPushSubscribeBody, loggedIn: true, profileErr: repository.ErrProfileDeleted, wantStatus: 401, wantCode: "unauthorized"},
		{name: "登録: DB 失敗", path: subscribePath, body: testPushSubscribeBody, loggedIn: true, repoErr: errors.New("private database error"), wantStatus: 500, wantCode: "internal_error", wantUpserts: 1},
		{name: "解除", path: unsubscribePath, body: unsubscribeBody, loggedIn: true, wantStatus: 204, wantDeletes: 1},
		{name: "解除: 許可リスト外でも 204", path: unsubscribePath, body: `{"endpoint":"https://example.com/push"}`, loggedIn: true, wantStatus: 204, wantDeletes: 1},
		{name: "解除: 未認証", path: unsubscribePath, body: unsubscribeBody, wantStatus: 401, wantCode: "unauthorized"},
		{name: "解除: ユーザーIDが UUID でない", path: unsubscribePath, body: unsubscribeBody, loggedIn: true, userID: "not-a-uuid", wantStatus: 401, wantCode: "unauthorized"},
		{name: "解除: VAPID 未設定", path: unsubscribePath, body: unsubscribeBody, loggedIn: true, disabled: true, wantStatus: 503, wantCode: "push_unavailable"},
		{name: "解除: endpoint なし", path: unsubscribePath, body: `{}`, loggedIn: true, wantStatus: 400, wantCode: "invalid_request"},
		{name: "解除: DB 失敗", path: unsubscribePath, body: unsubscribeBody, loggedIn: true, repoErr: errors.New("private database error"), wantStatus: 500, wantCode: "internal_error", wantDeletes: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &stubPushSubscriptionRepository{err: tt.repoErr}
			h := NewPushSubscriptionHandler(
				service.NewPushSubscriptionService(repo, !tt.disabled),
				service.NewProfileService(&stubPushProfileRepo{err: tt.profileErr}),
			)
			r := gin.New()
			if tt.loggedIn {
				userID := tt.userID
				if userID == "" {
					userID = "a1b2c3d4-e5f6-7890-abcd-ef1234567890"
				}
				r.Use(func(c *gin.Context) {
					c.Set("authUser", middleware.AuthUser{ID: userID})
					c.Next()
				})
			}
			r.POST(subscribePath, h.Subscribe)
			r.POST(unsubscribePath, h.Unsubscribe)

			req := httptest.NewRequest(http.MethodPost, tt.path, strings.NewReader(tt.body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)

			if w.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d, body=%s", w.Code, tt.wantStatus, w.Body.String())
			}
			if repo.upserts != tt.wantUpserts || repo.deletes != tt.wantDeletes {
				t.Fatalf("upserts = %d, deletes = %d, want %d, %d", repo.upserts, repo.deletes, tt.wantUpserts, tt.wantDeletes)
			}
			if tt.wantCode == "" {
				if w.Body.Len() != 0 {
					t.Fatalf("成功時の本文 = %q, want 空", w.Body.String())
				}
				return
			}
			var resp model.ErrorResponse
			if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			if resp.Error.Code != tt.wantCode || resp.Error.Message == "" {
				t.Fatalf("error = %+v, want code %s", resp.Error, tt.wantCode)
			}
			if strings.Contains(w.Body.String(), "private database") {
				t.Fatal("内部エラーの詳細が公開された")
			}
		})
	}
}
