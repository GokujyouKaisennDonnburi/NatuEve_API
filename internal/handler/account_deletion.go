package handler

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/GokujyouKaisennDonnburi/NatuEve_API/internal/model"
)

// UserDeletionProcessor は、削除されたユーザーの個人情報を消す。
type UserDeletionProcessor interface {
	HandleUserDeleted(ctx context.Context, userID uuid.UUID) error
}

// AccountDeletionHandler は、Supabase Auth のユーザー削除を受け取る内部エンドポイントを提供する（ADR-0061）。
// swag のアノテーションは付けない（ADR-0035）。
type AccountDeletionHandler struct {
	processor UserDeletionProcessor
}

// NewAccountDeletionHandler は AccountDeletionHandler を生成する。
func NewAccountDeletionHandler(processor UserDeletionProcessor) *AccountDeletionHandler {
	return &AccountDeletionHandler{processor: processor}
}

// UserDeleted は {"user_id": "<UUID>"} を受け取り、そのユーザーの個人情報を消して 204 を返す。
// プロフィールが無いユーザーでも、処理済みのユーザーでも 204 を返す。
func (h *AccountDeletionHandler) UserDeleted(c *gin.Context) {
	var req model.UserDeletedRequest
	if !bindJSON(c, &req) {
		return
	}
	userID, err := uuid.Parse(req.UserID)
	if err != nil {
		c.JSON(http.StatusBadRequest, model.NewErrorResponse("invalid_request", "user_id が不正です"))
		return
	}

	if err := h.processor.HandleUserDeleted(c.Request.Context(), userID); err != nil {
		slog.Error("削除されたユーザーの個人情報を消せませんでした",
			slog.String("user_id", userID.String()),
			slog.Any("error", err),
		)
		c.JSON(http.StatusInternalServerError, model.NewErrorResponse("internal_error", "個人情報の削除に失敗しました"))
		return
	}
	c.Status(http.StatusNoContent)
}
