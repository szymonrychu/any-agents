-- +goose Up

-- An ignored delivery is a row too, with its reason, but it must not hold the delivery id: a forge
-- that sends it again after the rule changed is judged anew. So the id is unique among the rows of
-- the other outcomes only, and an ignored row is unique per id and reason.
ALTER TABLE deliveries DROP CONSTRAINT deliveries_provider_delivery_id_key;
CREATE UNIQUE INDEX deliveries_id_once ON deliveries (provider, delivery_id) WHERE outcome <> 'ignored';
CREATE UNIQUE INDEX deliveries_ignored_once ON deliveries (provider, delivery_id, reason) WHERE outcome = 'ignored';
CREATE INDEX deliveries_outcome ON deliveries (outcome, id DESC);
CREATE INDEX deliveries_outcome_received ON deliveries (outcome, received_at);
COMMENT ON COLUMN deliveries.reason IS 'writer: hooks. Why a delivery was ignored (rule, filter or the same body as an earlier delivery), masked and cut; empty for accepted ones.';

-- +goose Down
DROP INDEX deliveries_outcome_received, deliveries_outcome, deliveries_ignored_once, deliveries_id_once;
DELETE FROM deliveries WHERE outcome = 'ignored';
ALTER TABLE deliveries ADD CONSTRAINT deliveries_provider_delivery_id_key UNIQUE (provider, delivery_id);
