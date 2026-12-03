-- +goose Up
-- イベント画像の投稿時の順番（imageObjectKeys の添字、0 始まり）を保持する（ADR-0056）。
-- 既存行は元の順番を復元できないため、イベントごとに id の昇順で 0 から振る。
ALTER TABLE event_images ADD COLUMN sort_order INT;
UPDATE event_images ei
SET sort_order = o.rn
FROM (
    SELECT id, ROW_NUMBER() OVER (PARTITION BY event_id ORDER BY id) - 1 AS rn
    FROM event_images
) o
WHERE ei.id = o.id;
ALTER TABLE event_images ALTER COLUMN sort_order SET NOT NULL;
ALTER TABLE event_images
    ADD CONSTRAINT event_images_event_id_sort_order_key UNIQUE (event_id, sort_order);

-- +goose Down
ALTER TABLE event_images DROP CONSTRAINT event_images_event_id_sort_order_key;
ALTER TABLE event_images DROP COLUMN sort_order;
