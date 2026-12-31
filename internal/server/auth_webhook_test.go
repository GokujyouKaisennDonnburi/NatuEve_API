package server

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/MicahParks/jwkset"
	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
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

// TestAuthenticatedRoutesCheckDeletedAccount は、認証付きのルートがアカウントの状態を確かめることを検証する（ADR-0061）。
// DB に接続できないため、確かめるルートは専用のメッセージの 500 で止まる。
func TestAuthenticatedRoutesCheckDeletedAccount(t *testing.T) {
	const kid = "test-supabase-key"
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("RSA 鍵生成に失敗: %v", err)
	}
	jwk, err := jwkset.NewJWKFromKey(key, jwkset.JWKOptions{
		Metadata: jwkset.JWKMetadataOptions{KID: kid, ALG: jwkset.AlgRS256, USE: jwkset.UseSig},
	})
	if err != nil {
		t.Fatalf("JWK 生成に失敗: %v", err)
	}
	storage := jwkset.NewMemoryStorage()
	if err := storage.KeyWrite(context.Background(), jwk); err != nil {
		t.Fatalf("JWK 登録に失敗: %v", err)
	}
	jwksJSON, err := storage.JSONPublic(context.Background())
	if err != nil {
		t.Fatalf("JWKS JSON 生成に失敗: %v", err)
	}
	jwksServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(jwksJSON)
	}))
	t.Cleanup(jwksServer.Close)

	token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
		"sub": uuid.NewString(),
		"aud": "authenticated",
		"exp": time.Now().Add(time.Hour).Unix(),
	})
	token.Header["kid"] = kid
	signed, err := token.SignedString(key)
	if err != nil {
		t.Fatalf("トークン署名に失敗: %v", err)
	}

	cfg := testConfig()
	cfg.SupabaseJWKSURL = jwksServer.URL
	cfg.SupabaseJWTAudience = "authenticated"
	r, _, err := NewRouter(context.Background(), cfg, newFailingDB(t))
	if err != nil {
		t.Fatalf("NewRouter() returned error: %v", err)
	}

	tests := []struct {
		name, method, path string
	}{
		{name: "認証必須のルート", method: http.MethodGet, path: "/api/v1/me"},
		{name: "認証任意のルート", method: http.MethodPost, path: "/api/v1/events/" + uuid.NewString() + "/join"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, tt.path, strings.NewReader("{}"))
			req.Header.Set("Authorization", "Bearer "+signed)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), "アカウントの状態の確認に失敗しました") {
				t.Errorf("status = %d, body = %s, want アカウントの状態の確認で止まる", w.Code, w.Body.String())
			}
		})
	}
}
