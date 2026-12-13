-- name: CreateSitting :one
INSERT INTO sitting (last_write_id, snippet_id, start_time, end_time)
VALUES (sqlc.arg('last_write_id'), sqlc.arg('snippet_id'), 
	sqlc.arg('start_time'), sqlc.arg('end_time'))
RETURNING *;

-- name: SetSittingArchived :one
-- archived = true -> archive, false -> restore
UPDATE sitting
SET archived = sqlc.arg('archived'),
	last_write_id = sqlc.arg('last_write_id')
WHERE id = sqlc.arg('id')
RETURNING *;

-- name: GetSitting :one
SELECT *
FROM sitting
WHERE id = sqlc.arg('id');
