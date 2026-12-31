# アカウント削除の手順

利用者からアカウント削除の依頼を受けたときの手順。
Supabase Auth のユーザーを消すと、トリガーが API に知らせ、API が NatuEve の DB の個人情報を消す。
消す範囲と方式を選んだ理由は [ADR-0061](./adr/0061-account-deletion-anonymize-via-auth-trigger.md) を参照。

Supabase のプロジェクトは **Auth 用** と **DB 用** の 2 つに分かれている（[環境ごとの対応](./Deployment.md#環境ごとの対応)）。
以下の SQL は、書いてある方のプロジェクトの SQL Editor で実行する。

## 削除の依頼を受けたとき

1. **終わっていない主催イベントを確かめる**（DB 用）。あれば、先に本人に中止してもらう。削除後は誰も中止や全体連絡ができない。

   ```sql
   select e.id, e.title, e.event_date
   from events e join profiles p on p.id = e.profile_id
   where lower(p.email) = lower('<依頼者のメールアドレス>')
     and e.cancelled_at is null and e.end_date > now();
   ```

2. **ユーザーを消す**（Auth 用）。ダッシュボードの Authentication → Users で、ユーザーを選んで削除する。
   匿名化は元に戻せない。メールアドレスと UID が依頼者のものか、削除の前に確かめる。UID は控えておく。

3. **結果を確かめる**（DB 用）。数秒後、`deleted_at` に日時が入り、`display_name` が「退会したユーザー」になっていれば完了。

   ```sql
   select id, email, display_name, deleted_at from profiles where id = '<UID>';
   ```

   - 行が無い: NatuEve を使っていないユーザー。何もしなくてよい。
   - `deleted_at` が空: 通知が届いていない。[通知が届かなかったとき](#通知が届かなかったとき)へ。

## 通知が届かなかったとき

1. 原因を見る（Auth 用）。記録は 6 時間で消える。

   ```sql
   select id, status_code, timed_out, error_msg, created from net._http_response order by created desc limit 5;
   ```

   | 結果 | 原因 |
   |---|---|
   | `204` | 届いている |
   | `401` | Vault の秘密値が API の `AUTH_WEBHOOK_SECRET` と違う |
   | `403` | URL が独自ドメイン（中継用 Worker）になっていない |
   | `404` | API に `AUTH_WEBHOOK_SECRET` が設定されていない、または URL の誤り |
   | `500` | API のエラー。Cloud Run のログを見る |
   | `timed_out`・`error_msg` | API に届いていない |

2. 直してから再送する（Auth 用）。同じ ID で何度実行してもよい。

   ```sql
   select natueve_private.notify_user_deleted('<UID>');
   ```

ダッシュボードでの削除自体が失敗し、Postgres のログに「Vault に…を登録してください」と出る場合は、Vault の値が無い。
[初期設定](#初期設定環境ごとに-1-回)を行う。

## 処理漏れの突き合わせ

トリガーを入れる前に削除した人と、通知が届かなかった人を見つけて、まとめて処理する。
初期設定の直後に必ず 1 回行う。

1. まだ匿名化していないプロフィールの ID を書き出す（DB 用）。

   ```sql
   select count(*), string_agg(id::text, ',') from profiles where deleted_at is null;
   ```

2. そのうち、Auth にいない ID を調べる（Auth 用）。

   ```sql
   with p as (select unnest(string_to_array('<手順 1 の ID>', ','))::uuid as id)
   select count(*) as total,
          count(*) filter (where u.id is null) as deleted,
          string_agg(p.id::text, ',') filter (where u.id is null) as deleted_ids
   from p left join auth.users u on u.id = p.id;
   ```

3. **`deleted` の数が、これまでに削除した人数と合うか確かめる。**
   `total` に近い数になったら、本番と検証環境のプロジェクトを取り違えている。
   このまま進めると、有効な利用者の個人情報が消える。必ず中止する。

4. 削除した後にゲストで申し込んだ人がいないか確かめる（DB 用）。
   同じメールアドレスのゲスト申込のうち、終わっていないイベントのものが出る。

   ```sql
   select p.id as profile_id, e.title, e.event_date, m.created_at as applied_at
   from profiles p
   join event_members m on m.profile_id is null and lower(m.mail_address) = lower(p.email)
   join events e on e.id = m.event_id
   where p.id = any(string_to_array('<手順 2 の deleted_ids>', ',')::uuid[])
     and e.end_date > now()
     and not exists (
       select 1 from profiles q
       where q.id <> p.id and q.deleted_at is null and lower(q.email) = lower(p.email)
     );
   ```

   `applied_at` がアカウントを削除した日より後なら、本人が参加するつもりの申込の可能性がある。
   手順 5 を行うと取り消されるため、そのイベントが終わるまで、その ID を除いて再送する。

5. 再送する（Auth 用）。

   ```sql
   select id, natueve_private.notify_user_deleted(id)
   from unnest(string_to_array('<手順 2 の deleted_ids>', ',')::uuid[]) as t(id);
   ```

6. 手順 1・2 をもう一度行い、`deleted` が 0（手順 4 で除いた人がいれば、その人数）になったことを確かめる。

## 初期設定（環境ごとに 1 回）

検証環境で最後まで確かめてから、本番で行う。

1. **秘密値を Secret Manager に登録する**。登録していないと API のデプロイが失敗するため、マージより前に両方の環境で行う。

   ```bash
   # PROJECT_ID はその環境の GCP プロジェクト ID
   openssl rand -hex 32 | tr -d '\n' | gcloud secrets create AUTH_WEBHOOK_SECRET --data-file=- --project "$PROJECT_ID"
   gcloud secrets add-iam-policy-binding AUTH_WEBHOOK_SECRET --project "$PROJECT_ID" \
     --member="serviceAccount:api-runtime@${PROJECT_ID}.iam.gserviceaccount.com" --role=roles/secretmanager.secretAccessor
   ```

2. **API をデプロイする**（main へのマージ）。

3. **Vault に値を入れる**（Auth 用）。ダッシュボードの Vault で、次の 2 つを登録する。

   | 名前 | 値 |
   |---|---|
   | `natueve_user_deleted_url` | 本番: `https://natueve-api.natuportal.org/internal/auth/user-deleted`<br>検証環境: `https://natueve-api-stg.natuportal.org/internal/auth/user-deleted` |
   | `natueve_user_deleted_secret` | 手順 1 の値（`gcloud secrets versions access latest --secret=AUTH_WEBHOOK_SECRET --project "$PROJECT_ID"`） |

4. **トリガーを作る**（Auth 用）。[`deploy/supabase-auth/user-deleted-webhook.sql`](../deploy/supabase-auth/user-deleted-webhook.sql) の全文を実行する。
   Vault に値が無い状態で実行すると、手順 3 が済むまでユーザーを削除できない。

5. **つながるか確かめる**（Auth 用）。存在しないユーザーの ID を送る。DB は変わらない。

   ```sql
   select natueve_private.notify_user_deleted(gen_random_uuid());
   ```

   数秒後に次を実行し、`status_code` が 204 なら成功。

   ```sql
   select status_code, timed_out, error_msg from net._http_response order by created desc limit 1;
   ```

6. 検証環境では、テスト用のアカウントを作って[削除の手順](#削除の依頼を受けたとき)を通しで行う。

7. [処理漏れの突き合わせ](#処理漏れの突き合わせ)を行い、これまでに削除した人を処理する。

検証環境の Auth はローカル開発と共用している（ADR-0041）。通知は検証環境の API にだけ届き、ローカルの DB は変わらない。

トリガーを外すとき（Auth 用）:

```sql
drop trigger natueve_user_deleted on auth.users;
```
