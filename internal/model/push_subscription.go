package model

import (
	"time"

	"github.com/google/uuid"
)

// PushSubscriptionKeys は PushSubscription.toJSON() の keys。値は base64url 文字列。
type PushSubscriptionKeys struct {
	P256dh string `json:"p256dh" binding:"required" example:"BNcRdreALRFXTkOOUHK1EtK2wtaz5Ry4YfYCA_0QTpQtUbVlUls0VJXg7A8u-Ts1XbjhazAkj7I99e8QcYP7DkM"`
	Auth   string `json:"auth" binding:"required" example:"tBHItJI5svbpez7KI4CCXg"`
}

// CreatePushSubscriptionRequest はプッシュ通知の購読の登録リクエスト（ADR-0059）。
// ブラウザの PushSubscription.toJSON() の結果をそのまま送る。
//
//	@Description	endpoint は https の URL で、ホスト名が Push Service の許可リストに一致するものだけを受け付ける。
//	@Description	expirationTime は UNIX 時間のミリ秒。ブラウザが null を返した場合は null か省略。
type CreatePushSubscriptionRequest struct {
	Endpoint       string               `json:"endpoint" binding:"required" example:"https://fcm.googleapis.com/fcm/send/dXJ0aGVyZQ:APA91bE"`
	Keys           PushSubscriptionKeys `json:"keys" binding:"required"`
	ExpirationTime *float64             `json:"expirationTime" example:"1767225600000"`
}

// DeletePushSubscriptionRequest はプッシュ通知の購読の解除リクエスト（ADR-0059）。
type DeletePushSubscriptionRequest struct {
	Endpoint string `json:"endpoint" binding:"required" example:"https://fcm.googleapis.com/fcm/send/dXJ0aGVyZQ:APA91bE"`
}

// PushSubscription は保存する購読情報。
type PushSubscription struct {
	ProfileID      uuid.UUID
	Endpoint       string
	P256dh         string
	Auth           string
	ExpirationTime *time.Time
}
