-- Count HTTP 499 (client closed request) failures separately in permanent usage
-- facts so provider-health views can exclude client-initiated aborts from
-- provider failure rates without backfilling historical fact rows.
ALTER TABLE usage_facts_15m ADD COLUMN client_aborts INTEGER NOT NULL DEFAULT 0;
ALTER TABLE usage_facts_daily ADD COLUMN client_aborts INTEGER NOT NULL DEFAULT 0;
ALTER TABLE usage_facts_local_daily ADD COLUMN client_aborts INTEGER NOT NULL DEFAULT 0;
