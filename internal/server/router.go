// Package server は Gin ルーターの構築とルート定義を担う。
package server

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	netmail "net/mail"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"
	"golang.org/x/time/rate"

	// swag が生成する OpenAPI ドキュメント。init() で登録するため blank import する。
	_ "github.com/GokujyouKaisennDonnburi/NatuEve_API/api"
	"github.com/GokujyouKaisennDonnburi/NatuEve_API/internal/config"
	"github.com/GokujyouKaisennDonnburi/NatuEve_API/internal/handler"
	"github.com/GokujyouKaisennDonnburi/NatuEve_API/internal/mail"
	"github.com/GokujyouKaisennDonnburi/NatuEve_API/internal/middleware"
	"github.com/GokujyouKaisennDonnburi/NatuEve_API/internal/repository"
	"github.com/GokujyouKaisennDonnburi/NatuEve_API/internal/service"
	"github.com/GokujyouKaisennDonnburi/NatuEve_API/internal/storage"
)

// NewRouter は設定と DB 接続をもとに Gin のルーターを構築して返す。
// sqlDB が nil、または SUPABASE_JWKS_URL が未設定の場合、認証が必要な
// user 系ルートは登録しない(health などは常に有効)。
// cfg.CORSAllowOrigins が空、または不正な値を含む場合はエラーを返す（ADR-0033）。
// 中継元の確認の設定（RELAY_*）が揃っていない場合もエラーを返す（newRelayGuard を参照）。
//
// 戻り値の *service.NotificationOutboxWorker は、通知メールの outbox 処理を担う。
// sqlDB と Resend 設定（RESEND_API_KEY・MAIL_FROM）が揃っている場合のみ生成され、
// それ以外は nil を返す。nil の場合は outbox に予約は溜まるが送信は行われない。
// 本番では Cloud Scheduler が内部エンドポイントを呼んで処理する（ADR-0035）。
// 呼び出し元が go worker.Run(ctx) するのは、cfg.OutboxWorkerEnabled が true のとき（ローカル開発用）だけ。
//
// ctx はシャットダウンのシグナルでキャンセルされるものを渡す。キャンセルされると、
// 内部エンドポイントで処理中の outbox は新しい行の確保をやめる。
func NewRouter(ctx context.Context, cfg config.Config, sqlDB *sql.DB) (*gin.Engine, *service.NotificationOutboxWorker, error) {
	corsMiddleware, err := middleware.NewCORS(cfg.CORSAllowOrigins)
	if err != nil {
		return nil, nil, fmt.Errorf("CORS_ALLOW_ORIGINS: %w", err)
	}
	relayGuard, err := newRelayGuard(cfg)
	if err != nil {
		return nil, nil, err
	}
	if err := validateWebBaseURL(cfg.WebBaseURL); err != nil {
		return nil, nil, fmt.Errorf("WEB_BASE_URL: %w", err)
	}
	if err := validateContactTo(cfg.ContactTo); err != nil {
		return nil, nil, fmt.Errorf("CONTACT_TO: %w", err)
	}
	if err := validateVAPIDConfig(cfg); err != nil {
		return nil, nil, err
	}

	// gin.Default() の代わりに slog 連携のロガー/リカバリを使う。
	r := gin.New()
	// 末尾スラッシュ違いのパスはリダイレクトせず 404 にする（ADR-0034）。
	r.RedirectTrailingSlash = false
	r.Use(middleware.SlogLogger(), middleware.SlogRecovery())
	// 中継元の確認は CORS より前に置く。確認に通らないリクエストは、プリフライトも CORS の処理より前に拒否される（ADR-0034）。
	// TrustedPlatform のヘッダーの値は検証されないため、確認を有効にするときだけ設定する。
	if relayGuard != nil {
		r.Use(relayGuard)
		r.TrustedPlatform = cfg.RelayClientIPHeader
	}
	r.Use(corsMiddleware,
		middleware.BodyLimit(),
		// CORS より後ろに置く: 前に置くと 400 レスポンスに CORS ヘッダが付かず、
		// ブラウザからは 400 ではなく CORS エラーに見えて原因が追えなくなる。
		middleware.ValidateQuery(),
	)

	// 信頼するプロキシを設定（nil = どのプロキシも信頼しない）。
	if err := r.SetTrustedProxies(cfg.TrustedProxies); err != nil {
		return nil, nil, err
	}

	// Swagger UI: http://<host>/swagger/index.html
	r.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))

	worker, err := registerRoutes(ctx, r, cfg, sqlDB)
	if err != nil {
		return nil, nil, err
	}

	return r, worker, nil
}

// 中継元の確認から外すパス（ADR-0034）。
// /health は Cloud Run のヘルスチェックが、/internal/outbox/process は Cloud Scheduler が
// run.app の URL を直接呼ぶ（後者は OIDC トークンで認証する。ADR-0035）。
const (
	healthPath        = "/health"
	outboxProcessPath = "/internal/outbox/process"
)

// userDeletedPath は Supabase Auth がユーザーの削除を知らせるパス（ADR-0061）。
// 中継用 Worker を通して呼ばれるため、中継元の確認から外さない。
const userDeletedPath = "/internal/auth/user-deleted"

// newRelayGuard は中継元を確認する middleware を返す（ADR-0034）。
//
// RELAY_SECRET と RELAY_CLIENT_IP_HEADER が両方未設定なら nil を返す（確認しない）。
// 片方だけが設定されている場合、RELAY_SECRET_PREVIOUS だけが設定されている場合、
// 値が middleware.NewRelayGuard の条件を満たさない場合はエラーを返す。
func newRelayGuard(cfg config.Config) (gin.HandlerFunc, error) {
	if cfg.RelaySecret == "" && cfg.RelayClientIPHeader == "" {
		if cfg.RelaySecretPrevious != "" {
			return nil, errors.New("RELAY_SECRET_PREVIOUS is set without RELAY_SECRET")
		}
		slog.Warn("RELAY_SECRET と RELAY_CLIENT_IP_HEADER が未設定のため、中継元の確認を行いません")
		return nil, nil
	}
	if cfg.RelaySecret == "" || cfg.RelayClientIPHeader == "" {
		return nil, errors.New("RELAY_SECRET and RELAY_CLIENT_IP_HEADER must be set together")
	}

	secrets := []string{cfg.RelaySecret}
	if cfg.RelaySecretPrevious != "" {
		secrets = append(secrets, cfg.RelaySecretPrevious)
	}
	guard, err := middleware.NewRelayGuard(secrets, cfg.RelayClientIPHeader, []string{healthPath, outboxProcessPath})
	if err != nil {
		return nil, fmt.Errorf("RELAY_SECRET / RELAY_CLIENT_IP_HEADER: %w", err)
	}
	return guard, nil
}

// validateContactTo はconfig.Loadで正規化済みの単一メールアドレスを検証する。未設定は許可する。
func validateContactTo(value string) error {
	if value == "" {
		return nil
	}
	address, err := netmail.ParseAddress(value)
	if err != nil || address.Address != value {
		return errors.New("単一のメールアドレスを指定してください（表示名・改行は不可）")
	}
	return nil
}

// validateWebBaseURL は確認メールのリンク先となる Web のベースURLを検証する（ADR-0049）。
// 空は許容する（config.Load が既定値を入れるため、テストなど直接 Config を組む場合だけ空になる）。
func validateWebBaseURL(raw string) error {
	if raw == "" {
		return nil
	}

	u, err := url.Parse(raw)
	if err != nil {
		return err
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return errors.New("scheme must be http or https")
	}
	if u.Host == "" {
		return errors.New("host is required")
	}
	if u.User != nil {
		return errors.New("user info is not allowed")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return errors.New("query and fragment are not allowed")
	}
	return nil
}

// validateVAPIDConfig は Web Push の VAPID 設定を検証する（ADR-0059）。
// 3 つのうち 1 つでも未設定のときは何もしない（購読 API は 503 を返し、起動時に警告ログが出る）。
// 3 つとも揃っているのに値の形式が不正なときはエラーを返す（CORS_ALLOW_ORIGINS の不正と同じ扱い）。
func validateVAPIDConfig(cfg config.Config) error {
	if !cfg.PushEnabled() {
		return nil
	}
	pub, err := decodeVAPIDBase64(cfg.VAPIDPublicKey)
	if err != nil || len(pub) != 65 || pub[0] != 0x04 {
		return errors.New("VAPID_PUBLIC_KEY は非圧縮形式の P-256 公開鍵（先頭 0x04 の 65 バイト・base64url）にしてください")
	}
	priv, err := decodeVAPIDBase64(cfg.VAPIDPrivateKey)
	if err != nil || len(priv) != 32 {
		return errors.New("VAPID_PRIVATE_KEY は P-256 の秘密鍵（32 バイト・base64url）にしてください")
	}
	// 公開鍵と秘密鍵が同じ鍵ペアであることを確認する（ADR-0059）。
	key, err := ecdh.P256().NewPrivateKey(priv)
	if err != nil || !bytes.Equal(key.PublicKey().Bytes(), pub) {
		return errors.New("VAPID_PUBLIC_KEY と VAPID_PRIVATE_KEY は同じ鍵ペアにしてください")
	}
	subject, ok := strings.CutPrefix(cfg.VAPIDSubject, "mailto:")
	if !ok {
		return errors.New("VAPID_SUBJECT は mailto: で始まるメールアドレスにしてください")
	}
	address, err := netmail.ParseAddress(subject)
	if err != nil || address.Address != subject {
		return errors.New("VAPID_SUBJECT は mailto: の後に単一のメールアドレスを指定してください（表示名・複数の宛先は不可）")
	}
	return nil
}

// decodeVAPIDBase64 は base64url の s をデコードする。パディングの有無は問わない。
func decodeVAPIDBase64(s string) ([]byte, error) {
	if b, err := base64.URLEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	return base64.RawURLEncoding.DecodeString(s)
}

// join のレートリミット設定。参加申込は匿名で叩けるため、同一 IP からの
// 大量申込（架空メールでの定員埋め・DB 汚染）を平均 5回/分・バースト5回に絞る。
const (
	joinRateInterval = 12 * time.Second
	joinRateBurst    = 5
)

// お問い合わせのIP制限はjoinと別バケットで、平均5回/分・burst 5（ADR-0052）。
const (
	contactRateInterval = 12 * time.Second
	contactRateBurst    = 5
)

// sitemap のレートリミット設定。同一 IP から平均 1回/分・バースト5回に絞る（ADR-0043）。
const (
	sitemapRateInterval = time.Minute
	sitemapRateBurst    = 5
)

// イベント一覧のレートリミット設定。同一 IP から平均 2回/秒・バースト30回に絞る（ADR-0050）。
const (
	eventListRateInterval = 500 * time.Millisecond
	eventListRateBurst    = 30
)

// registerRoutes は各ハンドラをルーターに登録する。
// 戻り値の *service.NotificationOutboxWorker については NewRouter の doc を参照。
func registerRoutes(ctx context.Context, r *gin.Engine, cfg config.Config, sqlDB *sql.DB) (*service.NotificationOutboxWorker, error) {
	health := handler.NewHealthHandler()
	r.GET(healthPath, health.Check)

	// DB が無ければ DB 依存のルートは何も登録しない。
	if sqlDB == nil {
		return nil, nil
	}

	// R2 設定があれば ObjectStore を生成する（nil 安全）。
	var store service.ObjectStore
	if cfg.R2AccountID != "" {
		store = storage.NewR2Client(
			cfg.R2AccountID,
			cfg.R2AccessKeyID,
			cfg.R2SecretAccessKey,
			cfg.R2Bucket,
		)
	}

	// events 一覧は公開エンドポイント。DB があれば JWKS の有無に関わらず登録する。
	eventRepo := repository.NewEventRepository(sqlDB)
	eventQuerySvc := service.NewEventQueryService(eventRepo, cfg.R2PublicBaseURL)
	eventJoinRepo := repository.NewEventJoinRepository(sqlDB)

	// Resend 設定（RESEND_API_KEY・MAIL_FROM）が揃っている場合のみ通知送信ワーカーを
	// 生成する。揃っていない場合、キャンセル API 自体は動く（outbox には予約される）が、
	// 送信するワーカーが存在しないため通知は届かない。運用者に気付けるよう警告を出す。
	var outboxWorker *service.NotificationOutboxWorker
	var mailer service.Mailer
	if cfg.ResendAPIKey != "" && cfg.MailFrom != "" {
		mailer = mail.NewResendClient(cfg.ResendAPIKey, cfg.MailFrom)
		outboxRepo := repository.NewEventNotificationOutboxRepository(sqlDB)
		outboxWorker = service.NewNotificationOutboxWorker(outboxRepo, eventJoinRepo, eventRepo, mailer)
	} else {
		slog.Warn("RESEND_API_KEY または MAIL_FROM が未設定のため通知送信ワーカーを起動しません。" +
			"イベントキャンセル時の通知は outbox に蓄積されますが送信されません")
	}

	eventJoinSvc := service.NewEventJoinService(eventJoinRepo, eventRepo, cfg.WebBaseURL)
	eventCmdSvc := service.NewEventCommandService(eventRepo, store)

	eventParticipationLogRepo := repository.NewEventParticipationLogRepository(sqlDB)
	eventParticipationLogSvc := service.NewEventParticipationLogService(eventParticipationLogRepo, eventRepo)

	tagRepo := repository.NewTagRepository(sqlDB)
	tagSvc := service.NewTagService(tagRepo)

	profileRepo := repository.NewProfileRepository(sqlDB)
	profileSvc := service.NewProfileService(profileRepo)

	reportRepo := repository.NewReportRepository(sqlDB)
	reportCmdSvc := service.NewReportCommandService(reportRepo, eventRepo, store)
	reportQuerySvc := service.NewReportQueryService(reportRepo, cfg.R2PublicBaseURL)

	eventHandler := handler.NewEventHandler(
		eventQuerySvc,
		eventCmdSvc,
		profileSvc,
		eventJoinSvc,
	)
	tagHandler := handler.NewTagHandler(tagSvc)
	userHandler := handler.NewUserHandler(profileSvc)
	reportHandler := handler.NewReportHandler(reportCmdSvc, reportQuerySvc)
	eventParticipationLogHandler := handler.NewEventParticipationLogHandler(eventParticipationLogSvc)

	if err := registerInternalRoutes(ctx, r, cfg, outboxWorker, middleware.GoogleJWKSURL); err != nil {
		return nil, err
	}

	accountDeletionRepo := repository.NewAccountDeletionRepository(sqlDB)
	if err := registerAuthWebhookRoutes(r, cfg, accountDeletionRepo); err != nil {
		return nil, err
	}

	// sitemap に IP レートリミットを掛ける（ADR-0043）。
	sitemapLimiter := middleware.NewIPRateLimiter(rate.Every(sitemapRateInterval), sitemapRateBurst).Middleware()
	// events 一覧に IP レートリミットを掛ける。他の公開 GET には掛けない（ADR-0050）。
	eventListLimiter := middleware.NewIPRateLimiter(rate.Every(eventListRateInterval), eventListRateBurst).Middleware()

	v1Public := r.Group("/api/v1")
	// 受付はDBと固定の宛先だけで有効にする。配信ワーカーの設定とは独立（ADR-0052）。
	if cfg.ContactTo != "" {
		contactSvc := service.NewContactService(repository.NewContactRepository(sqlDB), cfg.ContactTo)
		contactHandler := handler.NewContactHandler(contactSvc)
		contactLimiter := middleware.NewIPRateLimiter(rate.Every(contactRateInterval), contactRateBurst).Middleware()
		v1Public.POST("/contact", contactLimiter, contactHandler.Submit)
	}
	v1Public.GET("/events", eventListLimiter, eventHandler.List)
	v1Public.GET("/tags", tagHandler.List)

	// sitemap用のイベント一覧(認証不要)
	v1Public.GET("/sitemap/events", sitemapLimiter, eventHandler.ListSitemapEvents)

	// events/{id} は公開エンドポイント。DB があれば JWKS の有無に関わらず登録する。
	v1Public.GET("/events/:id", eventHandler.GetByID)

	v1Public.GET("/profiles/:id", userHandler.GetProfile)

	// profiles/{id}/events は公開エンドポイント。申し込み中（applied）は本人限定のため
	// ここでは返さない（本人向けは認証が必要な /me/events）。判断は ADR-0025 を参照。
	v1Public.GET("/profiles/:id/events", eventHandler.ListByProfile)

	// events/{id}/report は公開エンドポイント（1イベント1レポート）。
	v1Public.GET("/events/:id/report", reportHandler.GetByEventID)

	// join は匿名で叩けるため IP レートリミットを掛ける。
	joinLimiter := middleware.NewIPRateLimiter(rate.Every(joinRateInterval), joinRateBurst).Middleware()

	// join/confirm はメールのリンクから認証なしで呼ばれる（ADR-0049）。
	// join と同じ IP レートリミットを掛ける。
	v1Public.POST("/events/:id/join/confirm", joinLimiter, eventHandler.ConfirmJoin)

	// join/preview は確認画面が確定前に申込内容を表示するために呼ぶ（ADR-0049）。
	// confirm と同じく認証なし・join と同じ IP レートリミットを掛ける。
	v1Public.POST("/events/:id/join/preview", joinLimiter, eventHandler.PreviewJoin)

	// user 系は認証が必要。DB と JWKS の両方が揃っているときのみ登録する。
	// JWKS 未設定の場合: join ルートのみ認証なし（常に匿名参加）で登録して終了する。
	if cfg.SupabaseJWKSURL == "" {
		v1Public.POST("/events/:id/join", joinLimiter, eventHandler.Join)
		return outboxWorker, nil
	}

	verifier, err := middleware.NewSupabaseVerifier(cfg)
	if err != nil {
		return nil, err
	}

	// 削除済みのアカウントの JWT は、期限内でも受け付けない（ADR-0061）。
	rejectDeleted := middleware.RejectDeletedAccount(accountDeletionRepo)

	// join は認証任意（OptionalAuth）: ログイン時のみ profileId を記録する。
	v1Optional := r.Group("/api/v1")
	v1Optional.Use(verifier.OptionalAuth(), rejectDeleted)
	v1Optional.POST("/events/:id/join", joinLimiter, eventHandler.Join)

	v1 := r.Group("/api/v1")
	v1.Use(verifier.RequireAuth(), rejectDeleted)

	v1.GET("/me", userHandler.GetMe)
	v1.PATCH("/me", userHandler.UpdateMe)
	v1.GET("/me/events", eventHandler.ListMine)
	v1.POST("/events", eventHandler.Create)
	v1.POST("/tags", tagHandler.Create)

	v1.POST("/events/:id/leave", eventHandler.Leave)
	// 欠席連絡（ADR-0031）。申込期限経過後の参加キャンセルはこちらを使う。
	v1.POST("/events/:id/absence", eventHandler.Absence)
	v1.GET("/events/:id/members", eventHandler.ListMembers)
	// members は主催者専用だが members/me は本人専用（ADR-0026）。
	v1.GET("/events/:id/members/me", eventHandler.GetMyApplication)
	v1.POST("/events/:id/cancel", eventHandler.Cancel)
	v1.GET("/events/:id/participation-logs", eventParticipationLogHandler.GetLatestStatus)
	v1.POST("/events/:id/participation-logs", eventParticipationLogHandler.Create)

	v1.POST("/reports", reportHandler.Create)

	// VAPID が未設定でも登録し、handler が 503（push_unavailable）を返す（ADR-0059）。
	if !cfg.PushEnabled() {
		slog.Warn("VAPID_PUBLIC_KEY・VAPID_PRIVATE_KEY・VAPID_SUBJECT のいずれかが未設定のため、プッシュ通知の購読 API は 503 を返します")
	}
	pushSubSvc := service.NewPushSubscriptionService(repository.NewPushSubscriptionRepository(sqlDB), cfg.PushEnabled())
	pushSubHandler := handler.NewPushSubscriptionHandler(pushSubSvc, profileSvc)
	v1.POST("/push/subscriptions", pushSubHandler.Subscribe)
	v1.POST("/push/subscriptions/unsubscribe", pushSubHandler.Unsubscribe)

	// R2 設定がある場合のみ upload ルートを登録する（JWKS gating と同じ方針）。
	if store != nil {
		uploadSvc := service.NewUploadService(store)
		uploadHandler := handler.NewUploadHandler(uploadSvc)
		v1.POST("/uploads/presign", uploadHandler.PresignPut)
	}

	// Resend 設定がある場合のみ通知ルートを登録する（R2 gating と同じ方針）。
	// API キーだけでは送信できない（送信元 MAIL_FROM が無いと全送信が Resend 側で
	// 失敗し毎回 500 になる）ため、両方揃っているときのみ登録する。mailer は
	// outboxWorker と同じ条件で上でも生成済みのため、ここでは使い回す。
	if mailer != nil {
		// 送信回数上限のカウント用リポジトリ（ADR-0051）。
		sendLogRepo := repository.NewEventNotificationSendLogRepository(sqlDB)
		notifySvc := service.NewEventNotificationService(eventRepo, eventJoinRepo, sendLogRepo, mailer)
		notifyHandler := handler.NewEventNotificationHandler(notifySvc)
		v1.POST("/events/:id/notifications", notifyHandler.Send)
	}

	// cancel ルートは mailer 設定に関係なく登録する（outbox への予約は DB のみで
	// 完結するため。Resend 未設定でも予約は成功し、後で設定が揃ってから
	// ワーカーが遡って送信できる）。
	return outboxWorker, nil
}

// registerInternalRoutes は Cloud Scheduler から呼ばれる内部エンドポイントを登録する（ADR-0035）。
// 認証用の設定（SCHEDULER_OIDC_AUDIENCE・SCHEDULER_SERVICE_ACCOUNT_EMAIL）が両方
// 揃っていて、outboxWorker が生成済みのときだけ登録する。それ以外は 404 になる。
// jwksURL は OIDC トークンの検証に使う JWKS の URL。
func registerInternalRoutes(ctx context.Context, r *gin.Engine, cfg config.Config, outboxWorker *service.NotificationOutboxWorker, jwksURL string) error {
	if cfg.SchedulerOIDCAudience == "" || cfg.SchedulerServiceAccountEmail == "" {
		if cfg.SchedulerOIDCAudience != "" || cfg.SchedulerServiceAccountEmail != "" {
			slog.Warn("SCHEDULER_OIDC_AUDIENCE と SCHEDULER_SERVICE_ACCOUNT_EMAIL の片方だけが設定されているため、" +
				"内部エンドポイント /internal/outbox/process を登録しません")
		}
		return nil
	}
	if outboxWorker == nil {
		slog.Warn("通知送信ワーカーが無いため、内部エンドポイント /internal/outbox/process を登録しません")
		return nil
	}

	verifier, err := middleware.NewSchedulerVerifier(jwksURL, cfg.SchedulerOIDCAudience, cfg.SchedulerServiceAccountEmail)
	if err != nil {
		return fmt.Errorf("scheduler verifier: %w", err)
	}
	outboxHandler := handler.NewOutboxHandler(ctx, outboxWorker)
	r.POST(outboxProcessPath, verifier.RequireScheduler(), outboxHandler.Process)
	return nil
}

// registerAuthWebhookRoutes は Supabase Auth のユーザー削除を受け取る内部エンドポイントを登録する（ADR-0061）。
// AUTH_WEBHOOK_SECRET が未設定なら登録しない（404）。値が短すぎる場合はエラーを返す。
func registerAuthWebhookRoutes(r *gin.Engine, cfg config.Config, repo repository.AccountDeletionRepository) error {
	if cfg.AuthWebhookSecret == "" {
		slog.Warn("AUTH_WEBHOOK_SECRET が未設定のため、内部エンドポイント " + userDeletedPath + " を登録しません。" +
			"Supabase Auth でユーザーを削除しても個人情報は消えません")
		return nil
	}
	guard, err := middleware.NewAuthWebhookGuard(cfg.AuthWebhookSecret)
	if err != nil {
		return fmt.Errorf("AUTH_WEBHOOK_SECRET: %w", err)
	}
	h := handler.NewAccountDeletionHandler(service.NewAccountDeletionService(repo))
	r.POST(userDeletedPath, guard, h.UserDeleted)
	return nil
}
