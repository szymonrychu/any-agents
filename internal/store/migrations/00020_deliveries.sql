-- +goose Up

-- What a delivery needs to be shown, replayed and counted once: the work its rules made, and the
-- digests of its body.
ALTER TABLE deliveries ADD COLUMN group_key text NOT NULL DEFAULT '';
ALTER TABLE deliveries ADD COLUMN work jsonb NOT NULL DEFAULT '[]';
COMMENT ON COLUMN deliveries.work IS 'writer: hooks sink. The work of every rule that took the delivery (agent, group key, rendered prompt, policy), the input of delivery_replay.';
COMMENT ON COLUMN deliveries.group_key IS 'writer: hooks sink. The group key of the first rule that took the delivery.';
CREATE INDEX deliveries_webhook ON deliveries (webhook, id DESC);

CREATE TABLE delivery_keys (
    key         text PRIMARY KEY,
    delivery_id bigint NOT NULL REFERENCES deliveries (id) ON DELETE CASCADE
);
COMMENT ON TABLE delivery_keys IS 'writer: hooks sink. The body key (hook, digest of the body) of every stored delivery: a delivery whose body was seen for that hook is a duplicate, also under a new delivery id, because the id header is not signed. Rows go with their delivery (purge_deliveries).';

-- +goose Down
DROP TABLE delivery_keys;
DROP INDEX deliveries_webhook;
ALTER TABLE deliveries DROP COLUMN work, DROP COLUMN group_key;
