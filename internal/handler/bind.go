package handler

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/GokujyouKaisennDonnburi/NatuEve_API/internal/model"
	"github.com/GokujyouKaisennDonnburi/NatuEve_API/internal/service"
)

// writeAccountDeleted は err が service.ErrAccountDeleted なら 401 を書いて true を返す（ADR-0061）。
func writeAccountDeleted(c *gin.Context, err error) bool {
	if !errors.Is(err, service.ErrAccountDeleted) {
		return false
	}
	c.JSON(http.StatusUnauthorized, model.NewErrorResponse("unauthorized", "このアカウントは削除されています"))
	return true
}

// bindJSON はリクエストボディを dst へバインドし、エラー時はレスポンスを書いて false を返す。
//
// *http.MaxBytesError の場合は 413（request_too_large）、
// その他のエラーは 400（invalid_request）を返す。
// 成功時は true を返す。
func bindJSON(c *gin.Context, dst any) bool {
	if err := c.ShouldBindJSON(dst); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			c.JSON(http.StatusRequestEntityTooLarge, model.NewErrorResponse(
				"request_too_large",
				"リクエストボディが大きすぎます（上限1MB）",
			))
			return false
		}
		c.JSON(http.StatusBadRequest, model.NewErrorResponse(
			"invalid_request",
			"リクエストボディが不正です",
		))
		return false
	}
	return true
}
