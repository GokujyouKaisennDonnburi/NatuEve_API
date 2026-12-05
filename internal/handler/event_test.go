package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/GokujyouKaisennDonnburi/NatuEve_API/internal/model"
	"github.com/GokujyouKaisennDonnburi/NatuEve_API/internal/repository"
	"github.com/GokujyouKaisennDonnburi/NatuEve_API/internal/service"
)

// stubSitemapEventRepo は ListSitemapEvents だけを実装するスタブ。
// 他のメソッドは埋め込んだ nil インターフェースを経由するため、呼ばれると panic する。
type stubSitemapEventRepo struct {
	repository.EventRepository
	events []model.SitemapEvent
	err    error
}

func (s *stubSitemapEventRepo) ListSitemapEvents(context.Context, int) ([]model.SitemapEvent, error) {
	return s.events, s.err
}

func TestEventHandler_ListSitemapEvents(t *testing.T) {
	gin.SetMode(gin.TestMode)

	updatedAt := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	tests := []struct {
		name             string
		repo             *stubSitemapEventRepo
		wantStatus       int
		wantBody         string
		wantCacheControl string
	}{
		{
			name: "正常: id と updatedAt だけを返し Cache-Control を付ける",
			repo: &stubSitemapEventRepo{events: []model.SitemapEvent{
				{ID: "a1b2c3d4-e5f6-7890-abcd-ef1234567890", UpdatedAt: updatedAt},
			}},
			wantStatus:       http.StatusOK,
			wantBody:         `[{"id":"a1b2c3d4-e5f6-7890-abcd-ef1234567890","updatedAt":"2026-01-02T03:04:05Z"}]`,
			wantCacheControl: "public, max-age=3600",
		},
		{
			name:             "正常: 0件は空配列を返す",
			repo:             &stubSitemapEventRepo{events: []model.SitemapEvent{}},
			wantStatus:       http.StatusOK,
			wantBody:         `[]`,
			wantCacheControl: "public, max-age=3600",
		},
		{
			name:       "異常: 取得失敗は 500 で Cache-Control を付けない",
			repo:       &stubSitemapEventRepo{err: errors.New("db error")},
			wantStatus: http.StatusInternalServerError,
			wantBody:   `{"error":{"code":"internal_error","message":"sitemap用イベント一覧の取得に失敗しました"}}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := NewEventHandler(service.NewEventQueryService(tt.repo, ""), nil, nil, nil)
			r := gin.New()
			r.GET("/api/v1/sitemap/events", h.ListSitemapEvents)

			req := httptest.NewRequest(http.MethodGet, "/api/v1/sitemap/events", nil)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)

			if w.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", w.Code, tt.wantStatus)
			}
			if got := w.Header().Get("Cache-Control"); got != tt.wantCacheControl {
				t.Errorf("Cache-Control = %q, want %q", got, tt.wantCacheControl)
			}

			var got, want any
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
				t.Fatalf("failed to parse response body %q: %v", w.Body.String(), err)
			}
			if err := json.Unmarshal([]byte(tt.wantBody), &want); err != nil {
				t.Fatalf("failed to parse wantBody %q: %v", tt.wantBody, err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("body = %s, want %s", w.Body.String(), tt.wantBody)
			}
		})
	}
}

// stubGetByIDEventRepo は GetByID だけを実装するスタブ。
// 他のメソッドは埋め込んだ nil インターフェースを経由するため、呼ばれると panic する。
type stubGetByIDEventRepo struct {
	repository.EventRepository
	event *model.EventResponse
	err   error
}

func (s *stubGetByIDEventRepo) GetByID(context.Context, string) (*model.EventResponse, error) {
	return s.event, s.err
}

func TestEventHandler_GetByID(t *testing.T) {
	gin.SetMode(gin.TestMode)

	const eventID = "a1b2c3d4-e5f6-7890-abcd-ef1234567890"
	cancelledAt := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name       string
		repo       *stubGetByIDEventRepo
		wantStatus int
		wantBody   string // 空なら本文を比較しない
	}{
		{
			name:       "正常: 取りやめていないイベントは 200",
			repo:       &stubGetByIDEventRepo{event: &model.EventResponse{ID: eventID, Title: "観察会"}},
			wantStatus: http.StatusOK,
		},
		{
			name:       "異常: 取りやめ済みは 410 でイベントの内容を返さない",
			repo:       &stubGetByIDEventRepo{event: &model.EventResponse{ID: eventID, Title: "観察会", CancelledAt: &cancelledAt}},
			wantStatus: http.StatusGone,
			wantBody:   `{"error":{"code":"event_cancelled","message":"このイベントは削除されました"}}`,
		},
		{
			name:       "異常: 存在しないイベントは 404",
			repo:       &stubGetByIDEventRepo{err: sql.ErrNoRows},
			wantStatus: http.StatusNotFound,
			wantBody:   `{"error":{"code":"not_found","message":"イベントが見つかりません"}}`,
		},
		{
			name:       "異常: 取得失敗は 500",
			repo:       &stubGetByIDEventRepo{err: errors.New("db error")},
			wantStatus: http.StatusInternalServerError,
			wantBody:   `{"error":{"code":"internal_error","message":"イベントの取得に失敗しました"}}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := NewEventHandler(service.NewEventQueryService(tt.repo, ""), nil, nil, nil)
			r := gin.New()
			r.GET("/api/v1/events/:id", h.GetByID)

			req := httptest.NewRequest(http.MethodGet, "/api/v1/events/"+eventID, nil)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)

			if w.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d (body: %s)", w.Code, tt.wantStatus, w.Body.String())
			}
			if tt.wantBody != "" {
				assertJSONEqual(t, w.Body.Bytes(), tt.wantBody)
			}
		})
	}
}

// assertJSONEqual はレスポンス本文が want と JSON として一致することを確かめる。
func assertJSONEqual(t *testing.T, body []byte, want string) {
	t.Helper()
	var got, wantValue any
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("failed to parse response body %q: %v", body, err)
	}
	if err := json.Unmarshal([]byte(want), &wantValue); err != nil {
		t.Fatalf("failed to parse want %q: %v", want, err)
	}
	if !reflect.DeepEqual(got, wantValue) {
		t.Errorf("body = %s, want %s", body, want)
	}
}

// stubListEventRepo は一覧と検索の経路だけを実装するスタブ。検索経路に渡った filter を記録する。
// 他のメソッドは埋め込んだ nil インターフェースを経由するため、呼ばれると panic する。
type stubListEventRepo struct {
	repository.EventRepository
	summaries    []model.EventSummary
	searchCalled bool
	gotFilter    model.EventSearchFilter
}

func (s *stubListEventRepo) ListSummaries(context.Context, string, string, int, int) ([]model.EventSummary, error) {
	return s.summaries, nil
}

func (s *stubListEventRepo) CountSummaries(context.Context) (int, error) {
	return len(s.summaries), nil
}

func (s *stubListEventRepo) SearchSummaries(_ context.Context, filter model.EventSearchFilter, _, _ string, _, _ int) ([]model.EventSummary, error) {
	s.searchCalled = true
	s.gotFilter = filter
	return s.summaries, nil
}

func (s *stubListEventRepo) CountSearchSummaries(context.Context, model.EventSearchFilter) (int, error) {
	return len(s.summaries), nil
}

// TestEventHandler_List_HasReport は GET /api/v1/events の hasReport の受け付けと、
// レスポンスの各イベントに hasReport が false でも省略されずに入ることを検証する（ADR-0057）。
func TestEventHandler_List_HasReport(t *testing.T) {
	gin.SetMode(gin.TestMode)

	const wantInvalid = `{"error":{"code":"invalid_request","message":"レポートの有無(hasReport)は true のみ指定できます"}}`

	tests := []struct {
		name          string
		query         string
		wantStatus    int
		wantBody      string // 空なら本文を比較しない
		wantSearch    bool
		wantHasReport bool
	}{
		{name: "正常: 未指定は全件経路", query: "", wantStatus: http.StatusOK},
		{name: "正常: true は検索経路で HasReport が立つ", query: "?hasReport=true", wantStatus: http.StatusOK, wantSearch: true, wantHasReport: true},
		{name: "正常: 空値は未指定として全件経路", query: "?hasReport=", wantStatus: http.StatusOK},
		{name: "異常: false は 400", query: "?hasReport=false", wantStatus: http.StatusBadRequest, wantBody: wantInvalid},
		{name: "異常: 大文字表記は 400", query: "?hasReport=TRUE", wantStatus: http.StatusBadRequest, wantBody: wantInvalid},
		{name: "異常: 反復指定の2つ目の不正値も 400", query: "?hasReport=true&hasReport=x", wantStatus: http.StatusBadRequest, wantBody: wantInvalid},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &stubListEventRepo{summaries: []model.EventSummary{
				{ID: "a1b2c3d4-e5f6-7890-abcd-ef1234567890", HasReport: true},
				{ID: "b2c3d4e5-f6a7-8901-bcde-f12345678901", HasReport: false},
			}}
			h := NewEventHandler(service.NewEventQueryService(repo, ""), nil, nil, nil)
			r := gin.New()
			r.GET("/api/v1/events", h.List)

			req := httptest.NewRequest(http.MethodGet, "/api/v1/events"+tt.query, nil)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)

			if w.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d (body: %s)", w.Code, tt.wantStatus, w.Body.String())
			}
			if tt.wantBody != "" {
				assertJSONEqual(t, w.Body.Bytes(), tt.wantBody)
			}
			if w.Code != http.StatusOK {
				return
			}
			if repo.searchCalled != tt.wantSearch {
				t.Errorf("searchCalled = %v, want %v", repo.searchCalled, tt.wantSearch)
			}
			if repo.gotFilter.HasReport != tt.wantHasReport {
				t.Errorf("filter.HasReport = %v, want %v", repo.gotFilter.HasReport, tt.wantHasReport)
			}

			var body struct {
				Events []map[string]any `json:"events"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatalf("failed to parse response body: %v", err)
			}
			wantHasReports := []bool{true, false}
			if len(body.Events) != len(wantHasReports) {
				t.Fatalf("events の件数 = %d, want %d", len(body.Events), len(wantHasReports))
			}
			for i, want := range wantHasReports {
				got, ok := body.Events[i]["hasReport"]
				if !ok {
					t.Errorf("events[%d] に hasReport が無い（false でも省略しないべき）", i)
					continue
				}
				if got != want {
					t.Errorf("events[%d].hasReport = %v, want %v", i, got, want)
				}
			}
		})
	}
}
