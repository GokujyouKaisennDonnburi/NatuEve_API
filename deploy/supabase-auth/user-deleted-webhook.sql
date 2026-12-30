-- Supabase Auth でユーザーが削除されたことを NatuEve_API に知らせるトリガー（ADR-0061）。
--
-- Auth 用の Supabase プロジェクトの SQL Editor で実行する（DB 用のプロジェクトではない）。
-- goose のマイグレーションではないため、CI では適用されない。何度実行してもよい。
-- 手順と、Vault に入れる 2 つの値は docs/AccountDeletion.md を参照。
--
-- 送るのはユーザーの ID だけ。

create extension if not exists pg_net;

create schema if not exists natueve_private;
revoke all on schema natueve_private from public;

-- 1 人分の通知を予約し、pg_net のリクエスト ID を返す。送信はコミット後に非同期で行われる。
-- pg_net は失敗しても再送しない。再送するときは、この関数を手で呼ぶ（API は同じ ID で何度呼ばれてもよい）。
-- Vault の値が無ければ例外を投げる。トリガーから呼ばれた場合は、ユーザーの削除も取り消される。
create or replace function natueve_private.notify_user_deleted(deleted_user_id uuid)
returns bigint
language plpgsql
security definer
set search_path = ''
as $$
declare
  hook_url text;
  hook_secret text;
begin
  select decrypted_secret into hook_url
  from vault.decrypted_secrets where name = 'natueve_user_deleted_url';
  select decrypted_secret into hook_secret
  from vault.decrypted_secrets where name = 'natueve_user_deleted_secret';

  if coalesce(hook_url, '') = '' or coalesce(hook_secret, '') = '' then
    raise exception 'Vault に natueve_user_deleted_url と natueve_user_deleted_secret を登録してください';
  end if;

  return net.http_post(
    url := hook_url,
    body := jsonb_build_object('user_id', deleted_user_id),
    headers := jsonb_build_object(
      'Content-Type', 'application/json',
      'Authorization', 'Bearer ' || hook_secret
    ),
    timeout_milliseconds := 30000
  );
end;
$$;

create or replace function natueve_private.on_auth_user_deleted()
returns trigger
language plpgsql
security definer
set search_path = ''
as $$
begin
  perform natueve_private.notify_user_deleted(old.id);
  return null;
end;
$$;

revoke all on function natueve_private.notify_user_deleted(uuid) from public, anon, authenticated, service_role;
revoke all on function natueve_private.on_auth_user_deleted() from public, anon, authenticated, service_role;

create or replace trigger natueve_user_deleted
  after delete on auth.users
  for each row execute function natueve_private.on_auth_user_deleted();
