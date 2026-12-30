package repository

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/GokujyouKaisennDonnburi/NatuEve_API/internal/model"
)

// insertTestEventAt は開催日時を指定してテスト用のイベントを作る。終了日時は開始の1時間後。
func insertTestEventAt(t *testing.T, db *sql.DB, ownerID uuid.UUID, eventDate time.Time) uuid.UUID {
	t.Helper()

	eventID := insertTestEvent(t, db, ownerID)
	mustExec(t, db, `UPDATE events SET event_date = $2, end_date = $3 WHERE id = $1`,
		eventID, eventDate, eventDate.Add(time.Hour))
	return eventID
}

// insertTestMemberRow は event_members の行を作る。profileID が Invalid ならゲスト申込。
func insertTestMemberRow(t *testing.T, db *sql.DB, eventID uuid.UUID, profileID uuid.NullUUID, mail, status string) uuid.UUID {
	t.Helper()

	id := uuid.New()
	var tokenHash, expires any
	if status == model.EventMemberStatusPending {
		tokenHash, expires = id.String(), time.Now().Add(time.Hour)
	}
	mustExec(t, db, `
		INSERT INTO event_members(id, event_id, profile_id, username, mail_address, party_size, status,
			confirmation_token_hash, confirmation_token_expires_at)
		VALUES($1, $2, $3, '本名太郎', $4, 3, $5, $6, $7)`,
		id, eventID, profileID, mail, status, tokenHash, expires)
	return id
}

func mustExec(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()

	if _, err := db.ExecContext(context.Background(), query, args...); err != nil {
		t.Fatalf("exec %q: %v", query, err)
	}
}

// countRows は SELECT COUNT(*) の結果を返す。
func countRows(t *testing.T, db *sql.DB, query string, args ...any) int {
	t.Helper()

	var n int
	if err := db.QueryRowContext(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatalf("count %q: %v", query, err)
	}
	return n
}

func TestAccountDeletionAnonymize(t *testing.T) {
	db := requireTestDB(t)
	repo := NewAccountDeletionRepository(db)
	joinRepo := NewEventJoinRepository(db)
	eventRepo := NewEventRepository(db)
	ctx := context.Background()

	owner := insertTestProfile(t, db)
	user := insertTestProfile(t, db)
	other := insertTestProfile(t, db)
	userMail := user.String() + "@example.com"
	mustExec(t, db, `UPDATE profiles SET display_name = '本名太郎', avatar_url = 'https://example.com/a.png', description = '自己紹介' WHERE id = $1`, user)
	asUser := uuid.NullUUID{UUID: user, Valid: true}
	guest := uuid.NullUUID{}

	now := time.Now()
	ended := insertTestEventAt(t, db, owner, now.Add(-48*time.Hour))
	ongoing := insertTestEventAt(t, db, owner, now.Add(-30*time.Minute))
	upcoming := insertTestEventAt(t, db, owner, now.Add(48*time.Hour))
	upcomingGuest := insertTestEventAt(t, db, owner, now.Add(48*time.Hour))
	endedGuest := insertTestEventAt(t, db, owner, now.Add(-48*time.Hour))
	endedPending := insertTestEventAt(t, db, owner, now.Add(-48*time.Hour))
	otherEvent := insertTestEventAt(t, db, owner, now.Add(48*time.Hour))
	absent := insertTestEventAt(t, db, owner, now.Add(48*time.Hour))
	hosted := insertTestEventAt(t, db, user, now.Add(48*time.Hour))

	const confirmed, pending = model.EventMemberStatusConfirmed, model.EventMemberStatusPending
	endedRow := insertTestMemberRow(t, db, ended, asUser, userMail, confirmed)
	ongoingRow := insertTestMemberRow(t, db, ongoing, asUser, "another-"+userMail, confirmed)
	upcomingRow := insertTestMemberRow(t, db, upcoming, asUser, userMail, confirmed)
	upcomingGuestRow := insertTestMemberRow(t, db, upcomingGuest, guest, "  "+userMail, confirmed)
	mustExec(t, db, `UPDATE event_members SET mail_address = upper($2) WHERE id = $1`, upcomingGuestRow, userMail)
	endedGuestRow := insertTestMemberRow(t, db, endedGuest, guest, userMail, confirmed)
	endedPendingRow := insertTestMemberRow(t, db, endedPending, guest, userMail, pending)
	// 他人が、削除される人のメールアドレスを入力して申し込んだ行。
	otherRow := insertTestMemberRow(t, db, otherEvent, uuid.NullUUID{UUID: other, Valid: true}, userMail, confirmed)
	// 他人の申込は、同じイベントでも変わらない。
	otherEndedRow := insertTestMemberRow(t, db, ended, uuid.NullUUID{UUID: other, Valid: true}, "other@example.com", confirmed)

	// 欠席連絡（本文に名前が入る）と、別の人の欠席連絡。
	insertTestMemberRow(t, db, absent, asUser, userMail, confirmed)
	if _, err := joinRepo.Absence(ctx, absent, user, "illness", "本名太郎です", "欠席", "参加者名：本名太郎"); err != nil {
		t.Fatalf("absence: %v", err)
	}
	insertTestMemberRow(t, db, absent, uuid.NullUUID{UUID: other, Valid: true}, "other@example.com", confirmed)
	if _, err := joinRepo.Absence(ctx, absent, other, "", "他人の詳細", "欠席", "参加者名：他人"); err != nil {
		t.Fatalf("absence by other: %v", err)
	}

	// 申込メールの outbox（送信済み・送信待ち）と、別の宛先・参加者全員宛ての outbox。
	const insertMail = `INSERT INTO event_notification_outbox(event_id, recipient_kind, recipient_email, subject, body, status) VALUES($1, $2, $3, 's', 'b', $4)`
	mustExec(t, db, insertMail, upcomingGuest, "email", userMail, "pending")
	mustExec(t, db, insertMail, upcomingGuest, "email", userMail, "sent")
	mustExec(t, db, insertMail, upcomingGuest, "email", "other@example.com", "pending")
	mustExec(t, db, insertMail, upcomingGuest, "members", nil, "pending")

	mustExec(t, db, `INSERT INTO push_subscriptions(profile_id, endpoint, p256dh, auth) VALUES($1, $2, 'p', 'a'), ($3, $4, 'p', 'a')`,
		user, "https://fcm.googleapis.com/"+user.String(), other, "https://fcm.googleapis.com/"+other.String())
	cleanupTestPushSubscription(t, db, "https://fcm.googleapis.com/"+other.String())

	// 2 回呼んでも結果は同じ。
	for i := range 2 {
		if err := repo.Anonymize(ctx, user); err != nil {
			t.Fatalf("Anonymize() %d 回目: %v", i+1, err)
		}
	}

	t.Run("profiles は行が残り、個人情報が置き換わる", func(t *testing.T) {
		p, err := NewProfileRepository(db).GetByID(ctx, user.String())
		if err != nil {
			t.Fatalf("GetByID: %v", err)
		}
		if p.DisplayName != "退会したユーザー" || p.AvatarURL != "" || p.Description != "" ||
			p.Email != "deleted-"+user.String()+"@example.invalid" {
			t.Errorf("profile = %+v", p)
		}
	})

	t.Run("申込は、開催前と未確定が消え、それ以外は人数を残して匿名になる", func(t *testing.T) {
		tests := []struct {
			name     string
			id       uuid.UUID
			wantGone bool
			wantName string
			wantMail string
		}{
			{name: "終了", id: endedRow, wantName: "退会したユーザー", wantMail: "deleted-" + endedRow.String() + "@example.invalid"},
			{name: "開催中・別のメールアドレス", id: ongoingRow, wantName: "退会したユーザー", wantMail: "deleted-" + ongoingRow.String() + "@example.invalid"},
			{name: "開催前", id: upcomingRow, wantGone: true},
			{name: "開催前のゲスト（大文字違い）", id: upcomingGuestRow, wantGone: true},
			{name: "終了したゲスト", id: endedGuestRow, wantName: "退会したユーザー", wantMail: "deleted-" + endedGuestRow.String() + "@example.invalid"},
			{name: "終了した未確定", id: endedPendingRow, wantGone: true},
			{name: "他人が同じメールアドレスで申込", id: otherRow, wantName: "本名太郎", wantMail: userMail},
			{name: "同じイベントの他人", id: otherEndedRow, wantName: "本名太郎", wantMail: "other@example.com"},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				var (
					name, mail string
					partySize  int
				)
				err := db.QueryRowContext(ctx, `SELECT username, mail_address, party_size FROM event_members WHERE id = $1`, tt.id).
					Scan(&name, &mail, &partySize)
				if tt.wantGone {
					if !errors.Is(err, sql.ErrNoRows) {
						t.Fatalf("行が残っている: name=%q mail=%q err=%v", name, mail, err)
					}
					return
				}
				if err != nil {
					t.Fatalf("select: %v", err)
				}
				if name != tt.wantName || mail != tt.wantMail || partySize != 3 {
					t.Errorf("name=%q mail=%q party_size=%d, want %q %q 3", name, mail, partySize, tt.wantName, tt.wantMail)
				}
			})
		}
	})

	t.Run("取り消したログイン参加には leave ログが 1 件だけ残る", func(t *testing.T) {
		const q = `SELECT COUNT(*) FROM event_participation_logs WHERE event_id = $1 AND profile_id = $2 AND action = 'leave'`
		if got := countRows(t, db, q, upcoming, user); got != 1 {
			t.Errorf("開催前の leave ログ = %d, want 1", got)
		}
		if got := countRows(t, db, q, ended, user); got != 0 {
			t.Errorf("終了したイベントの leave ログ = %d, want 0", got)
		}
	})

	t.Run("欠席連絡は、本人のメールと詳細だけが消える", func(t *testing.T) {
		if got := countRows(t, db, `SELECT COUNT(*) FROM event_notification_outbox WHERE event_id = $1 AND body LIKE '%本名太郎%'`, absent); got != 0 {
			t.Errorf("本人の欠席連絡メール = %d, want 0", got)
		}
		if got := countRows(t, db, `SELECT COUNT(*) FROM event_notification_outbox WHERE event_id = $1 AND body LIKE '%他人%'`, absent); got != 1 {
			t.Errorf("他人の欠席連絡メール = %d, want 1", got)
		}
		if got := countRows(t, db, `SELECT COUNT(*) FROM event_participation_logs WHERE profile_id = $1 AND detail IS NOT NULL`, user); got != 0 {
			t.Errorf("本人の欠席の詳細 = %d, want 0", got)
		}
		if got := countRows(t, db, `SELECT COUNT(*) FROM event_participation_logs WHERE profile_id = $1 AND detail = '他人の詳細'`, other); got != 1 {
			t.Errorf("他人の欠席の詳細 = %d, want 1", got)
		}
	})

	t.Run("本人宛ての申込メールだけが outbox から消える", func(t *testing.T) {
		if got := countRows(t, db, `SELECT COUNT(*) FROM event_notification_outbox WHERE lower(recipient_email) = lower($1)`, userMail); got != 0 {
			t.Errorf("本人宛て = %d, want 0", got)
		}
		if got := countOutboxRowsForEvent(t, db, upcomingGuest); got != 2 {
			t.Errorf("残りの outbox = %d, want 2（別の宛先と参加者全員宛て）", got)
		}
	})

	t.Run("プッシュ通知の登録は本人の分だけが消える", func(t *testing.T) {
		const q = `SELECT COUNT(*) FROM push_subscriptions WHERE profile_id = $1`
		if got := countRows(t, db, q, user); got != 0 {
			t.Errorf("本人 = %d, want 0", got)
		}
		if got := countRows(t, db, q, other); got != 1 {
			t.Errorf("他人 = %d, want 1", got)
		}
	})

	t.Run("一斉送信と主催者宛てのメールの宛先にならない", func(t *testing.T) {
		recipients, err := joinRepo.ListRecipients(ctx, ended)
		if err != nil {
			t.Fatalf("ListRecipients: %v", err)
		}
		if len(recipients) != 1 || recipients[0].MailAddress != "other@example.com" {
			t.Errorf("recipients = %+v, want other@example.com のみ", recipients)
		}
		if _, err := eventRepo.GetOrganizerEmail(ctx, hosted); !errors.Is(err, ErrOrganizerDeleted) {
			t.Errorf("GetOrganizerEmail() error = %v, want ErrOrganizerDeleted", err)
		}
	})

	t.Run("主催したイベントは残り、主催者名が置き換わる", func(t *testing.T) {
		got, err := eventRepo.GetByID(ctx, hosted.String())
		if err != nil {
			t.Fatalf("GetByID: %v", err)
		}
		if got.Profile.DisplayName != "退会したユーザー" {
			t.Errorf("profile = %+v", got.Profile)
		}
	})

	t.Run("期限内の JWT でログインしても編集しても書き戻らない", func(t *testing.T) {
		profiles := NewProfileRepository(db)
		p := &model.Profile{ID: user.String(), Email: userMail, DisplayName: "本名太郎"}
		if err := profiles.Upsert(ctx, p); !errors.Is(err, ErrProfileDeleted) {
			t.Errorf("Upsert() error = %v, want ErrProfileDeleted", err)
		}
		if err := profiles.Update(ctx, p); !errors.Is(err, ErrProfileNotFound) {
			t.Errorf("Update() error = %v, want ErrProfileNotFound", err)
		}
		if got := countRows(t, db, `SELECT COUNT(*) FROM profiles WHERE id = $1 AND (email = $2 OR display_name = '本名太郎')`, user, userMail); got != 0 {
			t.Error("個人情報が書き戻された")
		}
	})
}

func TestAccountDeletionIsDeleted(t *testing.T) {
	db := requireTestDB(t)
	repo := NewAccountDeletionRepository(db)
	ctx := context.Background()

	active := insertTestProfile(t, db)
	deleted := insertTestProfile(t, db)
	if err := repo.Anonymize(ctx, deleted); err != nil {
		t.Fatalf("Anonymize: %v", err)
	}
	missing := uuid.New()
	if err := repo.Anonymize(ctx, missing); !errors.Is(err, ErrProfileNotFound) {
		t.Errorf("Anonymize(プロフィールなし) error = %v, want ErrProfileNotFound", err)
	}

	tests := []struct {
		name string
		id   uuid.UUID
		want bool
	}{
		{name: "有効", id: active},
		{name: "匿名化済み", id: deleted, want: true},
		{name: "プロフィールなし", id: missing},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := repo.IsDeleted(ctx, tt.id)
			if err != nil || got != tt.want {
				t.Errorf("IsDeleted() = %v, %v, want %v", got, err, tt.want)
			}
		})
	}
}

// TestAccountDeletionReregistered は、同じメールアドレスで再登録した人の申込を、
// 古いアカウントの匿名化で消さないことを検証する（ADR-0061）。
func TestAccountDeletionReregistered(t *testing.T) {
	db := requireTestDB(t)
	ctx := context.Background()
	repo := NewAccountDeletionRepository(db)

	tests := []struct {
		name       string
		newDeleted bool // 再登録したアカウントも匿名化済みか
		wantRows   int
	}{
		{name: "再登録したアカウントが有効なら残す", wantRows: 1},
		{name: "再登録したアカウントも削除済みなら消す", newDeleted: true, wantRows: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			owner := insertTestProfile(t, db)
			oldID := insertTestProfile(t, db)
			newID := insertTestProfile(t, db)
			mail := oldID.String() + "@example.com"
			mustExec(t, db, `UPDATE profiles SET email = upper($2) WHERE id = $1`, newID, mail)
			if tt.newDeleted {
				mustExec(t, db, `UPDATE profiles SET deleted_at = now() WHERE id = $1`, newID)
			}
			eventID := insertTestEventAt(t, db, owner, time.Now().Add(48*time.Hour))
			insertTestMemberRow(t, db, eventID, uuid.NullUUID{}, mail, model.EventMemberStatusConfirmed)
			mustExec(t, db, `INSERT INTO event_notification_outbox(event_id, recipient_kind, recipient_email, subject, body) VALUES($1, 'email', $2, 's', 'b')`, eventID, mail)

			if err := repo.Anonymize(ctx, oldID); err != nil {
				t.Fatalf("Anonymize: %v", err)
			}
			if got := countRows(t, db, `SELECT COUNT(*) FROM event_members WHERE event_id = $1`, eventID); got != tt.wantRows {
				t.Errorf("ゲスト申込 = %d, want %d", got, tt.wantRows)
			}
			if got := countOutboxRowsForEvent(t, db, eventID); got != tt.wantRows {
				t.Errorf("申込メール = %d, want %d", got, tt.wantRows)
			}
		})
	}
}

// TestAccountDeletionDuringJoin は、events のロック待ちの間に匿名化された申込が登録されないことを検証する（ADR-0061）。
func TestAccountDeletionDuringJoin(t *testing.T) {
	db := requireTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	owner := insertTestProfile(t, db)
	user := insertTestProfile(t, db)
	eventID := insertTestEventAt(t, db, owner, time.Now().Add(48*time.Hour))

	blocker, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = blocker.Rollback() }()
	if _, err := blocker.ExecContext(ctx, `SELECT 1 FROM events WHERE id = $1 FOR UPDATE`, eventID); err != nil {
		t.Fatalf("lock event: %v", err)
	}

	joined := make(chan error, 1)
	go func() {
		_, err := NewEventJoinRepository(db).Join(ctx, &model.EventMember{
			EventID: eventID, ProfileID: uuid.NullUUID{UUID: user, Valid: true},
			Username: "本名太郎", MailAddress: user.String() + "@example.com",
			PartySize: 1, Status: model.EventMemberStatusConfirmed,
		}, model.JoinNotification{})
		joined <- err
	}()

	if err := NewAccountDeletionRepository(db).Anonymize(ctx, user); err != nil {
		t.Fatalf("Anonymize: %v", err)
	}
	if err := blocker.Rollback(); err != nil {
		t.Fatalf("release event: %v", err)
	}
	if err := <-joined; !errors.Is(err, ErrProfileDeleted) {
		t.Errorf("Join() error = %v, want ErrProfileDeleted", err)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM event_members WHERE event_id = $1`, eventID); got != 0 {
		t.Errorf("申込 = %d, want 0", got)
	}
}
