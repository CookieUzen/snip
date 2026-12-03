-- name: SyncBoards :many
-- Delta for boards. last_write_id=0 -> full pull
-- archived rows are included
SELECT *
FROM board
WHERE last_write_id > sqlc.arg('last_write_id')
ORDER BY last_write_id, id;

-- name: SyncSittings :many
-- Delta for sittings. last_write_id=0 -> full pull
-- archived rows are included
SELECT *
FROM sitting
WHERE last_write_id > sqlc.arg('last_write_id')
ORDER BY last_write_id, id;

-- name: SyncSnippets :many
-- Delta for snippets. last_write_id=0 -> full pull
-- archived rows are included
SELECT *
FROM snippet
WHERE last_write_id > sqlc.arg('last_write_id')
ORDER BY last_write_id, id;

