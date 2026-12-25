-- Sign-ups that a person decides on, and the questions a panel asks.
ALTER TABLE panels ADD COLUMN approve INTEGER NOT NULL DEFAULT 0;
ALTER TABLE panel_members ADD COLUMN state TEXT NOT NULL DEFAULT 'member' CHECK (state IN ('member','waiting','declined'));
ALTER TABLE panel_members ADD COLUMN outcome TEXT NOT NULL DEFAULT '' CHECK (outcome IN ('','qualifies','does_not_qualify'));
ALTER TABLE panel_members ADD COLUMN answers_enc BLOB;
ALTER TABLE panel_members ADD COLUMN decided_at TEXT NOT NULL DEFAULT '';
CREATE TABLE panel_questions (
  id INTEGER PRIMARY KEY AUTOINCREMENT, panel_id INTEGER NOT NULL REFERENCES panels(id) ON DELETE CASCADE,
  label TEXT NOT NULL, kind TEXT NOT NULL CHECK (kind IN ('text','number','single','multiple')),
  options TEXT NOT NULL DEFAULT '', accept TEXT NOT NULL DEFAULT '', required INTEGER NOT NULL DEFAULT 0,
  sensitive INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE panel_messages (
  id INTEGER PRIMARY KEY AUTOINCREMENT, panel_id INTEGER NOT NULL REFERENCES panels(id) ON DELETE CASCADE,
  participant_id INTEGER NOT NULL REFERENCES participants(id) ON DELETE CASCADE,
  audience TEXT NOT NULL, subject_enc BLOB, body_enc BLOB,
  status TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','sent','sent_by_hand','failed')),
  error TEXT NOT NULL DEFAULT '', author TEXT NOT NULL, created_at TEXT NOT NULL, sent_at TEXT NOT NULL DEFAULT ''
);
CREATE INDEX panel_messages_who ON panel_messages(panel_id, participant_id);

-- An organisation's own fields. The values are inside each person's encrypted details.
CREATE TABLE fields (
  id INTEGER PRIMARY KEY AUTOINCREMENT, label TEXT NOT NULL UNIQUE COLLATE NOCASE, choices TEXT NOT NULL DEFAULT ''
);
