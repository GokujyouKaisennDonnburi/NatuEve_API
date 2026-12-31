# Architecture Decision Records (ADR)

このディレクトリは、NatuEve_API における重要な設計上の意思決定を記録する。
「なぜその技術・構成を選んだのか」を後から追えるようにするためのもの。

## 運用ルール

- 1 ファイル = 1 決定。ファイル名は `NNNN-短いスラッグ.md`（連番は 4 桁ゼロ埋め）。
- 新規作成時は [`template.md`](./template.md) をコピーする。
- 一度 Accepted にした ADR は原則書き換えない。決定を覆す場合は新しい ADR を起こし、
  旧 ADR のステータスを `Superseded by ADR-XXXX` に更新する。
- ステータス: `Proposed`（提案中） / `Accepted`（採用） / `Deprecated`（非推奨） / `Superseded`（置換済み）。

## 一覧

| ADR | タイトル | ステータス |
|---|---|---|
| [0001](./0001-resend-transactional-email.md) | トランザクションメール基盤に Resend を採用 | Accepted（AWS 移行の前提を ADR-0032 で撤回） |
| [0002](./0002-email-send-receive-separation-subdomain.md) | メール送受信の責務分離とサブドメイン戦略 | Accepted |
| [0003](./0003-api-key-least-privilege.md) | 外部サービス API キーは最小権限を原則とする | Accepted |
| [0004](./0004-bulk-send-as-individual.md) | 一斉送信は個別送信で行う（特定電子メール法対応） | Accepted |
| [0005](./0005-mail-rate-limit-handling.md) | メール送信のレート制限（429）対応方針 | Accepted |
| [0006](./0006-resend-sdk-user-agent-override.md) | resend-go SDK の User-Agent を独自値に上書きする | Accepted |
| [0007](./0007-bulk-notification-abuse-guard-scope.md) | 一斉送信の濫用対策はレート制限・送信量カウンタで行わない | Superseded by ADR-0051（有料プラン移行・宛先上限の決定は有効） |
| [0008](./0008-event-search-ilike-nfkc.md) | イベント検索は ILIKE 部分一致＋クエリ時 NFKC 正規化で実装する | Accepted |
| [0008](./0008-event-owner-check-unification.md) | イベント所有者が必要な操作の認可フローを統一する | Accepted |
| [0009](./0009-participation-log-event-not-found-status.md) | 参加状態ログ追加のイベント不存在は 404 で返す | Accepted |
| [0010](./0010-uuid-parse-in-handler-layer.md) | UUID パースは handler 層に集約し、service 層は uuid.UUID を受け取る | Accepted |
| [0011](./0011-event-leave-authenticated-only.md) | イベント参加キャンセルはログイン参加者に限定する | Accepted |
| [0012](./0012-event-cancellation.md) | イベントキャンセル（開催取りやめ）の状態管理と API 設計 | Accepted（一部 ADR-0016・ADR-0054・ADR-0055 で置換） |
| [0013](./0013-event-tag-association-on-create.md) | イベント投稿時のタグ紐づけ設計 | Accepted |
| [0014](./0014-event-tag-exposure-on-detail.md) | イベント詳細レスポンスでのタグ公開設計 | Accepted（本番構成の前提を ADR-0032 で更新） |
| [0015](./0015-event-tag-exposure-on-list.md) | イベント一覧レスポンスでのタグ公開設計 | Accepted（本番構成の前提を ADR-0032 で更新） |
| [0016](./0016-event-cancel-notification-outbox.md) | イベントキャンセル通知の Transactional Outbox 化と cancel API の非冪等化 | Accepted（決定事項 2 を ADR-0017、決定事項 4 を ADR-0032 で置換） |
| [0017](./0017-event-cancel-notification-optional-content.md) | イベントキャンセル通知の件名・本文を任意化しサーバー既定文面で補う | Accepted |
| [0018](./0018-event-end-date-optional-with-default.md) | イベント終了日時を任意入力とし、省略時は開催日時で補完する | Accepted |
| [0019](./0019-event-search-keep-get-method.md) | イベント検索は GET を維持し、QUERY メソッドへは移行しない | Accepted（本番構成の前提を ADR-0032 で更新） |
| [0020](./0020-event-list-tag-filter.md) | イベント一覧のタグ絞り込みは OR 条件とし、検索条件を構造体へ集約する | Accepted |
| [0021](./0021-reject-invalid-query-string.md) | 不正なクエリ文字列はミドルウェアで 400 を返す | Accepted（本番構成の前提を ADR-0032 で更新） |
| [0022](./0022-event-member-profile-summary.md) | イベント参加者一覧にプロフィールサマリーを公開し、匿名参加は null で表す | Accepted |
| [0023](./0023-participant-category-breakdown.md) | 参加者カテゴリ別人数の内訳は event_costs を参照して保持する | Accepted |
| [0024](./0024-event-detail-participant-count.md) | イベント詳細で参加人数を公開し、残り人数はクライアントで算出する | Accepted |
| [0024](./0024-my-page-event-lists.md) | マイページのイベント一覧は種別つきの単一エンドポイントで返し、参加済みは終了日時で判定する | Accepted（一部 ADR-0054 で置換） |
| [0025](./0025-profile-event-lists-public-scope.md) | プロフィールのイベント一覧は主催・参加済みのみ公開し、申し込み中は本人限定にする | Accepted |
| [0026](./0026-my-event-application-lookup.md) | 自分の申込内容は本人スコープの単一リソースで返し、参加費は含めない | Accepted |
| [0027](./0027-event-list-status-filter.md) | イベント一覧の開催状況絞り込みは排他な 3 値の status で表す | Accepted（一部 ADR-0054 で置換） |
| [0028](./0028-event-list-location-filter.md) | イベント一覧の地域絞り込みは location への部分一致で行う | Accepted |
| [0029](./0029-event-application-deadline-nullable.md) | イベントの申込期限は NULL 許容の単一カラムで表現する | Accepted |
| [0030](./0030-location-filter-limit-and-trgm-index.md) | 地域絞り込みの上限を 200 件へ引き上げ、pg_trgm の GIN インデックスを導入する | Accepted（本番構成の前提を ADR-0032 で更新） |
| [0031](./0031-absence-notification.md) | 申込期限経過後の参加キャンセルは欠席連絡 API で行い主催者へ通知する | Accepted（outbox の起動方式を ADR-0032 で変更） |
| [0032](./0032-production-deployment-cloud-run-supabase.md) | 本番デプロイ構成を Cloud Run＋Cloud Scheduler＋Supabase（DB・Auth）とする | Accepted（決定事項 2 の実装方式を ADR-0035 で具体化、Supabase Pro の前提を ADR-0036 で撤回） |
| [0033](./0033-cors-allow-origins-env.md) | CORS の許可オリジンを環境変数で設定し、起動時に検証する | Accepted |
| [0034](./0034-api-custom-domain-workers-relay.md) | API の独自ドメインを Cloudflare Workers の中継で Cloud Run に割り当て、中継元を秘密ヘッダーで確かめる | Accepted（サブドメイン名・確認から外す経路を #226 で追記、HTTP → HTTPS のリダイレクトを #265 で追記） |
| [0035](./0035-outbox-scheduler-endpoint.md) | outbox の処理を Cloud Scheduler の OIDC 認証付き内部エンドポイントで起動し、行ごとのトランザクションで排他する | Accepted |
| [0036](./0036-github-flow-staging-approval.md) | GitHub Flow を続け、main へのマージで検証環境へ、承認後に同じイメージを本番へデプロイする | Accepted（#219 に任せた事項を ADR-0040 で決定。検証環境の R2 を ADR-0039、Supabase を ADR-0041 で変更） |
| [0037](./0037-cloud-run-max-instances.md) | Cloud Run の最大インスタンス数をサービス単位で 1 とし、1 台あたりの DB 接続数に上限を設ける | Accepted |
| [0038](./0038-ip-verification-via-api.md) | 利用者 IP の検証は本番の API で行い、ヘッダーを返す検証用アプリは使わない | Accepted |
| [0039](./0039-r2-production-bucket-split.md) | R2 の本番用バケットを新しく作り、今のバケットをローカル開発と検証環境で使う | Accepted |
| [0040](./0040-github-actions-deploy-separate-gcp-projects.md) | デプロイを GitHub Actions で自動化し、検証環境と本番を別の GCP プロジェクトに置く | Accepted（検証環境の Resend を ADR-0041 で変更） |
| [0041](./0041-staging-shares-auth-mail-with-dev.md) | 検証環境は Supabase の Auth とメールの送信元を開発と共有し、Supabase は本番と同じく Auth と DB を分ける | Accepted |
| [0042](./0042-no-search-engine-exclusion-setting.md) | 検索エンジンに載せない設定は作らず、全イベントを sitemap に載せる | Accepted |
| [0043](./0043-sitemap-events-limit-and-lastmod.md) | sitemap 用イベント一覧は上限超過時に古い更新から切り捨て、匿名アクセスを IP で制限する | Accepted（一部 ADR-0054 で置換） |
| [0044](./0044-party-size-limit.md) | 1回の参加申込の人数上限を10人とし、超過は400で拒否する | Accepted |
| [0045](./0045-delete-tmp-objects-after-promotion.md) | メディア昇格後に一時領域の元オブジェクトを削除する | Accepted |
| [0046](./0046-strip-pdf-metadata-on-promotion.md) | PDF 昇格時に文書情報と XMP メタデータを除去して保存する | Accepted |
| [0047](./0047-image-pixel-dimension-limit.md) | 画像の寸法・展開後サイズ・同時展開数を制限し超過は400で拒否する | Accepted |
| [0048](./0048-govulncheck-in-ci.md) | CI で govulncheck を実行し、週1回の定期実行でも検査する | Accepted |
| [0049](./0049-guest-join-confirmation.md) | ゲストの参加申込は確認メールのトークンで確定する | Accepted |
| [0050](./0050-event-list-ip-rate-limit.md) | イベント一覧 API に API 側で IP レートリミットを掛け、他の公開 GET には今は掛けない | Accepted |
| [0051](./0051-notification-send-limit.md) | 一斉送信の回数上限をイベントごと・24時間あたり5回とし、DB で数える | Accepted |
| [0052](./0052-contact-outbox.md) | 公開お問い合わせAPIを管理者宛メールのoutbox受付として提供する | Accepted |
| [0053](./0053-r2-presigned-put-content-length-enforcement.md) | R2 の署名付き PUT で Content-Length を強制する | Accepted |
| [0054](./0054-exclude-cancelled-events-from-lists.md) | 一覧系 API と sitemap で取りやめ済みのイベントを返さない | Accepted（一部 ADR-0055 で置換） |
| [0055](./0055-cancelled-event-detail-gone.md) | 取りやめ済みのイベントの詳細とレポートは 410 を返す | Accepted |
| [0056](./0056-event-image-order-and-thumbnail.md) | イベント画像の並び順を保存し、1 枚目を一覧のサムネイルにする | Accepted |
| [0057](./0057-event-list-has-report.md) | イベント一覧でレポートの有無を返し、hasReport=true で絞り込めるようにする | Accepted |
| [0058](./0058-event-date-asc-ended-last.md) | イベント一覧の開催日昇順では終了済みのイベントを後ろに並べる | Accepted |
| [0059](./0059-web-push-event-reminder.md) | イベント前日 18 時のリマインドを Web Push（VAPID）で送り、購読はログインユーザーに紐づけて保存する | Accepted |
| [0060](./0060-ai-review-opencode-v2.md) | AI レビューは OpenCode v2 の CLI をワークフローから直接実行する | Accepted |
| [0061](./0061-account-deletion-anonymize-via-auth-trigger.md) | Supabase Auth のユーザー削除をトリガーで API に知らせ、個人情報を匿名化する | Accepted |
