-- +goose Up
-- アカウントの削除で匿名化した日時（ADR-0061）。NULL は有効なアカウント。
-- 値が入った行は、ログイン時の upsert でも本人の編集でも更新しない。
ALTER TABLE profiles ADD COLUMN deleted_at TIMESTAMPTZ;

-- +goose Down
ALTER TABLE profiles DROP COLUMN deleted_at;
