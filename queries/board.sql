-- name: CreateBoard :one
INSERT INTO board (last_write_id, name)
VALUES (sqlc.arg('last_write_id'), sqlc.arg('name'))
RETURNING *;

-- name: UpdateBoardName :one
UPDATE board SET name = sqlc.arg('name'), last_write_id = sqlc.arg('last_write_id')
WHERE id = sqlc.arg('id')
RETURNING *;

-- name: SetBoardArchived :one
-- archived = true -> archive, false -> restore
UPDATE board
SET archived = sqlc.arg('archived'),
	last_write_id = sqlc.arg('last_write_id')
WHERE id = sqlc.arg('id')
RETURNING *;

