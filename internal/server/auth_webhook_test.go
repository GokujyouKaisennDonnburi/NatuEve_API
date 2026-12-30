package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/GokujyouKaisennDonnburi/NatuEve_API/internal/repository"
)

var testAuthWebhookSecret = strings.Repeat("s", 32)

type stubAccountDeletionRepo struct {
	err error
	got []uuid.UUID
}

func (s *stubAccountDeletionRepo) Anonymize(_ context.Context, id uuid.UUID) error {
	s.got = append(s.got, id)
	return s.err
}

func (s *stubAccountDeletionRepo) IsDeleted(context.Context, uuid.UUID) (bool, error) {
	return false, nil
}

// TestUserDeletedEndpoint は、秘密値の一致する呼び出しだけが個人情報の削除を実行することを検証する（ADR-0061）。
func TestUserDeletedEndpoint(t *testing.T) {
	id := uuid.New()
	body := `{"user_id":"` + id.String() + `"}`
	bearer := "Bearer " + testAuthWebhookSecret

	tests := []struct {
		name       string
		secret     string
		auth       string
		body       string
		repoErr    error
		wantStatus int
		wantCalls  int
	}{
		{name: "成功", secret: testAuthWebhookSecret, auth: bearer, body: body, wantStatus: http.StatusNoContent, wantCalls: 1},
		{name: "プロフィールが無い", secret: testAuthWebhookSecret, auth: bearer, body: body, repoErr: repository.ErrProfileNotFound, wantStatus: http.StatusNoContent, wantCalls: 1},
		{name: "DB エラー", secret: testAuthWebhookSecret, auth: bearer, body: body, repoErr: errors.New("db"), wantStatus: http.StatusInternalServerError, wantCalls: 1},
		{name: "ヘッダーなし", secret: testAuthWebhookSecret, body: body, wantStatus: http.StatusUnauthorized},
		{name: "秘密値が違う", secret: testAuthWebhookSecret, auth: bearer + "x", body: body, wantStatus: http.StatusUnauthorized},
		{name: "UUID でない", secret: testAuthWebhookSecret, auth: bearer, body: `{"user_id":"abc"}`, wantStatus: http.StatusBadRequest},
		{name: "user_id なし", secret: testAuthWebhookSecret, auth: bearer, body: `{}`, wantStatus: http.StatusBadRequest},
		{name: "秘密値が未設定なら登録しない", auth: "Bearer ", body: body, wantStatus: http.StatusNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := gin.New()
			cfg := testConfig()
			cfg.AuthWebhookSecret = tt.secret
			repo := &stubAccountDeletionRepo{err: tt.repoErr}
			if err := registerAuthWebhookRoutes(r, cfg, repo); err != nil {
				t.Fatalf("registerAuthWebhookRoutes() returned error: %v", err)
			}

			req := httptest.NewRequest(http.MethodPost, "/internal/auth/user-deleted", strings.NewReader(tt.body))
			if tt.auth != "" {
				req.Header.Set("Authorization", tt.auth)
			}
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)

			if w.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d（body: %s）", w.Code, tt.wantStatus, w.Body.String())
			}
			if len(repo.got) != tt.wantCalls {
				t.Fatalf("Anonymize の呼び出し = %d 回, want %d", len(repo.got), tt.wantCalls)
			}
			if tt.wantCalls > 0 && repo.got[0] != id {
				t.Errorf("Anonymize の ID = %v, want %v", repo.got[0], id)
			}
		})
	}
}

func TestNewRouterRejectsShortAuthWebhookSecret(t *testing.T) {
	cfg := testConfig()
	cfg.AuthWebhookSecret = strings.Repeat("a", 31)
	if _, _, err := NewRouter(context.Background(), cfg, newFailingDB(t)); err == nil {
		t.Error("NewRouter() error = nil, want 31 バイトの AUTH_WEBHOOK_SECRET を拒否するエラー")
	}
}
