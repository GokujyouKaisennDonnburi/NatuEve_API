package model

// DeletedUserDisplayName は削除されたアカウントの表示名・申込者名に入れる値（ADR-0061）。
const DeletedUserDisplayName = "退会したユーザー"

// DeletedEmailPrefix と DeletedEmailDomain は、匿名化で置き換えるメールアドレスの前後（ADR-0061）。
// 間に行の ID を入れて `deleted-<id>@example.invalid` の形にする。このアドレスには送信しない。
const (
	DeletedEmailPrefix = "deleted-"
	DeletedEmailDomain = "@example.invalid"
)

// UserDeletedRequest は、Supabase Auth のユーザー削除を知らせる内部エンドポイントの入力 DTO（ADR-0061）。
type UserDeletedRequest struct {
	// UserID は削除された auth.users の ID（profiles.id と同じ値）。
	UserID string `json:"user_id"`
}
