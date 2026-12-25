-- Where recordings and other files about a person are kept, until they are deleted.
CREATE TABLE files (
  id INTEGER PRIMARY KEY AUTOINCREMENT, study_id INTEGER NOT NULL REFERENCES studies(id) ON DELETE CASCADE,
  participant_id INTEGER NOT NULL REFERENCES participants(id) ON DELETE CASCADE,
  kind TEXT NOT NULL, location_enc BLOB, delete_by TEXT NOT NULL, created_at TEXT NOT NULL,
  deleted_at TEXT NOT NULL DEFAULT '', deleted_by TEXT NOT NULL DEFAULT ''
);
CREATE INDEX files_due ON files(deleted_at, delete_by);

-- Calls, meetings and letters that happened outside the kit.
CREATE TABLE contacts (
  id INTEGER PRIMARY KEY AUTOINCREMENT, participant_id INTEGER NOT NULL REFERENCES participants(id) ON DELETE CASCADE,
  how TEXT NOT NULL, happened_at TEXT NOT NULL, note_enc BLOB, author TEXT NOT NULL, created_at TEXT NOT NULL
);
CREATE INDEX contacts_who ON contacts(participant_id);

-- Requests from people about their own data. These outlive an erasure, without the note.
CREATE TABLE requests (
  id INTEGER PRIMARY KEY AUTOINCREMENT, participant_id INTEGER NOT NULL REFERENCES participants(id) ON DELETE CASCADE,
  kind TEXT NOT NULL, received_at TEXT NOT NULL, due_at TEXT NOT NULL, author TEXT NOT NULL,
  outcome TEXT NOT NULL DEFAULT '' CHECK (outcome IN ('','done','refused')), note_enc BLOB, closed_at TEXT NOT NULL DEFAULT ''
);

CREATE TABLE templates (
  id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL, subject TEXT NOT NULL, body TEXT NOT NULL, updated_at TEXT NOT NULL
);
INSERT INTO templates(name, subject, body, updated_at) VALUES
('Invitation', 'Would you take part in our research?', 'Dear {{name}},

We are running a study called {{study}} and would like to invite you to take part.

Taking part is voluntary. You can read more, decide, and choose a time here:
{{link}}

If you would prefer not to take part, you do not need to give a reason.', ''),
('Reminder', 'Your research session on {{session}}', 'Dear {{name}},

This is a reminder of your session for {{study}} on {{session}}.

If you can no longer come, or have changed your mind, please tell us. That is fine at any point.', ''),
('Thank you', 'Thank you for taking part', 'Dear {{name}},

Thank you for taking part in {{study}}. We are grateful for your time.

If you want to withdraw, or have a question about your information, please reply to this message.', '');
