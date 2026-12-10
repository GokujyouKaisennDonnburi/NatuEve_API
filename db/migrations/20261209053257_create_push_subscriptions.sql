-- +goose Up
-- push_subscriptions はブラウザが発行した Web Push の購読情報（ADR-0059）。
-- 1 人が複数の端末を登録できる。endpoint は端末ごとに一意で、同じ endpoint の再登録は
-- 行を上書きする（profile_id も差し替える）。
CREATE TABLE push_subscriptions (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    profile_id      UUID NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
    endpoint        TEXT NOT NULL UNIQUE,
    -- p256dh・auth はブラウザが返す base64url の文字列をそのまま保存する。
    p256dh          TEXT NOT NULL,
    auth            TEXT NOT NULL,
    -- ブラウザが購読の有効期限を返さない場合は NULL。
    expiration_time TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- リマインド送信時に宛先の profile_id から購読を引くためのインデックス。
CREATE INDEX idx_push_subscriptions_profile_id ON push_subscriptions (profile_id);

-- +goose Down
DROP TABLE push_subscriptions;
