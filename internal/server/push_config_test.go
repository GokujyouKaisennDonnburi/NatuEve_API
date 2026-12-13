package server

import (
	"context"
	"strings"
	"testing"

	"github.com/SherClockHolmes/webpush-go"
)

// TestNewRouterValidatesVAPIDConfig は、VAPID の 3 つが揃っていないときは起動し、
// 揃っているのに形式が不正なときはエラーを返すことを検証する（ADR-0059）。
func TestNewRouterValidatesVAPIDConfig(t *testing.T) {
	priv, pub, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		t.Fatalf("VAPID 鍵の生成: %v", err)
	}
	// ペア不一致の確認用に、別の鍵ペアも生成する。
	otherPriv, otherPub, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		t.Fatalf("VAPID 鍵の生成: %v", err)
	}
	const validSubject = "mailto:admin@example.com"

	tests := []struct {
		name       string
		pub, priv  string
		subject    string
		wantErrHas string // 空なら起動することを期待する
	}{
		{"全部未設定は起動する", "", "", "", ""},
		{"1 つだけの設定は検証しない", pub, "", "", ""},
		{"subject だけ欠けても検証しない", pub, priv, "", ""},
		{"正常な鍵は起動する", pub, priv, validSubject, ""},
		{"公開鍵が base64url でない", "not base64!", priv, validSubject, "VAPID_PUBLIC_KEY"},
		{"公開鍵の長さ違い", strings.Repeat("A", 64), priv, validSubject, "VAPID_PUBLIC_KEY"},
		{"公開鍵が非圧縮形式でない", "A" + pub[1:], priv, validSubject, "VAPID_PUBLIC_KEY"},
		{"秘密鍵が base64url でない", pub, "not base64!", validSubject, "VAPID_PRIVATE_KEY"},
		{"秘密鍵の長さ違い", pub, strings.Repeat("A", 31), validSubject, "VAPID_PRIVATE_KEY"},
		{"公開鍵と秘密鍵が別のペア", otherPub, priv, validSubject, "VAPID_PUBLIC_KEY と VAPID_PRIVATE_KEY"},
		{"秘密鍵が別のペアのもの", pub, otherPriv, validSubject, "VAPID_PUBLIC_KEY と VAPID_PRIVATE_KEY"},
		{"subject が mailto: で始まらない", pub, priv, "admin@example.com", "VAPID_SUBJECT"},
		{"subject がメールアドレスでない", pub, priv, "mailto:not-an-email", "VAPID_SUBJECT"},
		{"subject に表示名がある", pub, priv, "mailto:Admin <admin@example.com>", "VAPID_SUBJECT"},
		{"subject に複数の宛先がある", pub, priv, "mailto:a@example.com,b@example.com", "VAPID_SUBJECT"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := testConfig()
			cfg.VAPIDPublicKey, cfg.VAPIDPrivateKey, cfg.VAPIDSubject = tt.pub, tt.priv, tt.subject
			_, _, err := NewRouter(context.Background(), cfg, nil)
			if tt.wantErrHas == "" {
				if err != nil {
					t.Fatalf("NewRouter() error = %v, want nil", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErrHas) {
				t.Fatalf("err = %v, want %q を含む", err, tt.wantErrHas)
			}
		})
	}
}
