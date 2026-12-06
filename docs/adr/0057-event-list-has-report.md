# ADR-0057: イベント一覧でレポートの有無を返し、hasReport=true で絞り込めるようにする

- ステータス: Accepted
- 日付: 2026-12-06
- 関連: #325, GokujyouKaisennDonnburi/NatuEve_Web_Frontend#497, ADR-0020（イベント一覧のタグ絞り込み）, ADR-0021（不正なクエリ文字列は 400）, ADR-0027（開催状況の絞り込み）, ADR-0054（取りやめ済みのイベントを一覧から除く）

## コンテキストと課題

利用者がレポートに気づかず、レポート画面への導線が少ない（PBI92）。フロントは一覧のカードに「レポートあり」の目印を出し、絞り込みモーダルに「レポートありのみ」の条件を足したい。

ところが一覧系 API（`GET /api/v1/events`・`/me/events`・`/profiles/{id}/events`）の `EventSummary` にはレポートの有無を表す項目が無く、`GET /api/v1/events` にもそれで絞り込むパラメータが無い。レポートの有無を知るには `GET /api/v1/events/{id}/report` をイベントごとに呼ぶしかなく、絞り込みはクライアント側ではページ分けと `totalCount` が壊れる（ADR-0027 のコンテキストと同じ問題）。

前提として揃っているもの:

- レポートは `reports` テーブルの行で表され、`reports.event_id` は UNIQUE（1 イベント 1 レポート）。UNIQUE 制約によるインデックスがある。
- レポートの下書き・削除の状態は無く、行があれば公開されている（`GET /api/v1/events/{id}/report` は行の有無だけで 200 / 404 を分ける）。
- ADR-0027 で「レポートの有無は `status` の値に入れず、`hasReport` などの別パラメータにする」と決めている（再検討の条件 3）。

決めるべき点は以下だった。

1. パラメータとレスポンス項目の名前と値の語彙。特に `hasReport=false` を受け付けるか。
2. 不正値・空値・反復指定の扱い。
3. レスポンスの `hasReport` を `GET /api/v1/events` だけに入れるか、`EventSummary` を返す一覧系すべてに入れるか。

## 決定

**`EventSummary` に `hasReport`（boolean、常に出力）を足し、一覧系 3 本すべてで返す。`GET /api/v1/events` は `hasReport=true` だけを受け付け、レポートのあるイベントに絞り込む。`true` 以外の値は 400 を返す。**

1. **レスポンス**: `EventSummary.hasReport` は `reports` に行があれば true。false のときも省略しない。`GET /api/v1/events`・`GET /api/v1/me/events`・`GET /api/v1/profiles/{id}/events` のすべてで返す。判定は一覧系共通の SELECT 句に `EXISTS (SELECT 1 FROM reports r WHERE r.event_id = e.id)` を足して行う。

2. **パラメータ**: `?hasReport=true`。未指定ならレポートの有無では絞り込まない。

3. **検証**（service 層 `normalizeHasReport`）:
   - 値は前後の空白を除いたうえで `true` と完全一致するもののみ受け付ける（`status` と同じく trim する）。`false`・`TRUE`・`1` などは `*ValidationError` → handler が 400 `invalid_request`
   - trim 後に空の値（`?hasReport=`）は未指定として扱う（`status` / `tagId` と同じ）
   - 反復指定（`?hasReport=true&hasReport=x`）はすべての値を検証する。handler は `c.QueryArray` で受け取る

4. **結合規則**: `q`・`tagId`・`status`・`location` とは AND。

5. **条件の集約**: `model.EventSearchFilter` に `HasReport bool` を足し、`IsEmpty()` の判定に含める。`hasReport` だけが指定された場合も検索経路（`SearchSummaries` / `CountSearchSummaries`）に乗るため、`totalCount` は絞り込み後の件数になる。

6. **SQL**: WHERE に `EXISTS (SELECT 1 FROM reports r WHERE r.event_id = e.id)` を足す。固定文字列のみでプレースホルダを消費しない。

7. **スコープ外**: イベント詳細（`GET /api/v1/events/{id}`）には `hasReport` を足さない。

## 理由

- **`false` を 400 にするのは、後から意味を与える余地を残すため**。今 `false` を「絞り込まない」として受け付けると、将来「レポートなしのみ」の意味を与えるときに既存クライアントの結果が黙って変わる破壊的変更になる。400 にしておけば、後で受け付けるようにしても 400 → 200 の変更で済む。フロントで「レポートなしのみ」を使う予定は無い。

- **不正値を 400 にするのは、絞り込み条件を黙って捨てないため**。ADR-0020・ADR-0027 と同じ扱いに揃える。反復指定のすべての値を検証するのも同じ理由で、`c.Query` で先頭だけを読むと `?hasReport=true&hasReport=x` の `x` が黙って捨てられる。

- **一覧系 3 本すべてに入れるのは、`EventSummary` と SELECT 句を共有しているため**。`GET /api/v1/events` だけに入れるには型か SQL を分ける必要があり、手間に見合わない。マイページの「主催した」「参加した」一覧でもレポートへの導線や未投稿の表示に使え、PBI92 の目的にも合う。

- **`hasReport` を常に出力するのは、フロントが型を必須の boolean として扱えるようにするため**。`omitempty` で false を省くと、未対応の古い API と「レポートなし」を区別できない。

- **`status` と別パラメータにするのは ADR-0027 の決定どおり**。時間軸の `status` と直交させることで「開催後 かつ レポートあり」を AND で表現できる。

## 影響（結果）

### 良い影響

- レポートの有無による絞り込みが WHERE 句で行われるため、`limit` は絞り込み後の集合に効き、`totalCount` も一致する。
- 一覧のカードにレポートの目印を出すために、イベントごとにレポート API を呼ぶ必要が無くなる。
- `EventSearchFilter` に乗るため、`SearchSummaries` と `CountSearchSummaries` の両方に同じ条件が適用される。

### トレードオフ・制約

- **一覧系のすべての行で `EXISTS` のサブクエリが 1 回ずつ評価される**。`reports.event_id` の UNIQUE インデックスで引けるため、1 行あたりのコストはインデックス 1 回の参照にとどまる。
- **`hasReport=false` を送る素朴なクライアントは 400 になる**。チェックボックスを外したときにパラメータごと省く必要があり、`@Description` に明記して周知する。
- **レポートに下書きや非公開の状態が入った場合、行の有無では判定できなくなる**。そのときは `EXISTS` の条件を公開状態に合わせて変える必要がある。

## 再検討の条件

1. 「レポートなしのみ」で絞り込む要件が出た場合（`hasReport=false` を受け付ける）。
2. レポートに下書き・非公開・削除の状態が入った場合（`hasReport` の判定条件を見直す）。
3. 一覧系 API が実測で遅くなり、`EXISTS` の評価が原因と分かった場合。

## 検討した代替案

- **`hasReport=false` を「レポートなしのみ」として今すぐ受け付ける**:
  `NOT EXISTS` を足すだけで実装できる。しかし使う予定が無く、テストと仕様の面が増えるだけになる。後から 400 → 200 で足せるため先送りする。不採用。

- **`hasReport=false` を「絞り込まない」として受け付ける**:
  チェックボックスの状態をそのまま送れるのでフロントは楽になる。しかし後から「レポートなしのみ」の意味を与えられなくなる。不採用。

- **`true` / `1` / 大文字表記などの表記ゆれを受け付ける（`strconv.ParseBool` 等）**:
  寛容だが、`status` / `sort` / `order` / `type` が完全一致で揃えているのと食い違う。不採用。

- **`GET /api/v1/events` のレスポンスだけに `hasReport` を入れる**:
  マイページ・プロフィールの一覧に意図しない項目が増えない。しかし `EventSummary` と SELECT 句を分ける必要があり、得られるものが無い。不採用。

- **`attachTagsToSummaries` と同じく、取得後に別クエリで一括判定する**:
  SELECT 句を変えずに済む。しかし `EXISTS` を SELECT 句に足すほうがクエリが 1 本少なく、コードも短い。不採用。
