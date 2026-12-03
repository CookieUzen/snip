-- name: BumpLastWriteID :one
-- Bump the global last_write_id tracker; returns the new value for writes in this transaction
-- RUN THIS BEFORE EVERY OPERATION!!!
UPDATE sync_state
SET last_write_id = last_write_id + 1
WHERE id = 1
RETURNING last_write_id;
