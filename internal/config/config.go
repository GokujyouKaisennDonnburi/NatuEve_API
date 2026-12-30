// Package config はアプリ全体の設定値を環境変数から読み込む。
package config

import (
	"os"
	"strconv"
	"strings"
)

// Config はアプリ全体の設定値を保持する。環境変数から読み込む。
type Config struct {
	// Port はサーバの待ち受けポート。
	Port string
	// TrustedProxies は信頼するプロキシ(CIDR/IP)。nil = どのプロキシも信頼しない。
	// 本番では使わない（利用者 IP は RelayClientIPHeader から読む。ADR-0034）。
	TrustedProxies []string
	// RelaySecret は中継用 Worker が秘密ヘッダーに入れる値（ADR-0034）。
	// RelayClientIPHeader とあわせて両方設定したときだけ、中継元の確認を行う。
	// 値の検証は middleware.NewRelayGuard が行う。
	RelaySecret string
	// RelaySecretPrevious は値の差し替え中だけ設定する古い秘密値。RelaySecret と同じく受け付ける。
	RelaySecretPrevious string
	// RelayClientIPHeader は中継用 Worker が利用者 IP を入れるヘッダー名。
	// 中継元の確認に通ったリクエストでは、c.ClientIP() がこのヘッダーの値を返す。
	RelayClientIPHeader string
	// CORSAllowOrigins は CORS で許可するオリジン（scheme://host[:port]）。
	// 値の検証は middleware.NewCORS が行う（ADR-0033）。
	CORSAllowOrigins []string
	// DatabaseURL は Postgres の接続文字列。空なら DB に接続せず起動する。
	DatabaseURL string
	// DBMaxOpenConns は 1 プロセスあたりの DB 接続数の上限（DB_MAX_OPEN_CONNS の値）。
	// 値の検証は db.ParseMaxOpenConns が行う（ADR-0037）。
	DBMaxOpenConns string
	// AutoMigrate が true なら起動時にマイグレーションを自動適用する(開発用)。
	// 本番では false にし、デプロイ手順で `make migrate-up` を実行する。
	AutoMigrate bool
	// SupabaseJWKSURL は Supabase Auth の JWKS エンドポイント。
	// 空なら認証付きルート(user API)を登録しない。
	SupabaseJWKSURL string
	// SupabaseJWTAudience は検証時に要求する JWT の aud クレーム。
	// 未設定なら Supabase の既定値 "authenticated"。
	SupabaseJWTAudience string
	// R2AccountID は Cloudflare R2 のアカウント ID。
	// 空なら storage 系ルートを登録しない（JWKS gating と同じ方針）。
	R2AccountID string
	// R2AccessKeyID は R2 の S3 互換 API アクセスキー ID。
	R2AccessKeyID string
	// R2SecretAccessKey は R2 の S3 互換 API シークレットキー。
	R2SecretAccessKey string
	// R2Bucket は R2 バケット名。未設定なら "natuportal"。
	R2Bucket string
	// R2PublicBaseURL は公開バケット（R2 パブリックバケット/カスタムドメイン）の
	// 配信ベースURL。設定するとイベント等のレスポンスに imageUrls/pdfUrls を含める。
	// 末尾スラッシュは正規化されるため有無を問わない。未設定なら URL は付与しない。
	// 本番の値は https://assets.natuportal.org（docs/Deployment.md）。
	// 変えるときはフロントの next.config.ts の images.remotePatterns も合わせて変える。
	R2PublicBaseURL string
	// ResendAPIKey は Resend の API キー。
	// 空なら一斉送信系ルートを登録しない（R2 の gating と同じ方針）。
	ResendAPIKey string
	// MailFrom は送信元メールアドレス。
	MailFrom string
	// ContactTo は管理者宛メールの送信先。未設定ならお問い合わせルートを登録しない（ADR-0052）。
	ContactTo string
	// WebBaseURL は確認メールのリンク先となる Web のベースURL（ADR-0049）。
	// 未設定なら http://localhost:3000。
	WebBaseURL string
	// OutboxWorkerEnabled が true なら、API プロセス内で一定周期に outbox を処理する
	// 常駐ワーカーを起動する（ローカル開発用）。本番は Cloud Scheduler から
	// 内部エンドポイントを呼ぶため false のままにする（ADR-0035）。
	OutboxWorkerEnabled bool
	// SchedulerOIDCAudience は Cloud Scheduler が付ける OIDC トークンの aud クレーム。
	// SchedulerServiceAccountEmail とあわせて両方設定したときだけ、
	// 内部エンドポイント POST /internal/outbox/process を登録する（ADR-0035）。
	SchedulerOIDCAudience string
	// SchedulerServiceAccountEmail は Cloud Scheduler が使うサービスアカウントのメールアドレス。
	// OIDC トークンの email クレームがこの値と一致する呼び出しだけを受け付ける。
	SchedulerServiceAccountEmail string
	// AuthWebhookSecret は、Supabase Auth のユーザー削除の通知を認証する秘密値（ADR-0061）。
	// 空なら内部エンドポイント POST /internal/auth/user-deleted を登録しない。
	// 値の検証は middleware.NewAuthWebhookGuard が行う。
	AuthWebhookSecret string
	// VAPIDPublicKey・VAPIDPrivateKey・VAPIDSubject は Web Push の VAPID 鍵と連絡先（ADR-0059）。
	// 1 つでも空なら、購読の登録・解除 API は 503（push_unavailable）を返す。
	VAPIDPublicKey  string
	VAPIDPrivateKey string
	VAPIDSubject    string
}

// PushEnabled は VAPID の設定が 3 つとも揃っているかを返す（ADR-0059）。
func (c Config) PushEnabled() bool {
	return c.VAPIDPublicKey != "" && c.VAPIDPrivateKey != "" && c.VAPIDSubject != ""
}

// Load は環境変数から Config を構築する。
//
// PORT が未設定なら 8085、TRUSTED_PROXIES が未設定なら nil(直接接続のみ信頼)。
// CORS_ALLOW_ORIGINS はカンマ区切りで、各要素の前後の空白を除き空の要素は捨てる。
// 未設定なら http://localhost:3000 と http://localhost:8787。空の要素しかない場合は空スライスになる（起動時に NewCORS がエラーにする）。
// RELAY_SECRET・RELAY_SECRET_PREVIOUS・RELAY_CLIENT_IP_HEADER・DB_MAX_OPEN_CONNS・AUTH_WEBHOOK_SECRET・VAPID_* は前後の空白・改行を除く。
func Load() Config {
	cfg := Config{
		Port:        os.Getenv("PORT"),
		DatabaseURL: os.Getenv("DATABASE_URL"),
	}
	if cfg.Port == "" {
		cfg.Port = "8085"
	}
	if v := os.Getenv("TRUSTED_PROXIES"); v != "" {
		cfg.TrustedProxies = strings.Split(v, ",")
	}
	cfg.RelaySecret = strings.TrimSpace(os.Getenv("RELAY_SECRET"))
	cfg.RelaySecretPrevious = strings.TrimSpace(os.Getenv("RELAY_SECRET_PREVIOUS"))
	cfg.RelayClientIPHeader = strings.TrimSpace(os.Getenv("RELAY_CLIENT_IP_HEADER"))
	cfg.CORSAllowOrigins = defaultCORSAllowOrigins()
	if v := os.Getenv("CORS_ALLOW_ORIGINS"); v != "" {
		cfg.CORSAllowOrigins = splitList(v)
	}
	cfg.DBMaxOpenConns = strings.TrimSpace(os.Getenv("DB_MAX_OPEN_CONNS"))
	if v := os.Getenv("DB_AUTO_MIGRATE"); v != "" {
		// パースできない値は false 扱い(明示的に true/1 のときだけ有効)。
		cfg.AutoMigrate, _ = strconv.ParseBool(v)
	}
	cfg.SupabaseJWKSURL = os.Getenv("SUPABASE_JWKS_URL")
	cfg.SupabaseJWTAudience = os.Getenv("SUPABASE_JWT_AUD")
	if cfg.SupabaseJWTAudience == "" {
		cfg.SupabaseJWTAudience = "authenticated"
	}
	cfg.R2AccountID = os.Getenv("R2_ACCOUNT_ID")
	cfg.R2AccessKeyID = os.Getenv("R2_ACCESS_KEY_ID")
	cfg.R2SecretAccessKey = os.Getenv("R2_SECRET_ACCESS_KEY")
	cfg.R2Bucket = os.Getenv("R2_BUCKET")
	if cfg.R2Bucket == "" {
		cfg.R2Bucket = "natuportal"
	}
	cfg.R2PublicBaseURL = os.Getenv("R2_PUBLIC_BASE_URL")
	cfg.ResendAPIKey = os.Getenv("RESEND_API_KEY")
	cfg.MailFrom = os.Getenv("MAIL_FROM")
	cfg.ContactTo = strings.TrimSpace(os.Getenv("CONTACT_TO"))
	cfg.WebBaseURL = strings.TrimSpace(os.Getenv("WEB_BASE_URL"))
	if cfg.WebBaseURL == "" {
		cfg.WebBaseURL = "http://localhost:3000"
	}
	if v := os.Getenv("OUTBOX_WORKER_ENABLED"); v != "" {
		// パースできない値は false 扱い(明示的に true/1 のときだけ有効)。
		cfg.OutboxWorkerEnabled, _ = strconv.ParseBool(v)
	}
	cfg.SchedulerOIDCAudience = os.Getenv("SCHEDULER_OIDC_AUDIENCE")
	cfg.SchedulerServiceAccountEmail = os.Getenv("SCHEDULER_SERVICE_ACCOUNT_EMAIL")
	cfg.AuthWebhookSecret = strings.TrimSpace(os.Getenv("AUTH_WEBHOOK_SECRET"))
	cfg.VAPIDPublicKey = strings.TrimSpace(os.Getenv("VAPID_PUBLIC_KEY"))
	cfg.VAPIDPrivateKey = strings.TrimSpace(os.Getenv("VAPID_PRIVATE_KEY"))
	cfg.VAPIDSubject = strings.TrimSpace(os.Getenv("VAPID_SUBJECT"))
	return cfg
}

// defaultCORSAllowOrigins は CORS_ALLOW_ORIGINS が未設定のときに許可するオリジンを返す。
// 開発用フロントの next dev（localhost:3000）と、Workers ランタイムの preview（wrangler の既定 localhost:8787）。
func defaultCORSAllowOrigins() []string {
	return []string{"http://localhost:3000", "http://localhost:8787"}
}

// splitList はカンマ区切りの値を分割し、各要素の前後の空白を除いて空の要素を捨てる。
func splitList(v string) []string {
	parts := strings.Split(v, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
