package service

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/GokujyouKaisennDonnburi/NatuEve_API/internal/model"
	"github.com/GokujyouKaisennDonnburi/NatuEve_API/internal/repository"
)

// ErrPushUnavailable は VAPID の設定が揃っておらず、プッシュ通知を扱えないことを表す。
// handler は HTTP 503（push_unavailable）を返す（ADR-0059）。
var ErrPushUnavailable = errors.New("push unavailable")

// pushEndpointMaxLength は受け付ける endpoint の最大バイト数。
const pushEndpointMaxLength = 2048

// pushExpirationMaxMillis は expirationTime として受け付ける値の上限（10000-01-01T00:00:00Z の UNIX ミリ秒）。
const pushExpirationMaxMillis = 253402300800000

// p256dh は非圧縮形式の P-256 公開鍵（0x04 で始まる 65 バイト）、auth は 16 バイト（RFC 8291）。
const (
	pushP256dhLength = 65
	pushAuthLength   = 16
)

// pushServiceHosts は endpoint として受け付ける Push Service のホスト名（ADR-0059）。
// "*." で始まる項目は、その後ろの部分の前にドットの境目があるホスト名に一致する。
var pushServiceHosts = []string{
	"fcm.googleapis.com",
	"updates.push.services.mozilla.com",
	"web.push.apple.com",
	"*.notify.windows.com",
}

// PushSubscriptionService はプッシュ通知の購読の登録・解除を担う（ADR-0059）。
type PushSubscriptionService struct {
	repo    repository.PushSubscriptionRepository
	enabled bool
}

// NewPushSubscriptionService は PushSubscriptionService を生成する。
// enabled が false のとき、各メソッドは ErrPushUnavailable を返す。
func NewPushSubscriptionService(repo repository.PushSubscriptionRepository, enabled bool) *PushSubscriptionService {
	return &PushSubscriptionService{repo: repo, enabled: enabled}
}

// Subscribe は profileID の購読として req を保存する。同じ endpoint の行は上書きする。
func (s *PushSubscriptionService) Subscribe(ctx context.Context, profileID uuid.UUID, req model.CreatePushSubscriptionRequest) error {
	if !s.enabled {
		return ErrPushUnavailable
	}
	if err := validatePushEndpoint(req.Endpoint); err != nil {
		return err
	}
	if key, ok := decodePushKey(req.Keys.P256dh); !ok || len(key) != pushP256dhLength || key[0] != 0x04 {
		return &ValidationError{Message: "keys.p256dh が不正です"}
	}
	if key, ok := decodePushKey(req.Keys.Auth); !ok || len(key) != pushAuthLength {
		return &ValidationError{Message: "keys.auth が不正です"}
	}
	var expiration *time.Time
	if req.ExpirationTime != nil {
		ms := *req.ExpirationTime
		if ms <= 0 || ms >= pushExpirationMaxMillis {
			return &ValidationError{Message: "expirationTime が不正です"}
		}
		t := time.UnixMilli(int64(ms)).UTC()
		expiration = &t
	}

	sub := model.PushSubscription{
		ProfileID:      profileID,
		Endpoint:       req.Endpoint,
		P256dh:         req.Keys.P256dh,
		Auth:           req.Keys.Auth,
		ExpirationTime: expiration,
	}
	if err := s.repo.Upsert(ctx, sub); err != nil {
		return fmt.Errorf("subscribe push: %w", err)
	}
	return nil
}

// Unsubscribe は profileID の購読のうち endpoint が一致するものを削除する。
// 該当する購読がなくても nil を返す。
func (s *PushSubscriptionService) Unsubscribe(ctx context.Context, profileID uuid.UUID, req model.DeletePushSubscriptionRequest) error {
	if !s.enabled {
		return ErrPushUnavailable
	}
	if len(req.Endpoint) > pushEndpointMaxLength {
		return &ValidationError{Message: "endpoint が長すぎます"}
	}
	if err := s.repo.DeleteByProfileAndEndpoint(ctx, profileID, req.Endpoint); err != nil {
		return fmt.Errorf("unsubscribe push: %w", err)
	}
	return nil
}

// validatePushEndpoint は endpoint が許可リストの Push Service の https URL かを検証する（ADR-0059）。
// ユーザー情報・443 以外のポート・IP アドレスのホストを含む URL は受け付けない。
func validatePushEndpoint(raw string) error {
	invalid := &ValidationError{Message: "endpoint が不正です"}
	if len(raw) > pushEndpointMaxLength {
		return &ValidationError{Message: "endpoint が長すぎます"}
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Opaque != "" || u.User != nil {
		return invalid
	}
	if port := u.Port(); port != "" && port != "443" {
		return invalid
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if host == "" || net.ParseIP(host) != nil {
		return invalid
	}
	if !isAllowedPushHost(host) {
		return &ValidationError{Message: "endpoint のホストは対応していない Push Service です"}
	}
	return nil
}

// isAllowedPushHost は正規化済みの host が pushServiceHosts のいずれかに一致するかを返す。
func isAllowedPushHost(host string) bool {
	for _, allowed := range pushServiceHosts {
		if suffix, ok := strings.CutPrefix(allowed, "*"); ok {
			// suffix は "." で始まるため、ドットの境目で一致を判定する。
			if strings.HasSuffix(host, suffix) && len(host) > len(suffix) {
				return true
			}
			continue
		}
		if host == allowed {
			return true
		}
	}
	return false
}

// decodePushKey は base64url（末尾のパディングの有無は問わない）の s をデコードする。
func decodePushKey(s string) ([]byte, bool) {
	b, err := base64.RawURLEncoding.Strict().DecodeString(strings.TrimRight(s, "="))
	return b, err == nil
}
