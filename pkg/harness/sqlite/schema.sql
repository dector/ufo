CREATE TABLE IF NOT EXISTS conversations (
    uid TEXT NOT NULL PRIMARY KEY
        CHECK (length(uid) = 16
           AND uid NOT GLOB '*[^23456789abcdefghjkmnpqrstuvwxyz]*')
);

CREATE TABLE IF NOT EXISTS turns (
    seq              INTEGER PRIMARY KEY,
    uid              TEXT NOT NULL UNIQUE
        CHECK (length(uid) = 16
           AND uid NOT GLOB '*[^23456789abcdefghjkmnpqrstuvwxyz]*'),
    conversation_uid TEXT NOT NULL REFERENCES conversations(uid),
    input            TEXT NOT NULL,
    status           TEXT NOT NULL DEFAULT 'completed'
        CHECK (status IN ('accepted', 'running', 'completed', 'failed', 'interrupted')),
    failure          TEXT
);

CREATE INDEX IF NOT EXISTS turns_conversation_order ON turns (conversation_uid, seq);

CREATE TABLE IF NOT EXISTS turn_steps (
    turn_seq       INTEGER NOT NULL REFERENCES turns(seq),
    position       INTEGER NOT NULL,
    kind           TEXT NOT NULL CHECK (kind IN ('assistant', 'tool_result')),
    assistant_text TEXT,
    call_uid       TEXT,
    result_status  TEXT,
    result_summary TEXT,
    result_output  BLOB,
    PRIMARY KEY (turn_seq, position),
    FOREIGN KEY (turn_seq, call_uid)
        REFERENCES tool_calls(turn_seq, call_uid) DEFERRABLE INITIALLY DEFERRED
);

CREATE TABLE IF NOT EXISTS tool_calls (
    turn_seq  INTEGER NOT NULL,
    step_pos  INTEGER NOT NULL,
    call_pos  INTEGER NOT NULL,
    call_uid  TEXT NOT NULL,
    name      TEXT NOT NULL,
    arguments BLOB,
    PRIMARY KEY (turn_seq, call_uid),
    UNIQUE (turn_seq, step_pos, call_pos),
    FOREIGN KEY (turn_seq, step_pos)
        REFERENCES turn_steps(turn_seq, position)
);
