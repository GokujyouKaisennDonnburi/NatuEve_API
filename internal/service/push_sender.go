package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/SherClockHolmes/webpush-go"

	"github.com/GokujyouKaisennDonnburi/NatuEve_API/internal/model"
	"github.com/GokujyouKaisennDonnburi/NatuEve_API/internal/repository"
)

// ErrPushSubscriptionGone は Push Service が 404 / 410 を返し、購読が無効になったことを表す。
// 該当する購読行は削除済みで、呼び出し側は再送しない（at-most-once・ADR-0059 決定 5）。
var ErrPushSubscriptionGone = errors.New("push subscription gone")

// pushTTLSeconds は Push Service がメッセージを保管する期間（12 時間）。
// 前日 18 時の送信から翌朝 6 時まで端末が Push Service と再接続しないと、
// メッセージは破棄され、その利用者のリマインドは届かない（ADR-0059）。
const pushTTLSeconds = 12 * 60 * 60

// pushHTTPTimeout は Push Service への 1 リクエストのタイムアウト。
const pushHTTPTimeout = 10 * time.Second

// PushMessage は送信する通知の中身。ペイロードはこの JSON にする（ADR-0059 決定 8）。
type PushMessage struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	URL   string `json:"url"`
}

// PushSender は保存された購読へ Web Push（VAPID）を送る（ADR-0059）。
type PushSender struct {
	repo            repository.PushSubscriptionRepository
	httpClient      *http.Client
	vapidPublicKey  string
	vapidPrivateKey string
	// subscriber は VAPID JWT の sub クレームに入れる値。
	// webpush-go は https: で始まらない Subscriber に mailto: を付けるため、
	// mailto: 形式の設定値からプレフィックスを除いて保持する。
	subscriber string
}

// NewPushSender は PushSender を生成する。
// httpClient が nil のときは、Push Service のリダイレクトを追わない http.Client を使う。
func NewPushSender(repo repository.PushSubscriptionRepository, httpClient *http.Client, publicKey, privateKey, subject string) *PushSender {
	if httpClient == nil {
		httpClient = &http.Client{
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
			Timeout: pushHTTPTimeout,
		}
	}
	return &PushSender{
		repo:            repo,
		httpClient:      httpClient,
		vapidPublicKey:  publicKey,
		vapidPrivateKey: privateKey,
		subscriber:      strings.TrimPrefix(subject, "mailto:"),
	}
}

// Send は sub へ msg を送る。
//
// expirationTime を過ぎた購読には送らず、行を削除して ErrPushSubscriptionGone を返す。
// Push Service が 404 / 410 を返したら行を削除し、ErrPushSubscriptionGone を返す。
// 行の削除に失敗したときは、そのエラーを返す（ErrPushSubscriptionGone ではない）。
// 一時的な失敗（5xx・ネットワークエラー）はエラーとして返す。リトライはしない（ADR-0059 決定 5）。
func (s *PushSender) Send(ctx context.Context, sub model.PushSubscription, msg PushMessage) error {
	if sub.ExpirationTime != nil && !sub.ExpirationTime.After(time.Now()) {
		if err := s.repo.DeleteByEndpoint(ctx, sub.Endpoint); err != nil {
			return fmt.Errorf("delete expired push subscription: %w", err)
		}
		return ErrPushSubscriptionGone
	}
	payload, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("marshal push message: %w", err)
	}
	resp, err := webpush.SendNotificationWithContext(ctx, payload, &webpush.Subscription{
		Endpoint: sub.Endpoint,
		Keys:     webpush.Keys{P256dh: sub.P256dh, Auth: sub.Auth},
	}, &webpush.Options{
		HTTPClient:      s.httpClient,
		TTL:             pushTTLSeconds,
		Urgency:         webpush.UrgencyNormal,
		Subscriber:      s.subscriber,
		VAPIDPublicKey:  s.vapidPublicKey,
		VAPIDPrivateKey: s.vapidPrivateKey,
	})
	if err != nil {
		return fmt.Errorf("send push: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, resp.Body)

	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return nil
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone:
		if err := s.repo.DeleteByEndpoint(ctx, sub.Endpoint); err != nil {
			return fmt.Errorf("delete gone push subscription: %w", err)
		}
		return ErrPushSubscriptionGone
	default:
		return fmt.Errorf("send push: Push Service が %d を返しました", resp.StatusCode)
	}
}
