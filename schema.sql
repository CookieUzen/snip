CREATE TABLE IF NOT EXISTS board (
	id		INT PRIMARY KEY,
	name	TEXT NOT NULL
) STRICT;

CREATE TABLE IF NOT EXISTS snippet (
	id					INT PRIMARY KEY,
	parent_id			INT REFERENCES snippet(id),
	name				TEXT NOT NULL,
	repeating			INT NOT NULL DEFAULT 0 CHECK (repeating IN (0, 1)),
	board_id			INT REFERENCES board(id),

	finish_sitting_id	INT REFERENCES sitting(id),
	archived			INT NOT NULL DEFAULT 0 CHECK (archived IN (0, 1)),

	created_at			TEXT NOT NULL CHECK (created_at GLOB '????-??-??T??:??:??Z'),
	pinned_date			TEXT CHECK (pinned_date IS NULL OR (date(pinned_date) IS NOT NULL AND date(pinned_date) = pinned_date)),
	due_date			TEXT CHECK (due_date IS NULL OR (date(due_date) IS NOT NULL AND date(due_date) = due_date))
) STRICT;

CREATE TABLE IF NOT EXISTS sitting (
	id			INT PRIMARY KEY,
	snippet_id	INT NOT NULL REFERENCES snippet(id),
	start_time	TEXT NOT NULL CHECK (start_time GLOB '????-??-??T??:??:??Z'),
	end_time	TEXT NOT NULL CHECK (end_time GLOB '????-??-??T??:??:??Z'),
	archived	INT NOT NULL DEFAULT 0 CHECK (archived IN (0, 1))
) STRICT;

CREATE INDEX IF NOT EXISTS idx_snippets_pinned_date ON snippet(pinned_date);
CREATE INDEX IF NOT EXISTS idx_snippets_of_board ON snippet(board_id);
CREATE INDEX IF NOT EXISTS idx_snippet_children ON snippet(parent_id);
CREATE INDEX IF NOT EXISTS idx_sittings_of_snippet ON sitting(snippet_id);
CREATE INDEX IF NOT EXISTS idx_sittings_start_time ON sitting(start_time);
