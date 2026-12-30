package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type stubDeletedChecker struct {
	deleted bool
	err     error
	called  bool
}

func (s *stubDeletedChecker) IsDeleted(context.Context, uuid.UUID) (bool, error) {
	s.called = true
	return s.deleted, s.err
}

func TestRejectDeletedAccount(t *testing.T) {
	id := uuid.NewString()
	tests := []struct {
		name       string
		userID     string // 空なら匿名
		checker    stubDeletedChecker
		wantStatus int
		wantCalled bool
	}{
		{name: "匿名は確かめずに通す", checker: stubDeletedChecker{deleted: true}, wantStatus: http.StatusOK},
		{name: "UUID でない ID は確かめずに通す", userID: "not-uuid", checker: stubDeletedChecker{deleted: true}, wantStatus: http.StatusOK},
		{name: "有効なアカウント", userID: id, wantStatus: http.StatusOK, wantCalled: true},
		{name: "削除済み", userID: id, checker: stubDeletedChecker{deleted: true}, wantStatus: http.StatusUnauthorized, wantCalled: true},
		{name: "確認に失敗", userID: id, checker: stubDeletedChecker{err: errors.New("db")}, wantStatus: http.StatusInternalServerError, wantCalled: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := gin.New()
			r.Use(func(c *gin.Context) {
				if tt.userID != "" {
					c.Set(authUserContextKey, AuthUser{ID: tt.userID})
				}
			}, RejectDeletedAccount(&tt.checker))
			r.GET("/", func(c *gin.Context) { c.Status(http.StatusOK) })

			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
			if w.Code != tt.wantStatus || tt.checker.called != tt.wantCalled {
				t.Errorf("status = %d, called = %v, want %d, %v", w.Code, tt.checker.called, tt.wantStatus, tt.wantCalled)
			}
		})
	}
}
