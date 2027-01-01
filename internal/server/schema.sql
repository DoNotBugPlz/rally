-- Rally SQLite schema (user_version = 1).

-- A round. A non-null closed_at means the round is closed.
CREATE TABLE IF NOT EXISTS rounds (
	id         TEXT PRIMARY KEY,
	created_at TEXT NOT NULL,
	closed_at  TEXT
);

-- Members of a round. Role and read cursor follow the member name, not a single join session.
-- read_upto: id of the last letter read; unread letters are those addressed to the member with id > read_upto.
-- left_at non-null means the member has left; left_by records who performed the leave (self or lead).
-- credential: the most recent join credential issued for this name. Only one session per name is active at a time.
CREATE TABLE IF NOT EXISTS members (
	round_id   TEXT NOT NULL REFERENCES rounds(id),
	name       TEXT NOT NULL,
	role       TEXT NOT NULL CHECK (role IN ('lead', 'worker')),
	read_upto  INTEGER NOT NULL,
	joined_at  TEXT NOT NULL,
	left_at    TEXT,
	left_by    TEXT,
	credential TEXT,
	PRIMARY KEY (round_id, name)
);

-- Credentials issued on each open/join, pointing to a member name.
-- Only the credential stored in members.credential is accepted; earlier ones are superseded.
CREATE TABLE IF NOT EXISTS joins (
	credential TEXT PRIMARY KEY,
	round_id   TEXT NOT NULL,
	name       TEXT NOT NULL,
	created_at TEXT NOT NULL,
	FOREIGN KEY (round_id, name) REFERENCES members(round_id, name)
);

-- Lines between the lead and each worker. The ball lives only in this column, so each line has exactly one ball.
CREATE TABLE IF NOT EXISTS lines (
	round_id TEXT NOT NULL,
	worker   TEXT NOT NULL,
	ball     TEXT NOT NULL CHECK (ball IN ('lead', 'worker')),
	PRIMARY KEY (round_id, worker),
	FOREIGN KEY (round_id, worker) REFERENCES members(round_id, name)
);

-- Messages. Presence events (type: 'joined', 'left', 'reconnected') are also stored here addressed to the lead,
-- so they are read and trigger waits just like messages; senders cannot emit those types directly.
-- id is monotonically increasing across the database (AUTOINCREMENT), and therefore within every round.
CREATE TABLE IF NOT EXISTS letters (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	round_id   TEXT NOT NULL REFERENCES rounds(id),
	sender     TEXT NOT NULL,
	recipient  TEXT NOT NULL,
	type       TEXT NOT NULL,
	body       TEXT NOT NULL,
	created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS letters_by_recipient ON letters (round_id, recipient, id);

-- Recipients of an announcement: every member present at send time except the sender.
-- An announcement stores one row in letters; unread checks and read receipts join this table.
-- Deleting a letter cascades to its audience rows (foreign keys are enabled).
CREATE TABLE IF NOT EXISTS announce_audience (
	letter_id INTEGER NOT NULL REFERENCES letters(id) ON DELETE CASCADE,
	name      TEXT NOT NULL,
	PRIMARY KEY (letter_id, name)
);
CREATE INDEX IF NOT EXISTS announce_audience_by_name ON announce_audience (name, letter_id);
