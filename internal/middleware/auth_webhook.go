package middleware

import (
	"crypto/sha256"
	"fmt"

	"github.com/gin-gonic/gin"
)

// minAuthWebhookSecretLen は Auth からの通知を認証する秘密値の最小の長さ（バイト数）。
const minAuthWebhookSecretLen = 32

// NewAuthWebhookGuard は、Authorization ヘッダーの Bearer トークンが secret と一致する
// リクエストだけを通す gin ミドルウェアを返す（ADR-0061）。一致しなければ 401 で中断する。
// secret が minAuthWebhookSecretLen バイト未満ならエラーを返す。
func NewAuthWebhookGuard(secret string) (gin.HandlerFunc, error) {
	if len(secret) < minAuthWebhookSecretLen {
		return nil, fmt.Errorf("auth webhook secret must be at least %d bytes", minAuthWebhookSecretLen)
	}
	digests := [][sha256.Size]byte{sha256.Sum256([]byte(secret))}

	return func(c *gin.Context) {
		token, ok := bearerToken(c.GetHeader("Authorization"))
		if !ok || !secretMatches(token, digests) {
			abortUnauthorized(c, "認証トークンが無効です")
			return
		}
		c.Next()
	}, nil
}
