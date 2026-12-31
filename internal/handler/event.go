package handler

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/GokujyouKaisennDonnburi/NatuEve_API/internal/middleware"
	"github.com/GokujyouKaisennDonnburi/NatuEve_API/internal/model"
	"github.com/GokujyouKaisennDonnburi/NatuEve_API/internal/repository"
	"github.com/GokujyouKaisennDonnburi/NatuEve_API/internal/service"
)

// EventHandler はイベント系のエンドポイントを担当する。
type EventHandler struct {
	querySvc   *service.EventQueryService
	cmdSvc     *service.EventCommandService
	profileSvc *service.ProfileService
	joinSvc    eventJoinService
}

// NewEventHandler は EventHandler を生成する。
func NewEventHandler(
	querySvc *service.EventQueryService,
	cmdSvc *service.EventCommandService,
	profileSvc *service.ProfileService,
	joinSvc eventJoinService,
) *EventHandler {
	return &EventHandler{
		querySvc:   querySvc,
		cmdSvc:     cmdSvc,
		profileSvc: profileSvc,
		joinSvc:    joinSvc,
	}

}

// List godoc
//
//	@Summary		イベント一覧取得
//	@Description	公開イベントを指定ソート順で返す。認証不要。
//	@Description	取りやめ済みのイベントは返さず、totalCount にも数えない。取りやめ済みのイベントの詳細（GET /api/v1/events/{id}）とレポートは 410 Gone（event_cancelled）を返す。
//	@Description	sort は "created_at"(デフォルト) / "event_date" のみ許可。不正値はデフォルトに戻す。
//	@Description	order は "desc"(デフォルト) / "asc" のみ許可。不正値はデフォルトに戻す。
//	@Description	sort=event_date&order=asc は、終了していないイベント（end_date >= now()）を event_date の昇順で先に、
//	@Description	終了済みのイベント（end_date < now()）を event_date の降順で後に並べ、この順で limit / offset を適用する。
//	@Description	sort=event_date&order=desc は終了済みかどうかを分けず event_date の降順で並べる。同じ値は id で並べる。
//	@Description	prifileはProfileSummaryを返す。
//	@Description	q は検索キーワード。反復指定で AND 検索になる（例: ?q=桜&q=東京）。各語はタイトル/イベント詳細/
//	@Description	主催者名/地域名/持ち物を横断して部分一致で判定し、全語に一致するイベントを返す。未指定なら全件（最大10語）。
//	@Description	照合は大文字小文字を無視し、半角/全角も同一視する（NFKC正規化。全角数字↔半角数字・全角英字↔半角英字・半角カナ↔全角カナ）。
//	@Description	tagId はタグでの絞り込み。反復指定は OR 検索になる（例: ?tagId=A&tagId=B なら A または B が付いたイベント）。
//	@Description	q と同時に指定した場合は AND（キーワード条件かつタグ条件）で絞り込む。
//	@Description	UUID 形式でない値・21件以上の指定は 400 を返す（値が空の tagId は未指定として無視する）。
//	@Description	status は開催状況での絞り込み。反復指定は OR 検索になる（例: ?status=upcoming&status=ongoing）。
//	@Description	値は upcoming(開催前: event_date > now())・ongoing(開催中: event_date <= now() かつ
//	@Description	end_date >= now())・ended(開催後: end_date < now()) の3値で、排他かつ網羅（どのイベントも必ず1つに該当）。
//	@Description	q・tagId と同時に指定した場合は AND で絞り込む。許可値以外（大文字表記等）は 400 を返す
//	@Description	（値が空の status は未指定として無視する）。status は開催状況（時間軸）のみを表す。
//	@Description	location は地域での絞り込み。反復指定は OR 検索になる（例: ?location=東京都&location=神奈川県）。
//	@Description	q が5項目（タイトル/詳細/主催者名/地域名/持ち物）を横断するのに対し、location は地域名のみを
//	@Description	対象に部分一致で判定する。q・tagId・status と同時に指定した場合は AND で絞り込む。
//	@Description	照合は大文字小文字を無視し、半角/全角も同一視する（NFKC正規化。q と同じ規則）。
//	@Description	重複指定は1件として扱い、重複除去後の件数が201件以上、または1件あたり256文字以上の指定は
//	@Description	400 を返す（値が空の location は未指定として無視する）。
//	@Description	location に送る値は正式名称で指定する。都道府県は"京都府"/"東京都"のように正式名称、
//	@Description	市区町村は"兵庫県神戸市"のように都道府県名を前置した形で送る。部分一致のため"京都"のような
//	@Description	略称を送ると"東京都"に部分一致してしまう（"東京都"が"京都"を含むため）。"府中市"のように
//	@Description	複数県に同名の市区町村が存在するため、都道府県名の前置が必要になる。サーバー側では
//	@Description	値の形式を検証しない。
//	@Description	推奨: 階層UIで親（都道府県）を全選択した場合は親のみを送るとよい。部分一致のため
//	@Description	"兵庫県"1件で配下の市区町村をすべてカバーできる。全選択の場合は location 自体を
//	@Description	省略する方が速い。これは推奨であり必須ではない。
//	@Description	hasReport=true はレポートが投稿されているイベントだけに絞り込む。q・tagId・status・location と
//	@Description	同時に指定した場合は AND で絞り込む。受け付ける値は前後の空白を除いて true と完全一致するもののみで、false・TRUE・1 等は
//	@Description	400 を返す（値が空の hasReport は未指定として無視する）。レポートの有無で絞り込まないときは
//	@Description	hasReport=false を送らず、パラメータ自体を省略する。
//	@Description	各イベントの hasReport はレポートの有無を表し、false のときも省略しない。
//	@Description	同一 IP から平均 2回/秒・バースト30回を超えると 429 を返す。
//	@Tags			event
//	@Produce		json
//	@Param			q			query		[]string	false	"検索キーワード(反復指定でAND検索。各語を5項目横断・部分一致・大小無視。最大10件)"	collectionFormat(multi)
//	@Param			tagId		query		[]string	false	"絞り込むタグID(UUID。反復指定でOR検索。最大20件)"	collectionFormat(multi)
//	@Param			status		query		[]string	false	"開催状況(upcoming|ongoing|ended。反復指定でOR検索)"	collectionFormat(multi)
//	@Param			location	query		[]string	false	"絞り込む地域(location への部分一致。反復指定でOR検索。最大200件・1件255文字以内)"	collectionFormat(multi)
//	@Param			hasReport	query		string	false	"レポートのあるイベントだけに絞り込む(true のみ指定可。省略時は絞り込まない)"	Enums(true)
//	@Param			sort		query		string	false	"ソートカラム(created_at|event_date, default: created_at)"
//	@Param			order		query		string	false	"ソート順(asc|desc, default: desc)"
//	@Param			limit		query		int		false	"取得件数(default 20, 最大 100)"
//	@Param			offset		query		int		false	"取得開始位置(default 0)"
//	@Success		200			{object}	model.EventListResponse
//	@Failure		400		{object}	model.ValidationErrorResponse
//	@Failure		429		{object}	model.RateLimitedErrorResponse
//	@Failure		500		{object}	model.InternalErrorResponse
//	@Router			/api/v1/events [get]
func (h *EventHandler) List(c *gin.Context) {
	// クエリパラメータを取得する（sort/order/limit/offset の不正値は service 層で安全側に丸める）。
	// q は反復クエリ(?q=a&q=b)で複数受け取り AND 検索する（正規化は service 層）。
	// tagId・status・location も反復クエリで複数受け取るが、こちらは OR 検索。不正値・件数超過は
	// 400 になる（ADR-0020、status は ADR-0027、location は ADR-0028、上限値は ADR-0030）。
	// hasReport は true だけを受け付ける。QueryArray で受け取り、反復指定のすべての値を service 層が
	// 検証する（ADR-0057）。
	keywords := c.QueryArray("q")
	tagIDs := c.QueryArray("tagId")
	statuses := c.QueryArray("status")
	locations := c.QueryArray("location")
	hasReports := c.QueryArray("hasReport")
	sort := c.Query("sort")
	order := c.Query("order")
	limit := queryInt(c, "limit", 0)
	offset := queryInt(c, "offset", 0)

	resp, err := h.querySvc.List(c.Request.Context(), keywords, tagIDs, statuses, locations, hasReports, sort, order, limit, offset)
	if err != nil {
		var ve *service.ValidationError
		if errors.As(err, &ve) {
			c.JSON(http.StatusBadRequest, model.NewErrorResponse(validationCode(ve), ve.Message))
			return
		}
		c.JSON(http.StatusInternalServerError, model.NewErrorResponse("internal_error", "イベント一覧の取得に失敗しました"))
		return
	}

	c.JSON(http.StatusOK, resp)
}

// Create godoc
//
//	@Summary		イベント投稿
//	@Description	認証済みユーザーが新規イベントを投稿する。
//	@Tags			event
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			body	body		model.CreateEventRequest	true	"イベント投稿リクエスト"
//	@Success		201		{object}	model.CreateEventResponse
//	@Failure		400		{object}	model.ValidationErrorResponse
//	@Failure		401		{object}	model.UnauthorizedErrorResponse
//	@Failure		413		{object}	model.RequestTooLargeErrorResponse
//	@Failure		500		{object}	model.InternalErrorResponse
//	@Router			/api/v1/events [post]
func (h *EventHandler) Create(c *gin.Context) {
	authUser, ok := middleware.AuthFromContext(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, model.NewErrorResponse("unauthorized", "認証が必要です"))
		return
	}

	// プロフィールの存在を保証する（events.profile_id FK 対応）。
	_, err := h.profileSvc.GetOrCreate(c.Request.Context(), service.AuthenticatedUser{
		ID:          authUser.ID,
		Email:       authUser.Email,
		DisplayName: authUser.DisplayName,
		AvatarURL:   authUser.AvatarURL,
	})
	if err != nil {
		if writeAccountDeleted(c, err) {
			return
		}
		c.JSON(http.StatusInternalServerError, model.NewErrorResponse("internal_error", "プロフィールの取得に失敗しました"))
		return
	}

	var req model.CreateEventRequest
	if !bindJSON(c, &req) {
		return
	}

	resp, err := h.cmdSvc.Create(c.Request.Context(), authUser.ID, req)
	if err != nil {
		var ve *service.ValidationError
		if errors.As(err, &ve) {
			c.JSON(http.StatusBadRequest, model.NewErrorResponse(validationCode(ve), ve.Message))
			return
		}
		c.JSON(http.StatusInternalServerError, model.NewErrorResponse("internal_error", "イベントの作成に失敗しました"))
		return
	}

	c.JSON(http.StatusCreated, resp)
}

// Cancel godoc
//
//	@Summary		イベントの取りやめ（キャンセル）
//	@Description	イベント主催者がイベントを開催取りやめにする。主催者のみ実行可能。
//	@Description	非冪等: 参加者へ送る通知メールの件名・本文は任意で受け取り、省略時は
//	@Description	サーバーが既定文面を補ったうえで、キャンセル確定と同一トランザクションで
//	@Description	通知を outbox に予約する（バックグラウンドワーカーが個別送信する）。
//	@Description	既にキャンセル済みのイベントに対する呼び出しは 409 を返す。
//	@Tags			event
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id		path		string					true	"イベントID"
//	@Param			body	body		model.CancelEventRequest	true	"キャンセル通知リクエスト"
//	@Success		200		{object}	model.CancelEventResponse
//	@Failure		400		{object}	model.ValidationErrorResponse
//	@Failure		401		{object}	model.UnauthorizedErrorResponse
//	@Failure		403		{object}	model.ForbiddenErrorResponse
//	@Failure		409		{object}	model.ConflictErrorResponse	"already_cancelled: このイベントは既にキャンセルされています"
//	@Failure		500		{object}	model.InternalErrorResponse
//	@Router			/api/v1/events/{id}/cancel [post]
func (h *EventHandler) Cancel(c *gin.Context) {
	authUser, ok := middleware.AuthFromContext(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, model.NewErrorResponse("unauthorized", "認証が必要です"))
		return
	}

	eventID := c.Param("id")
	if eventID == "" {
		c.JSON(http.StatusBadRequest, model.NewErrorResponse("invalid_request", "id is required"))
		return
	}

	var req model.CancelEventRequest
	if !bindJSON(c, &req) {
		return
	}

	resp, err := h.cmdSvc.Cancel(c.Request.Context(), authUser.ID, eventID, req)
	if err != nil {
		var ve *service.ValidationError
		if errors.As(err, &ve) {
			c.JSON(http.StatusBadRequest, model.NewErrorResponse(validationCode(ve), ve.Message))
			return
		}

		var fe *service.ForbiddenError
		if errors.As(err, &fe) {
			c.JSON(http.StatusForbidden, model.NewErrorResponse("forbidden", fe.Message))
			return
		}

		if errors.Is(err, repository.ErrEventAlreadyCancelled) {
			c.JSON(http.StatusConflict, model.NewErrorResponse("already_cancelled", "このイベントは既にキャンセルされています"))
			return
		}

		slog.Error("イベントのキャンセルに失敗しました",
			slog.String("event_id", eventID),
			slog.Any("error", err),
		)
		c.JSON(http.StatusInternalServerError, model.NewErrorResponse("internal_error", "イベントのキャンセルに失敗しました"))
		return
	}

	c.JSON(http.StatusOK, resp)
}

// queryInt はクエリパラメータを int に変換する。変換できない場合は defaultVal を返す。
func queryInt(c *gin.Context, key string, defaultVal int) int {
	raw := c.Query(key)
	if raw == "" {
		return defaultVal
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return defaultVal
	}
	return v
}

// GetByID godoc
//
//	@Summary		イベント詳細取得
//	@Description	指定されたイベントIDの詳細情報を取得する。
//	@Description	取りやめ済みのイベントは 410 Gone（event_cancelled）を返す。主催者本人のリクエストでも同じ。
//	@Description	410 の本文にはイベントのタイトルや取りやめ日時を含めない。
//	@Description	200 の cancelledAt は常に省略される。
//	@Description	participantCount は現在申込中の参加人数の合計で、定員未設定（capacity=0）でも返す。
//	@Description	未確定（pending）の申込は含まない。
//	@Description	定員がある場合の残り人数は capacity - participantCount で算出する。
//	@Tags			event
//	@Produce		json
//	@Param			id	path	string	true	"イベントID"
//	@Success		200	{object}	model.EventResponse
//	@Failure		404	{object}	model.NotFoundErrorResponse
//	@Failure		410	{object}	model.EventCancelledErrorResponse
//	@Failure		500	{object}	model.InternalErrorResponse
//	@Router			/api/v1/events/{id} [get]
func (h *EventHandler) GetByID(c *gin.Context) {
	id := c.Param("id")
	if id == "" {
		c.JSON(http.StatusBadRequest, model.NewErrorResponse(
			"invalid_request",
			"id is required",
		))
		return
	}

	event, err := h.querySvc.GetByID(c.Request.Context(), id)
	if err != nil {
		if errors.Is(err, service.ErrEventNotFound) {
			c.JSON(http.StatusNotFound, model.NewErrorResponse("not_found", "イベントが見つかりません"))
			return
		}
		if errors.Is(err, service.ErrEventCancelled) {
			c.JSON(http.StatusGone, model.NewErrorResponse("event_cancelled", "このイベントは削除されました"))
			return
		}
		c.JSON(http.StatusInternalServerError, model.NewErrorResponse(
			"internal_error",
			"イベントの取得に失敗しました",
		))
		return
	}

	c.JSON(http.StatusOK, event)
}

// ListMine godoc
//
//	@Summary		マイページのイベント一覧取得
//	@Description	認証済みユーザー自身のイベントを種別ごとに返す。
//	@Description	type は必須。"hosted"(主催したイベント) / "applied"(申し込み中イベント) /
//	@Description	"attended"(参加済みイベント) のいずれかで、未指定・不正値は 400 を返す。
//	@Description	hosted は自分が投稿したイベント全件（過去を含む）。
//	@Description	取りやめ済みのイベントはどの種別にも含めず、counts と totalCount にも数えない。
//	@Description	applied は申込済みでイベント終了日時(endDate)が未到来のもの、attended は終了日時を過ぎたもの。
//	@Description	参加をキャンセル(leave)したイベントと、ログインせずに申し込んだイベントは applied / attended に含まれない。
//	@Description	counts には3種別すべての件数を常に含める（タブのバッジ表示用）。totalCount は type に対応する件数。
//	@Description	events の各要素は GET /api/v1/events と同じ EventSummary。
//	@Description	sort は "created_at"(デフォルト) / "event_date" のみ許可。不正値はデフォルトに戻す。
//	@Description	order は "desc"(デフォルト) / "asc" のみ許可。不正値はデフォルトに戻す。
//	@Tags			user
//	@Produce		json
//	@Security		BearerAuth
//	@Param			type	query		string	true	"取得する種別(hosted|applied|attended)"
//	@Param			sort	query		string	false	"ソートカラム(created_at|event_date, default: created_at)"
//	@Param			order	query		string	false	"ソート順(asc|desc, default: desc)"
//	@Param			limit	query		int		false	"取得件数(default 20, 最大 100)"
//	@Param			offset	query		int		false	"取得開始位置(default 0)"
//	@Success		200		{object}	model.MyEventListResponse
//	@Failure		400		{object}	model.ValidationErrorResponse
//	@Failure		401		{object}	model.UnauthorizedErrorResponse
//	@Failure		500		{object}	model.InternalErrorResponse
//	@Router			/api/v1/me/events [get]
func (h *EventHandler) ListMine(c *gin.Context) {
	authUser, ok := middleware.AuthFromContext(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, model.NewErrorResponse("unauthorized", "認証が必要です"))
		return
	}

	profileID, err := uuid.Parse(authUser.ID)
	if err != nil {
		c.JSON(http.StatusUnauthorized, model.NewErrorResponse("unauthorized", "ユーザーIDが不正です"))
		return
	}

	kind := c.Query("type")
	sort := c.Query("sort")
	order := c.Query("order")
	limit := queryInt(c, "limit", 0)
	offset := queryInt(c, "offset", 0)

	resp, err := h.querySvc.ListByProfile(c.Request.Context(), profileID, kind, sort, order, limit, offset)
	if err != nil {
		var ve *service.ValidationError
		if errors.As(err, &ve) {
			c.JSON(http.StatusBadRequest, model.NewErrorResponse(validationCode(ve), ve.Message))
			return
		}
		slog.Error("マイページのイベント一覧の取得に失敗しました",
			slog.String("profile_id", profileID.String()),
			slog.String("type", kind),
			slog.Any("error", err),
		)
		c.JSON(http.StatusInternalServerError, model.NewErrorResponse("internal_error", "イベント一覧の取得に失敗しました"))
		return
	}

	c.JSON(http.StatusOK, resp)
}

// ListByProfile godoc
//
//	@Summary		プロフィールのイベント一覧取得
//	@Description	指定したユーザーが主催したイベント／参加済みイベントを返す。認証不要。
//	@Description	type は必須。"hosted"(主催したイベント) / "attended"(参加済みイベント) のいずれかで、
//	@Description	未指定・不正値は 400 を返す。"applied"(申し込み中) は本人限定のため公開せず、
//	@Description	本人が取得する場合は GET /api/v1/me/events を使う。
//	@Description	hosted はそのユーザーが投稿したイベント全件（過去を含む）。
//	@Description	取りやめ済みのイベントはどの種別にも含めず、counts と totalCount にも数えない。
//	@Description	attended は申込済みでイベント終了日時(endDate)を過ぎたもの。
//	@Description	参加をキャンセル(leave)したイベントと、ログインせずに申し込んだイベントは attended に含まれない。
//	@Description	counts には公開する2種別の件数を常に含める（タブのバッジ表示用）。totalCount は type に対応する件数。
//	@Description	events の各要素は GET /api/v1/events と同じ EventSummary。
//	@Description	sort は "created_at"(デフォルト) / "event_date" のみ許可。不正値はデフォルトに戻す。
//	@Description	order は "desc"(デフォルト) / "asc" のみ許可。不正値はデフォルトに戻す。
//	@Tags			user
//	@Produce		json
//	@Param			id		path		string	true	"ユーザー ID"
//	@Param			type	query		string	true	"取得する種別(hosted|attended)"
//	@Param			sort	query		string	false	"ソートカラム(created_at|event_date, default: created_at)"
//	@Param			order	query		string	false	"ソート順(asc|desc, default: desc)"
//	@Param			limit	query		int		false	"取得件数(default 20, 最大 100)"
//	@Param			offset	query		int		false	"取得開始位置(default 0)"
//	@Success		200		{object}	model.ProfileEventListResponse
//	@Failure		400		{object}	model.ValidationErrorResponse
//	@Failure		404		{object}	model.NotFoundErrorResponse
//	@Failure		500		{object}	model.InternalErrorResponse
//	@Router			/api/v1/profiles/{id}/events [get]
func (h *EventHandler) ListByProfile(c *gin.Context) {
	profileID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, model.NewErrorResponse("invalid_request", "ユーザーIDの形式が不正です"))
		return
	}

	// 存在しないユーザーは 404 にする（GET /api/v1/profiles/{id} と揃える）。
	if _, err := h.profileSvc.GetByID(c.Request.Context(), profileID.String()); err != nil {
		if errors.Is(err, service.ErrProfileNotFound) {
			c.JSON(http.StatusNotFound, model.NewErrorResponse("not_found", "プロフィールが見つかりません"))
			return
		}
		slog.Error("プロフィールの取得に失敗しました",
			slog.String("profile_id", profileID.String()),
			slog.Any("error", err),
		)
		c.JSON(http.StatusInternalServerError, model.NewErrorResponse("internal_error", "イベント一覧の取得に失敗しました"))
		return
	}

	kind := c.Query("type")
	sort := c.Query("sort")
	order := c.Query("order")
	limit := queryInt(c, "limit", 0)
	offset := queryInt(c, "offset", 0)

	resp, err := h.querySvc.ListPublicByProfile(c.Request.Context(), profileID, kind, sort, order, limit, offset)
	if err != nil {
		var ve *service.ValidationError
		if errors.As(err, &ve) {
			c.JSON(http.StatusBadRequest, model.NewErrorResponse(validationCode(ve), ve.Message))
			return
		}
		slog.Error("プロフィールのイベント一覧の取得に失敗しました",
			slog.String("profile_id", profileID.String()),
			slog.String("type", kind),
			slog.Any("error", err),
		)
		c.JSON(http.StatusInternalServerError, model.NewErrorResponse("internal_error", "イベント一覧の取得に失敗しました"))
		return
	}

	c.JSON(http.StatusOK, resp)
}

// ListSitemapEvents godoc
//
//	@Summary		sitemap用イベント一覧取得
//	@Description	sitemap用に、イベントIDと最終更新日時を返す。認証不要。
//	@Description	取りやめ済みのイベントは含まない。上限は50,000件で、超過時は最終更新日時の新しいものを返す。
//	@Description	最終更新日時はレポート投稿でも更新される。
//	@Description	同一 IP から平均 1回/分・バースト5回を超えると 429 を返す。
//	@Tags			event
//	@Produce		json
//	@Success		200	{array}		model.SitemapEvent
//	@Failure		429	{object}	model.RateLimitedErrorResponse
//	@Failure		500	{object}	model.InternalErrorResponse
//	@Router			/api/v1/sitemap/events [get]
func (h *EventHandler) ListSitemapEvents(c *gin.Context) {
	events, err := h.querySvc.ListSitemapEvents(c.Request.Context())
	if err != nil {
		slog.Error("sitemap用イベント一覧の取得に失敗しました",
			slog.Any("error", err),
		)
		c.JSON(http.StatusInternalServerError, model.NewErrorResponse(
			"internal_error",
			"sitemap用イベント一覧の取得に失敗しました",
		))
		return
	}

	c.Header("Cache-Control", "public, max-age=3600")
	c.JSON(http.StatusOK, events)
}
