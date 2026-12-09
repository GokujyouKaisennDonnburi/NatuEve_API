package model

// ErrorResponse は API のエラーレスポンスの統一フォーマット。
//
// 形式: {"error": {"code": "...", "message": "..."}}
type ErrorResponse struct {
	Error ErrorBody `json:"error"`
}

// ErrorBody は ErrorResponse のエラー本体。
//
// example は全エンドポイント共有の図示用。実際の code/message はエラーごとに
// 異なる（認証エラーなら unauthorized 等）ため、特定の状況を連想させない中立な値にしている。
type ErrorBody struct {
	// Code は機械可読なエラーコード。
	Code string `json:"code" example:"internal_error"`
	// Message は人間向けのエラーメッセージ。
	Message string `json:"message" example:"サーバー内部でエラーが発生しました"`
}

// NewErrorResponse は code と message から ErrorResponse を組み立てる。
func NewErrorResponse(code, message string) ErrorResponse {
	return ErrorResponse{Error: ErrorBody{Code: code, Message: message}}
}

// --- ドキュメント専用エラーレスポンス型 ---
// 実体は ErrorResponse と同じ {"error": {"code","message"}} 形式。
// swag がステータスコード別に異なる example を出力できるよう、型として分離している。
// ランタイムでは使用せず、swaggerコメントの @Failure 参照専用。

// ValidationErrorResponse は入力検証エラー(HTTP 400)のドキュメント用レスポンス型。
type ValidationErrorResponse struct {
	Error ValidationErrorBody `json:"error"`
}

// ValidationErrorBody は ValidationErrorResponse のエラー本体。
type ValidationErrorBody struct {
	// Code は機械可読なエラーコード。
	Code string `json:"code" example:"invalid_request"`
	// Message は人間向けのエラーメッセージ。
	// JSON バインド失敗時は「リクエストボディが不正です」（全エンドポイント共通）、
	// フィールド検証エラー時は「タイトルは必須です」のように原因ごとの文言が入る。
	Message string `json:"message" example:"リクエストボディが不正です"`
}

// UnauthorizedErrorResponse は認証エラー(HTTP 401)のドキュメント用レスポンス型。
type UnauthorizedErrorResponse struct {
	Error UnauthorizedErrorBody `json:"error"`
}

// UnauthorizedErrorBody は UnauthorizedErrorResponse のエラー本体。
type UnauthorizedErrorBody struct {
	// Code は機械可読なエラーコード。
	Code string `json:"code" example:"unauthorized"`
	// Message は人間向けのエラーメッセージ。
	Message string `json:"message" example:"認証が必要です"`
}

// ForbiddenErrorResponse は認可エラー(HTTP 403)のドキュメント用レスポンス型。
type ForbiddenErrorResponse struct {
	Error ForbiddenErrorBody `json:"error"`
}

// ForbiddenErrorBody は ForbiddenErrorResponse のエラー本体。
type ForbiddenErrorBody struct {
	// Code は機械可読なエラーコード。
	Code string `json:"code" example:"forbidden"`
	// Message は人間向けのエラーメッセージ。
	Message string `json:"message" example:"このイベントにレポートを投稿する権限がありません"`
}

// NotFoundErrorResponse はリソース未検出エラー(HTTP 404)のドキュメント用レスポンス型。
type NotFoundErrorResponse struct {
	Error NotFoundErrorBody `json:"error"`
}

// NotFoundErrorBody は NotFoundErrorResponse のエラー本体。
type NotFoundErrorBody struct {
	// Code は機械可読なエラーコード。
	Code string `json:"code" example:"not_found"`
	// Message は人間向けのエラーメッセージ。
	Message string `json:"message" example:"リソースが見つかりません"`
}

// EventCancelledErrorResponse は取りやめ済みのイベントを参照したときのエラー(HTTP 410)のドキュメント用レスポンス型（ADR-0055）。
type EventCancelledErrorResponse struct {
	Error EventCancelledErrorBody `json:"error"`
}

// EventCancelledErrorBody は EventCancelledErrorResponse のエラー本体。
type EventCancelledErrorBody struct {
	// Code は機械可読なエラーコード。常に event_cancelled。
	Code string `json:"code" example:"event_cancelled" enums:"event_cancelled"`
	// Message は人間向けのエラーメッセージ。
	Message string `json:"message" example:"このイベントは削除されました"`
}

// ConflictErrorResponse はリソース競合エラー(HTTP 409)のドキュメント用レスポンス型。
type ConflictErrorResponse struct {
	Error ConflictErrorBody `json:"error"`
}

// ConflictErrorBody は ConflictErrorResponse のエラー本体。
type ConflictErrorBody struct {
	// Code は機械可読なエラーコード。
	Code string `json:"code" example:"conflict"`
	// Message は人間向けのエラーメッセージ。
	Message string `json:"message" example:"既に参加しています"`
}

// JoinConflictErrorResponse はイベント参加申込の競合エラー(HTTP 409)のドキュメント用レスポンス型。
//
// 参加申込は競合の原因が2種類あるため、汎用の ConflictErrorResponse ではなく
// code を enum で明示する専用型を使う。
type JoinConflictErrorResponse struct {
	Error JoinConflictErrorBody `json:"error"`
}

// JoinConflictErrorBody は JoinConflictErrorResponse のエラー本体。
type JoinConflictErrorBody struct {
	// Code は競合の原因を表す機械可読なエラーコード。
	// already_joined = ログイン中で同一プロフィールまたは同一メールアドレスの申込が既にある / capacity_full = 定員到達 /
	// deadline_passed = 申込期限経過後 / event_ended = イベント終了後 / event_cancelled = イベント取消済み。
	// 申込済みメールアドレスでの再申込は、既存申込の有無を返さないため already_joined にしない（ADR-0049）。
	Code string `json:"code" example:"already_joined" enums:"already_joined,capacity_full,deadline_passed,event_ended,event_cancelled"`
	// Message は人間向けのエラーメッセージ。
	// already_joined なら「既に参加しています」、capacity_full なら「定員に達しています」、
	// deadline_passed なら「申込期限を過ぎているため申し込めません」、
	// event_ended なら「イベントは終了しているため申し込めません」、
	// event_cancelled なら「このイベントはキャンセルされているため参加できません」。
	Message string `json:"message" example:"既に参加しています"`
}

// ConfirmJoinConflictErrorResponse は参加申込確定の競合エラー(HTTP 409)のドキュメント用レスポンス型（ADR-0049）。
type ConfirmJoinConflictErrorResponse struct {
	Error ConfirmJoinConflictErrorBody `json:"error"`
}

// ConfirmJoinConflictErrorBody は ConfirmJoinConflictErrorResponse のエラー本体。
type ConfirmJoinConflictErrorBody struct {
	// Code は競合の原因を表す機械可読なエラーコード。
	// capacity_full = 定員到達 / event_ended = イベント終了後 / event_cancelled = イベント取消済み。
	Code string `json:"code" example:"capacity_full" enums:"capacity_full,event_ended,event_cancelled"`
	// Message は人間向けのエラーメッセージ。
	Message string `json:"message" example:"定員に達しています"`
}

// AbsenceConflictErrorResponse はイベント欠席連絡の競合エラー(HTTP 409)のドキュメント用レスポンス型。
//
// 欠席連絡は競合の原因が3種類あるため、汎用の ConflictErrorResponse ではなく
// code を enum で明示する専用型を使う。
type AbsenceConflictErrorResponse struct {
	Error AbsenceConflictErrorBody `json:"error"`
}

// AbsenceConflictErrorBody は AbsenceConflictErrorResponse のエラー本体。
type AbsenceConflictErrorBody struct {
	// Code は競合の原因を表す機械可読なエラーコード。
	// before_deadline = 申込期限前 / event_ended = イベント終了済み / event_cancelled = イベント取消済み。
	Code string `json:"code" example:"before_deadline" enums:"before_deadline,event_ended,event_cancelled"`
	// Message は人間向けのエラーメッセージ。
	Message string `json:"message" example:"申込期限前に欠席連絡はできません。参加キャンセル API を利用してください"`
}

// LeaveConflictErrorResponse はイベント参加キャンセルの競合エラー(HTTP 409)のドキュメント用レスポンス型。
type LeaveConflictErrorResponse struct {
	Error LeaveConflictErrorBody `json:"error"`
}

// LeaveConflictErrorBody は LeaveConflictErrorResponse のエラー本体。
type LeaveConflictErrorBody struct {
	// Code は競合の原因を表す機械可読なエラーコード。deadline_passed = 申込期限経過後。
	Code string `json:"code" example:"deadline_passed" enums:"deadline_passed"`
	// Message は人間向けのエラーメッセージ。
	Message string `json:"message" example:"申込期限経過後の参加キャンセルは欠席連絡 API を利用してください"`
}

// GoneErrorResponse は廃止済み・無効化エンドポイントのエラー(HTTP 410)のドキュメント用レスポンス型。
type GoneErrorResponse struct {
	Error GoneErrorBody `json:"error"`
}

// GoneErrorBody は GoneErrorResponse のエラー本体。
type GoneErrorBody struct {
	// Code は機械可読なエラーコード。
	Code string `json:"code" example:"gone"`
	// Message は人間向けのエラーメッセージ。
	Message string `json:"message" example:"このエンドポイントは現在無効です。イベント参加/キャンセルは別APIを利用してください"`
}

// RequestTooLargeErrorResponse はリクエストボディ超過エラー(HTTP 413)のドキュメント用レスポンス型。
type RequestTooLargeErrorResponse struct {
	Error RequestTooLargeErrorBody `json:"error"`
}

// RequestTooLargeErrorBody は RequestTooLargeErrorResponse のエラー本体。
type RequestTooLargeErrorBody struct {
	// Code は機械可読なエラーコード。
	Code string `json:"code" example:"request_too_large"`
	// Message は人間向けのエラーメッセージ。
	Message string `json:"message" example:"リクエストボディが大きすぎます（上限1MB）"`
}

// RateLimitedErrorResponse はレート制限エラー(HTTP 429)のドキュメント用レスポンス型。
type RateLimitedErrorResponse struct {
	Error RateLimitedErrorBody `json:"error"`
}

// RateLimitedErrorBody は RateLimitedErrorResponse のエラー本体。
type RateLimitedErrorBody struct {
	// Code は機械可読なエラーコード。
	Code string `json:"code" example:"rate_limited"`
	// Message は人間向けのエラーメッセージ。
	Message string `json:"message" example:"リクエストが多すぎます。しばらくしてから再試行してください"`
}

// NotificationRateLimitedErrorResponse は一斉送信のレート制限エラー(HTTP 429)のドキュメント用レスポンス型。
type NotificationRateLimitedErrorResponse struct {
	Error NotificationRateLimitedErrorBody `json:"error"`
}

// NotificationRateLimitedErrorBody は NotificationRateLimitedErrorResponse のエラー本体。
type NotificationRateLimitedErrorBody struct {
	// Code は機械可読なエラーコード。
	// notification_limit_exceeded = 送信回数上限超過 / rate_limited = 送信基盤のレート制限。
	Code string `json:"code" example:"notification_limit_exceeded" enums:"notification_limit_exceeded,rate_limited"`
	// Message は人間向けのエラーメッセージ。
	Message string `json:"message" example:"このイベントの送信回数が上限（24時間あたり5回）に達しました。しばらく待ってから再度お試しください"`
}

// PushUnavailableErrorResponse はプッシュ通知を利用できない環境でのエラー(HTTP 503)のドキュメント用レスポンス型（ADR-0059）。
type PushUnavailableErrorResponse struct {
	Error PushUnavailableErrorBody `json:"error"`
}

// PushUnavailableErrorBody は PushUnavailableErrorResponse のエラー本体。
type PushUnavailableErrorBody struct {
	// Code は機械可読なエラーコード。常に push_unavailable。
	Code string `json:"code" example:"push_unavailable" enums:"push_unavailable"`
	// Message は人間向けのエラーメッセージ。
	Message string `json:"message" example:"この環境ではプッシュ通知を利用できません"`
}

// InternalErrorResponse はサーバー内部エラー(HTTP 500)のドキュメント用レスポンス型。
type InternalErrorResponse struct {
	Error InternalErrorBody `json:"error"`
}

// InternalErrorBody は InternalErrorResponse のエラー本体。
type InternalErrorBody struct {
	// Code は機械可読なエラーコード。
	Code string `json:"code" example:"internal_error"`
	// Message は人間向けのエラーメッセージ。
	Message string `json:"message" example:"サーバー内部でエラーが発生しました"`
}
