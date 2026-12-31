package middleware

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/GokujyouKaisennDonnburi/NatuEve_API/internal/model"
)

// DeletedAccountChecker は、アカウントが削除済みかを調べる。
type DeletedAccountChecker interface {
	IsDeleted(ctx context.Context, profileID uuid.UUID) (bool, error)
}

// RejectDeletedAccount は、削除済みのアカウントの JWT を 401 で拒否する gin ミドルウェアを返す（ADR-0061）。
// アカウントを削除しても、発行済みの JWT は期限が切れるまで検証に通る。
//
// RequireAuth / OptionalAuth の後ろに置く。AuthUser が無い（匿名）リクエストと、
// ID が UUID でないリクエストは確かめずに次へ進む。
func RejectDeletedAccount(checker DeletedAccountChecker) gin.HandlerFunc {
	return func(c *gin.Context) {
		user, ok := AuthFromContext(c)
		if !ok {
			c.Next()
			return
		}
		id, err := uuid.Parse(user.ID)
		if err != nil {
			c.Next()
			return
		}

		deleted, err := checker.IsDeleted(c.Request.Context(), id)
		if err != nil {
			slog.Error("アカウントの状態の確認に失敗しました", slog.Any("error", err))
			c.AbortWithStatusJSON(http.StatusInternalServerError,
				model.NewErrorResponse("internal_error", "アカウントの状態の確認に失敗しました"))
			return
		}
		if deleted {
			abortUnauthorized(c, "このアカウントは削除されています")
			return
		}
		c.Next()
	}
}
