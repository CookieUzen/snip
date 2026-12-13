-- name: CreateSnippet :one
INSERT INTO snippet (last_write_id, name, created_at, due_date, pinned_date, parent_id, board_id, repeating)
VALUES (
	sqlc.arg('last_write_id'),
	sqlc.arg('name'),
	sqlc.arg('created_at'),
	sqlc.narg('due_date'),
	sqlc.narg('pinned_date'),
	sqlc.narg('parent_id'),
	sqlc.narg('board_id'),
	sqlc.arg('repeating')
)
RETURNING *;

-- name: GetSnippet :one
SELECT *
FROM snippet
WHERE id = sqlc.arg('id');

-- name: SetSnippetName :one
UPDATE snippet
SET name = sqlc.arg('name'),
	last_write_id = sqlc.arg('last_write_id')
WHERE id = sqlc.arg('id')
RETURNING *;

-- name: SetSnippetRepeating :one
UPDATE snippet
SET repeating = sqlc.arg('repeating'),
	last_write_id = sqlc.arg('last_write_id')
WHERE id = sqlc.arg('id')
RETURNING *;

-- name: SetSnippetPinnedDate :one
-- narg: nil clears the pin (this op IS the pin intent, so nil is unambiguous)
UPDATE snippet
SET pinned_date = sqlc.narg('pinned_date'),
	last_write_id = sqlc.arg('last_write_id')
WHERE id = sqlc.arg('id')
RETURNING *;

-- name: SetSnippetDueDate :one
-- narg: nil clears the due date
UPDATE snippet
SET due_date = sqlc.narg('due_date'),
	last_write_id = sqlc.arg('last_write_id')
WHERE id = sqlc.arg('id')
RETURNING *;

-- name: SetSnippetBoard :one
-- Assign to a board; nil = boardless.
UPDATE snippet
SET board_id = sqlc.narg('board_id'),
	last_write_id = sqlc.arg('last_write_id')
WHERE id = sqlc.arg('id')
RETURNING *;

-- name: SetSnippetParent :one
-- Re-parent in the tree; nil = root-level snippet.
UPDATE snippet
SET parent_id = sqlc.narg('parent_id'),
	last_write_id = sqlc.arg('last_write_id')
WHERE id = sqlc.arg('id')
RETURNING *;

-- name: SetSnippetArchived :one
-- archived = true -> archive, false -> restore
UPDATE snippet
SET archived = sqlc.arg('archived'),
	last_write_id = sqlc.arg('last_write_id')
WHERE id = sqlc.arg('id')
RETURNING *;

-- name: FinishSnippet :one
-- Mark finished by linking the finishing sitting.
UPDATE snippet
SET finish_sitting_id = sqlc.arg('sitting_id'),
	last_write_id = sqlc.arg('last_write_id')
WHERE id = sqlc.arg('id')
RETURNING *;

-- name: UnfinishSnippet :one
UPDATE snippet
SET finish_sitting_id = NULL,
	last_write_id = sqlc.arg('last_write_id')
WHERE id = sqlc.arg('id')
RETURNING *;
