package repository

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/GokujyouKaisennDonnburi/NatuEve_API/internal/model"
)

// TestPublicOrderByClause は publicOrderByClause が event_date:asc だけを置き換え、
// それ以外の組み合わせは orderByClause と同じ句を返すことを検証する（ADR-0058）。
func TestPublicOrderByClause(t *testing.T) {
	tests := []struct {
		name  string
		sort  string
		order string
		want  string
	}{
		{name: "event_date:asc は終了済みを後ろに回す", sort: "event_date", order: "asc", want: publicEventOrderByClauses["event_date:asc"]},
		{name: "event_date:desc は変えない", sort: "event_date", order: "desc", want: "e.event_date DESC, e.id"},
		{name: "created_at:asc は変えない", sort: "created_at", order: "asc", want: "e.created_at ASC, e.id"},
		{name: "created_at:desc は変えない", sort: "created_at", order: "desc", want: "e.created_at DESC, e.id"},
		{name: "未知の組み合わせは created_at DESC", sort: "unknown", order: "asc", want: "e.created_at DESC, e.id"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := publicOrderByClause(tt.sort, tt.order); got != tt.want {
				t.Errorf("publicOrderByClause(%q, %q) = %q, want %q", tt.sort, tt.order, got, tt.want)
			}
		})
	}
}

// eventOrderFixture は並び順の検証用に作成したイベントの ID。
// どの並び順でも結果が一意に決まるよう、event_date はすべて異なる値にする。
type eventOrderFixture struct {
	profileID    uuid.UUID
	tagID        uuid.UUID
	upcomingNear uuid.UUID // 開催前: 開始 +1日
	upcomingFar  uuid.UUID // 開催前: 開始 +3日
	ongoing      uuid.UUID // 開催中: 開始 -3日・終了 +1日（endedRecent より前に始まる）
	endedRecent  uuid.UUID // 終了済み: 開始 -2日・終了 -1日
	endedOld     uuid.UUID // 終了済み: 開始 -30日・終了 -30日+1時間
}

// insertEventOrderFixture は並び順の検証用イベントを、作成順と並び順が一致しない順で作成する。
func insertEventOrderFixture(t *testing.T) eventOrderFixture {
	t.Helper()

	db := requireTestDB(t)
	profileID := insertTestProfile(t, db)
	tagID, _ := insertTestTag(t, db, "開催日順スコープ")

	now := time.Now()
	day := 24 * time.Hour
	insert := func(eventDate, endDate time.Time) uuid.UUID {
		id := insertTestEventWithDates(t, db, profileID, eventDate, endDate)
		linkEventTag(t, db, id, tagID)
		return id
	}

	f := eventOrderFixture{profileID: profileID, tagID: tagID}
	f.endedRecent = insert(now.Add(-2*day), now.Add(-1*day))
	f.upcomingFar = insert(now.Add(3*day), now.Add(3*day+time.Hour))
	f.ongoing = insert(now.Add(-3*day), now.Add(1*day))
	f.endedOld = insert(now.Add(-30*day), now.Add(-30*day+time.Hour))
	f.upcomingNear = insert(now.Add(1*day), now.Add(1*day+time.Hour))
	return f
}

// summaryIDs は summaries の ID を並び順のまま返す。
func summaryIDs(t *testing.T, summaries []model.EventSummary) []string {
	t.Helper()

	ids := make([]string, len(summaries))
	for i, s := range summaries {
		ids[i] = s.ID
	}
	return ids
}

// uuidStrings は ids を文字列にする。
func uuidStrings(t *testing.T, ids ...uuid.UUID) []string {
	t.Helper()

	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = id.String()
	}
	return out
}

// assertIDOrder は got が want と同じ ID を同じ順で持つことを検証する。
func assertIDOrder(t *testing.T, got, want []string) {
	t.Helper()

	if len(got) != len(want) {
		t.Fatalf("件数 = %d, want %d\ngot:  %v\nwant: %v", len(got), len(want), got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%d 番目が異なる\ngot:  %v\nwant: %v", i, got, want)
		}
	}
}

// TestEventPostgres_SearchSummaries_EventDateOrder は SearchSummaries の並び順を検証する。
// event_date:asc は終了していないイベントを event_date 昇順で先に、終了済みを event_date 降順で
// 後に並べ、ほかの並び順は変わらない（ADR-0058）。
func TestEventPostgres_SearchSummaries_EventDateOrder(t *testing.T) {
	db := requireTestDB(t)
	repo := NewEventRepository(db)
	f := insertEventOrderFixture(t)

	tests := []struct {
		name     string
		statuses []model.EventStatus
		order    string
		want     []uuid.UUID
	}{
		{
			name:  "asc: 終了していないイベントが開始日の昇順、終了済みが開始日の降順",
			order: "asc",
			want:  []uuid.UUID{f.ongoing, f.upcomingNear, f.upcomingFar, f.endedRecent, f.endedOld},
		},
		{
			name:     "asc: status と組み合わせても並び順を保つ",
			statuses: []model.EventStatus{model.EventStatusOngoing, model.EventStatusEnded},
			order:    "asc",
			want:     []uuid.UUID{f.ongoing, f.endedRecent, f.endedOld},
		},
		{
			name:  "desc: 終了済みかどうかを分けず開始日の降順",
			order: "desc",
			want:  []uuid.UUID{f.upcomingFar, f.upcomingNear, f.endedRecent, f.ongoing, f.endedOld},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			filter := model.EventSearchFilter{TagIDs: []string{f.tagID.String()}, Statuses: tt.statuses}
			got, err := repo.SearchSummaries(context.Background(), filter, "event_date", tt.order, 100, 0)
			if err != nil {
				t.Fatalf("SearchSummaries() returned error: %v", err)
			}
			assertIDOrder(t, summaryIDs(t, got), uuidStrings(t, tt.want...))
		})
	}

	t.Run("asc: ページをまたいでも終了済みが終了していないイベントより前に来ない", func(t *testing.T) {
		filter := model.EventSearchFilter{TagIDs: []string{f.tagID.String()}}
		const limit = 2
		var got []string
		for offset := 0; offset < 5; offset += limit {
			page, err := repo.SearchSummaries(context.Background(), filter, "event_date", "asc", limit, offset)
			if err != nil {
				t.Fatalf("SearchSummaries(offset=%d) returned error: %v", offset, err)
			}
			got = append(got, summaryIDs(t, page)...)
		}
		want := uuidStrings(t, f.ongoing, f.upcomingNear, f.upcomingFar, f.endedRecent, f.endedOld)
		assertIDOrder(t, got, want)
	})
}

// TestEventPostgres_ListSummaries_EventDateOrder は ListSummaries の event_date:asc で、
// 終了済みのイベントが終了していないイベントより前に来ないことを検証する（ADR-0058）。
// テスト DB にはほかのテストのイベントも残るため、結果全体の境界と fixture の相対順を見る。
func TestEventPostgres_ListSummaries_EventDateOrder(t *testing.T) {
	db := requireTestDB(t)
	repo := NewEventRepository(db)
	f := insertEventOrderFixture(t)

	total, err := repo.CountSummaries(context.Background())
	if err != nil {
		t.Fatalf("CountSummaries() returned error: %v", err)
	}
	before := time.Now()
	got, err := repo.ListSummaries(context.Background(), "event_date", "asc", total+10, 0)
	if err != nil {
		t.Fatalf("ListSummaries() returned error: %v", err)
	}
	after := time.Now()

	// クエリ実行中に終了したイベントはどちらの側にも入りうるため、境界の判定から外す。
	seenEnded := false
	for i, s := range got {
		ended := s.EndDate.Before(before)
		if !ended && s.EndDate.Before(after) {
			continue
		}
		if seenEnded && !ended {
			t.Fatalf("%d 番目の終了していないイベント %s が終了済みのイベントより後にある", i, s.ID)
		}
		seenEnded = seenEnded || ended
	}

	fixtureIDs := map[string]bool{}
	for _, id := range uuidStrings(t, f.ongoing, f.upcomingNear, f.upcomingFar, f.endedRecent, f.endedOld) {
		fixtureIDs[id] = true
	}
	var gotFixture []string
	for _, id := range summaryIDs(t, got) {
		if fixtureIDs[id] {
			gotFixture = append(gotFixture, id)
		}
	}
	assertIDOrder(t, gotFixture, uuidStrings(t, f.ongoing, f.upcomingNear, f.upcomingFar, f.endedRecent, f.endedOld))
}

// TestEventPostgres_ListMySummaries_EventDateOrder は ListMySummaries の event_date:asc が
// 終了済みかどうかを分けず event_date の昇順のままであることを検証する（ADR-0058）。
func TestEventPostgres_ListMySummaries_EventDateOrder(t *testing.T) {
	db := requireTestDB(t)
	repo := NewEventRepository(db)
	f := insertEventOrderFixture(t)

	filter := model.MyEventFilter{ProfileID: f.profileID, Kind: model.MyEventKindHosted}
	got, err := repo.ListMySummaries(context.Background(), filter, "event_date", "asc", 100, 0)
	if err != nil {
		t.Fatalf("ListMySummaries() returned error: %v", err)
	}
	want := uuidStrings(t, f.endedOld, f.ongoing, f.endedRecent, f.upcomingNear, f.upcomingFar)
	assertIDOrder(t, summaryIDs(t, got), want)
}
