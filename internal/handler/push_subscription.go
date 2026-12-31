package handler

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/GokujyouKaisennDonnburi/NatuEve_API/internal/middleware"
	"github.com/GokujyouKaisennDonnburi/NatuEve_API/internal/model"
	"github.com/GokujyouKaisennDonnburi/NatuEve_API/internal/service"
)

// PushSubscriptionHandler はプッシュ通知の購読の登録・解除を担当する（ADR-0059）。
type PushSubscriptionHandler struct {
	svc        *service.PushSubscriptionService
	profileSvc *service.ProfileService
}

// NewPushSubscriptionHandler は PushSubscriptionHandler を生成する。
func NewPushSubscriptionHandler(svc *service.PushSubscriptionService, profileSvc *service.ProfileService) *PushSubscriptionHandler {
	return &PushSubscriptionHandler{svc: svc, profileSvc: profileSvc}
}

// Subscribe godoc
//
//	@Summary		プッシュ通知の購読を登録する
//	@Description	ブラウザの PushSubscription.toJSON() の結果を送る。同じ endpoint を再登録すると、呼び出したユーザーの購読として上書きする。
//	@Description	endpoint は https の URL で、ホスト名が fcm.googleapis.com / updates.push.services.mozilla.com / web.push.apple.com / *.notify.windows.com のいずれかに一致するものだけを受け付ける。
//	@Description	ユーザー情報・443 以外のポート・IP アドレスを含む URL、base64url でない keys は 400。
//	@Description	サーバーに VAPID 鍵が設定されていない環境では 503（push_unavailable）を返す。
//	@Tags			push
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			body	body	model.CreatePushSubscriptionRequest	true	"購読情報"
//	@Success		201		"登録した"
//	@Failure		400		{object}	model.ValidationErrorResponse
//	@Failure		401		{object}	model.UnauthorizedErrorResponse
//	@Failure		413		{object}	model.RequestTooLargeErrorResponse
//	@Failure		500		{object}	model.InternalErrorResponse
//	@Failure		503		{object}	model.PushUnavailableErrorResponse
//	@Router			/api/v1/push/subscriptions [post]
func (h *PushSubscriptionHandler) Subscribe(c *gin.Context) {
	authUser, ok := middleware.AuthFromContext(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, model.NewErrorResponse("unauthorized", "認証が必要です"))
		return
	}
	// 認証由来の ID は handler でパースし、不正なら 401 を返す（ADR-0010）。
	profileID, err := uuid.Parse(authUser.ID)
	if err != nil {
		c.JSON(http.StatusUnauthorized, model.NewErrorResponse("unauthorized", "ユーザーIDが不正です"))
		return
	}

	var req model.CreatePushSubscriptionRequest
	if !bindJSON(c, &req) {
		return
	}

	// プロフィールの存在を保証する（push_subscriptions.profile_id FK 対応）。
	if _, err := h.profileSvc.GetOrCreate(c.Request.Context(), service.AuthenticatedUser{
		ID:          profileID.String(),
		Email:       authUser.Email,
		DisplayName: authUser.DisplayName,
		AvatarURL:   authUser.AvatarURL,
	}); err != nil {
		if writeAccountDeleted(c, err) {
			return
		}
		slog.Error("プロフィールの取得に失敗しました", slog.Any("error", err))
		c.JSON(http.StatusInternalServerError, model.NewErrorResponse("internal_error", "プロフィールの取得に失敗しました"))
		return
	}

	if err := h.svc.Subscribe(c.Request.Context(), profileID, req); err != nil {
		h.writeError(c, err, "プッシュ通知の購読の登録に失敗しました")
		return
	}
	c.Status(http.StatusCreated)
}

// Unsubscribe godoc
//
//	@Summary		プッシュ通知の購読を解除する
//	@Description	呼び出したユーザーの購読のうち、endpoint が一致するものを削除する。該当する購読がなくても 204 を返す。
//	@Description	サーバーに VAPID 鍵が設定されていない環境では 503（push_unavailable）を返す。
//	@Tags			push
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			body	body	model.DeletePushSubscriptionRequest	true	"解除する購読の endpoint"
//	@Success		204		"解除した（該当する購読がなかった場合を含む）"
//	@Failure		400		{object}	model.ValidationErrorResponse
//	@Failure		401		{object}	model.UnauthorizedErrorResponse
//	@Failure		413		{object}	model.RequestTooLargeErrorResponse
//	@Failure		500		{object}	model.InternalErrorResponse
//	@Failure		503		{object}	model.PushUnavailableErrorResponse
//	@Router			/api/v1/push/subscriptions/unsubscribe [post]
func (h *PushSubscriptionHandler) Unsubscribe(c *gin.Context) {
	authUser, ok := middleware.AuthFromContext(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, model.NewErrorResponse("unauthorized", "認証が必要です"))
		return
	}
	// 認証由来の ID は handler でパースし、不正なら 401 を返す（ADR-0010）。
	profileID, err := uuid.Parse(authUser.ID)
	if err != nil {
		c.JSON(http.StatusUnauthorized, model.NewErrorResponse("unauthorized", "ユーザーIDが不正です"))
		return
	}

	var req model.DeletePushSubscriptionRequest
	if !bindJSON(c, &req) {
		return
	}

	if err := h.svc.Unsubscribe(c.Request.Context(), profileID, req); err != nil {
		h.writeError(c, err, "プッシュ通知の購読の解除に失敗しました")
		return
	}
	c.Status(http.StatusNoContent)
}

// writeError は購読の登録・解除のエラーをレスポンスに書く。
// internalMessage は 500 のときのメッセージ。
func (h *PushSubscriptionHandler) writeError(c *gin.Context, err error, internalMessage string) {
	if errors.Is(err, service.ErrPushUnavailable) {
		c.JSON(http.StatusServiceUnavailable, model.NewErrorResponse("push_unavailable", "この環境ではプッシュ通知を利用できません"))
		return
	}
	var ve *service.ValidationError
	if errors.As(err, &ve) {
		c.JSON(http.StatusBadRequest, model.NewErrorResponse(validationCode(ve), ve.Message))
		return
	}
	slog.Error(internalMessage, slog.Any("error", err))
	c.JSON(http.StatusInternalServerError, model.NewErrorResponse("internal_error", internalMessage))
}
