package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/GokujyouKaisennDonnburi/NatuEve_API/internal/model"
)

// AccountDeletionRepository は、削除されたアカウントの個人情報の匿名化を担う（ADR-0061）。
type AccountDeletionRepository interface {
	// Anonymize は profileID の個人情報を1トランザクションで消す。
	//
	// 対象の申込は、profile_id が一致する行と、同じメールアドレスのゲスト申込（profile_id が NULL）。
	// 同じメールアドレスの有効なプロフィールが他にある（再登録した）場合、ゲスト申込と申込メールは対象にしない。
	//   - 開催前（event_date が未来）の申込と未確定の申込: 削除する。ログイン参加には leave ログを残す
	//   - それ以外の申込: 人数を残し、名前とメールアドレスを置き換える
	//   - 本人宛ての申込メールと、本人が出した欠席連絡メールの outbox 行: 送信状態を問わず削除する
	//   - 欠席連絡の自由記述（event_participation_logs.detail）: NULL にする
	//   - push_subscriptions: 削除する
	//   - profiles: 行を残して中身を置き換え、deleted_at を入れる
	//
	// 同じ ID で何度呼んでもよい。プロフィールが無ければ ErrProfileNotFound を返す。
	Anonymize(ctx context.Context, profileID uuid.UUID) error
	// IsDeleted は profileID が匿名化済みかを返す。プロフィールが無ければ false。
	IsDeleted(ctx context.Context, profileID uuid.UUID) (bool, error)
}

type accountDeletionPostgres struct {
	db *sql.DB
}

// NewAccountDeletionRepository は *sql.DB を使う AccountDeletionRepository を生成する。
func NewAccountDeletionRepository(db *sql.DB) AccountDeletionRepository {
	return &accountDeletionPostgres{db: db}
}

// IsDeleted は profileID が匿名化済みかを返す。
func (r *accountDeletionPostgres) IsDeleted(ctx context.Context, profileID uuid.UUID) (bool, error) {
	const query = `SELECT EXISTS(SELECT 1 FROM profiles WHERE id = $1 AND deleted_at IS NOT NULL)`

	var deleted bool
	if err := r.db.QueryRowContext(ctx, query, profileID).Scan(&deleted); err != nil {
		return false, fmt.Errorf("is account deleted: %w", err)
	}
	return deleted, nil
}

// Anonymize は profileID の個人情報を1トランザクションで消す。
//
// ロックは events（ID 順に FOR UPDATE）→ profiles（FOR NO KEY UPDATE）→ event_members の順に取る。
// Join も events → profiles（FOR SHARE）の順に取るため、処理中の申込は、確定を待ってから匿名化するか、
// 匿名化の後に ErrProfileDeleted になる。
func (r *accountDeletionPostgres) Anonymize(ctx context.Context, profileID uuid.UUID) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	const selectEmail = `SELECT email FROM profiles WHERE id = $1`

	var email string
	err = tx.QueryRowContext(ctx, selectEmail, profileID).Scan(&email)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("profile %s: %w", profileID, ErrProfileNotFound)
	}
	if err != nil {
		return fmt.Errorf("select profile: %w", err)
	}

	// 同じメールアドレスの有効なプロフィールが他に無い。$1 は profileID、$2 はメールアドレス。
	const notReregistered = `NOT EXISTS (
		SELECT 1 FROM profiles p
		WHERE p.id <> $1 AND p.deleted_at IS NULL AND lower(p.email) = lower($2)
	)`

	// 他人が同じメールアドレスを入力したログイン申込（profile_id が別の値）は対象にしない。
	const ownMember = `(m.profile_id = $1 OR (
		m.profile_id IS NULL AND lower(m.mail_address) = lower($2) AND ` + notReregistered + `))`

	steps := []struct {
		name  string
		query string
		args  []any
	}{
		{
			name: "lock events",
			query: `
			SELECT e.id FROM events e
			WHERE EXISTS (SELECT 1 FROM event_members m WHERE m.event_id = e.id AND ` + ownMember + `)
			ORDER BY e.id
			FOR UPDATE`,
			args: []any{profileID, email},
		},
		{
			name:  "lock profile",
			query: `SELECT 1 FROM profiles WHERE id = $1 FOR NO KEY UPDATE`,
			args:  []any{profileID},
		},
		{
			name: "cancel upcoming applications",
			query: `
			WITH removed AS (
				DELETE FROM event_members m
				USING events e
				WHERE e.id = m.event_id
				AND ` + ownMember + `
				AND (e.event_date > now() OR m.status = 'pending')
				RETURNING m.event_id, m.profile_id
			)
			INSERT INTO event_participation_logs(event_id, profile_id, action)
			SELECT event_id, profile_id, 'leave' FROM removed WHERE profile_id IS NOT NULL`,
			args: []any{profileID, email},
		},
		{
			name: "anonymize applications",
			query: `
			UPDATE event_members m
			SET username = $3, mail_address = $4 || m.id::text || $5
			WHERE ` + ownMember,
			args: []any{
				profileID, email,
				model.DeletedUserDisplayName, model.DeletedEmailPrefix, model.DeletedEmailDomain,
			},
		},
		{
			name: "delete application mails",
			query: `
			DELETE FROM event_notification_outbox
			WHERE purpose = 'event'
			AND recipient_kind = 'email'
			AND lower(recipient_email) = lower($2)
			AND ` + notReregistered,
			args: []any{profileID, email},
		},
		{
			// 欠席連絡のログと outbox は同じトランザクションの now() で作られ、created_at が一致する。
			name: "delete absence mails",
			query: `
			DELETE FROM event_notification_outbox o
			USING event_participation_logs l
			WHERE l.profile_id = $1
			AND l.action = 'absence'
			AND o.recipient_kind = 'organizer'
			AND o.event_id = l.event_id
			AND o.created_at = l.created_at`,
			args: []any{profileID},
		},
		{
			name: "clear absence details",
			query: `
			UPDATE event_participation_logs SET detail = NULL
			WHERE profile_id = $1 AND detail IS NOT NULL`,
			args: []any{profileID},
		},
		{
			name:  "delete push subscriptions",
			query: `DELETE FROM push_subscriptions WHERE profile_id = $1`,
			args:  []any{profileID},
		},
		{
			name: "anonymize profile",
			query: `
			UPDATE profiles
			SET email        = $3 || id::text || $4,
			    display_name = $2,
			    avatar_url   = NULL,
			    description  = '',
			    deleted_at   = COALESCE(deleted_at, now()),
			    updated_at   = now()
			WHERE id = $1`,
			args: []any{
				profileID,
				model.DeletedUserDisplayName, model.DeletedEmailPrefix, model.DeletedEmailDomain,
			},
		},
	}
	for _, step := range steps {
		if _, err := tx.ExecContext(ctx, step.query, step.args...); err != nil {
			return fmt.Errorf("%s: %w", step.name, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}
	return nil
}
