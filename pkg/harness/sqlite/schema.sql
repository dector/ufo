CREATE TABLE IF NOT EXISTS conversations (
    uid TEXT NOT NULL PRIMARY KEY
        CHECK (length(uid) = 16 AND uid NOT GLOB '*[^23456789abcdefghjkmnpqrstuvwxyz]*'),
    model_provider TEXT NOT NULL,
    model_id       TEXT NOT NULL,
    model_effort   TEXT NOT NULL,
    tool_ids       TEXT NOT NULL,
    workdir        TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS threads (
    uid              TEXT NOT NULL PRIMARY KEY
        CHECK (length(uid) = 16 AND uid NOT GLOB '*[^23456789abcdefghjkmnpqrstuvwxyz]*'),
    conversation_uid TEXT NOT NULL REFERENCES conversations(uid),
    head_entry_uid   TEXT NOT NULL,
    is_default       INTEGER NOT NULL CHECK (is_default IN (0, 1)),
    UNIQUE (conversation_uid, uid),
    FOREIGN KEY (conversation_uid, head_entry_uid) REFERENCES conversation_entries(conversation_uid, uid)
);

CREATE UNIQUE INDEX IF NOT EXISTS one_default_thread ON threads(conversation_uid) WHERE is_default = 1;

CREATE TABLE IF NOT EXISTS turns (
    uid              TEXT NOT NULL PRIMARY KEY
        CHECK (length(uid) = 16 AND uid NOT GLOB '*[^23456789abcdefghjkmnpqrstuvwxyz]*'),
    conversation_uid TEXT NOT NULL REFERENCES conversations(uid),
    thread_uid       TEXT NOT NULL,
    status           TEXT NOT NULL CHECK (status IN ('accepted', 'running', 'completed', 'failed', 'abandoned')),
    failure          TEXT,
    UNIQUE (conversation_uid, uid),
    FOREIGN KEY (conversation_uid, thread_uid) REFERENCES threads(conversation_uid, uid)
);

CREATE TABLE IF NOT EXISTS conversation_entries (
    uid              TEXT NOT NULL PRIMARY KEY
        CHECK (length(uid) = 16 AND uid NOT GLOB '*[^23456789abcdefghjkmnpqrstuvwxyz]*'),
    conversation_uid TEXT NOT NULL REFERENCES conversations(uid),
    parent_uid       TEXT,
    turn_uid         TEXT,
    kind             TEXT NOT NULL CHECK (kind IN ('system', 'user', 'assistant', 'tool_result')),
    payload          TEXT NOT NULL CHECK (json_valid(payload) AND json_type(payload) = 'object'),
    result_call_uid  TEXT,
    UNIQUE (conversation_uid, uid),
    UNIQUE (turn_uid, uid),
    CHECK (parent_uid IS NOT NULL OR kind = 'system'),
    CHECK ((kind = 'system') = (turn_uid IS NULL)),
    CHECK ((kind = 'tool_result') = (result_call_uid IS NOT NULL)),
    FOREIGN KEY (conversation_uid, parent_uid) REFERENCES conversation_entries(conversation_uid, uid),
    FOREIGN KEY (conversation_uid, turn_uid) REFERENCES turns(conversation_uid, uid),
    FOREIGN KEY (turn_uid, result_call_uid) REFERENCES tool_calls(turn_uid, call_uid) DEFERRABLE INITIALLY DEFERRED
);

CREATE UNIQUE INDEX IF NOT EXISTS one_root ON conversation_entries(conversation_uid) WHERE parent_uid IS NULL;
CREATE UNIQUE INDEX IF NOT EXISTS one_user_entry_per_turn ON conversation_entries(turn_uid) WHERE kind = 'user';
CREATE INDEX IF NOT EXISTS entry_children ON conversation_entries(parent_uid, turn_uid);

-- A call is metadata on an assistant entry. Results are transcript entries.
CREATE TABLE IF NOT EXISTS tool_calls (
    turn_uid  TEXT NOT NULL,
    entry_uid TEXT NOT NULL,
    call_order INTEGER NOT NULL,
    call_uid  TEXT NOT NULL,
    name      TEXT NOT NULL,
    arguments BLOB,
    PRIMARY KEY (turn_uid, call_uid),
    UNIQUE (entry_uid, call_order),
    FOREIGN KEY (turn_uid, entry_uid) REFERENCES conversation_entries(turn_uid, uid)
);
