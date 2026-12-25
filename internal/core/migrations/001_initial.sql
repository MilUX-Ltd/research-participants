-- Columns ending in _enc hold ciphertext (see crypto.go). Everything that can
-- identify a participant lives in one of those.
CREATE TABLE settings (key TEXT PRIMARY KEY, value BLOB NOT NULL);

CREATE TABLE users (
  id INTEGER PRIMARY KEY, email TEXT NOT NULL UNIQUE COLLATE NOCASE, name TEXT NOT NULL,
  role TEXT NOT NULL CHECK (role IN ('admin','researcher')),
  password TEXT NOT NULL, totp_enc BLOB, totp_on INTEGER NOT NULL DEFAULT 0, totp_step INTEGER NOT NULL DEFAULT 0,
  disabled INTEGER NOT NULL DEFAULT 0, failures INTEGER NOT NULL DEFAULT 0,
  locked_until TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL
);
CREATE TABLE web_sessions (
  hash TEXT PRIMARY KEY, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  mfa_done INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL, seen_at TEXT NOT NULL
);
CREATE TABLE api_tokens (
  id INTEGER PRIMARY KEY, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  name TEXT NOT NULL, hash TEXT NOT NULL UNIQUE, created_at TEXT NOT NULL,
  expires_at TEXT NOT NULL, used_at TEXT NOT NULL DEFAULT '', revoked_at TEXT NOT NULL DEFAULT ''
);

CREATE TABLE participants (
  id INTEGER PRIMARY KEY AUTOINCREMENT, identity_enc BLOB, email_index TEXT UNIQUE,
  role TEXT NOT NULL DEFAULT '', affiliation TEXT NOT NULL DEFAULT '', region TEXT NOT NULL DEFAULT '', tags TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active','paused','do_not_contact','erased')),
  ai_ok TEXT NOT NULL DEFAULT 'unasked' CHECK (ai_ok IN ('yes','no','unasked')),
  ai_no_at TEXT NOT NULL DEFAULT '', -- when they last refused AI, here or in any study
  source TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, review_at TEXT NOT NULL
);
CREATE TABLE panels (
  id INTEGER PRIMARY KEY, name TEXT NOT NULL, description TEXT NOT NULL DEFAULT '', privacy TEXT NOT NULL DEFAULT '',
  token TEXT NOT NULL UNIQUE, open INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL
);
CREATE TABLE panel_members (
  panel_id INTEGER NOT NULL REFERENCES panels(id) ON DELETE CASCADE,
  participant_id INTEGER NOT NULL REFERENCES participants(id) ON DELETE CASCADE,
  joined_at TEXT NOT NULL, PRIMARY KEY (panel_id, participant_id)
);

CREATE TABLE studies (
  id INTEGER PRIMARY KEY AUTOINCREMENT, title TEXT NOT NULL, purpose TEXT NOT NULL DEFAULT '', method TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','recruiting','fieldwork','analysis','closed')),
  target INTEGER NOT NULL DEFAULT 0, controller TEXT NOT NULL DEFAULT '', lawful_basis TEXT NOT NULL DEFAULT '',
  ethics_status TEXT NOT NULL DEFAULT 'not_assessed' CHECK (ethics_status IN ('not_assessed','not_required','in_review','approved','refused')),
  ethics_ref TEXT NOT NULL DEFAULT '', gatekeeper TEXT NOT NULL DEFAULT '', ai_allowed INTEGER NOT NULL DEFAULT 0,
  screener_token TEXT NOT NULL UNIQUE, created_at TEXT NOT NULL, closed_at TEXT NOT NULL DEFAULT '',
  review_at TEXT NOT NULL DEFAULT '', purged_at TEXT NOT NULL DEFAULT ''
);
CREATE TABLE study_members (
  study_id INTEGER NOT NULL REFERENCES studies(id) ON DELETE CASCADE,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, PRIMARY KEY (study_id, user_id)
);
CREATE TABLE questions (
  id INTEGER PRIMARY KEY, study_id INTEGER NOT NULL REFERENCES studies(id) ON DELETE CASCADE,
  label TEXT NOT NULL, kind TEXT NOT NULL CHECK (kind IN ('text','number','single','multiple')),
  options TEXT NOT NULL DEFAULT '', accept TEXT NOT NULL DEFAULT '', required INTEGER NOT NULL DEFAULT 0,
  sensitive INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE study_people (
  study_id INTEGER NOT NULL REFERENCES studies(id) ON DELETE CASCADE,
  participant_id INTEGER NOT NULL REFERENCES participants(id) ON DELETE CASCADE,
  stage TEXT NOT NULL DEFAULT 'added' CHECK (stage IN ('added','applied','shortlisted','invited','booked','took_part','not_selected','declined','withdrawn')),
  outcome TEXT NOT NULL DEFAULT '' CHECK (outcome IN ('','qualifies','does_not_qualify')),
  answers_enc BLOB, token_hash TEXT UNIQUE, token_enc BLOB, added_at TEXT NOT NULL,
  PRIMARY KEY (study_id, participant_id)
);
CREATE TABLE consent_forms (
  id INTEGER PRIMARY KEY, study_id INTEGER NOT NULL REFERENCES studies(id) ON DELETE CASCADE,
  version INTEGER NOT NULL, title TEXT NOT NULL, info TEXT NOT NULL, statements TEXT NOT NULL,
  published_at TEXT NOT NULL, UNIQUE (study_id, version)
);
CREATE TABLE consents (
  id INTEGER PRIMARY KEY, study_id INTEGER NOT NULL REFERENCES studies(id) ON DELETE CASCADE,
  participant_id INTEGER NOT NULL REFERENCES participants(id) ON DELETE CASCADE,
  form_id INTEGER NOT NULL REFERENCES consent_forms(id), status TEXT NOT NULL CHECK (status IN ('given','declined','withdrawn')),
  answers TEXT NOT NULL, ai TEXT NOT NULL DEFAULT 'unasked', signature_enc BLOB, method TEXT NOT NULL, recorded_by TEXT NOT NULL,
  decided_at TEXT NOT NULL, withdrawn_at TEXT NOT NULL DEFAULT ''
);
CREATE INDEX consents_who ON consents(study_id, participant_id, id);
CREATE TABLE slots (
  id INTEGER PRIMARY KEY, study_id INTEGER NOT NULL REFERENCES studies(id) ON DELETE CASCADE,
  starts_at TEXT NOT NULL, minutes INTEGER NOT NULL, location TEXT NOT NULL DEFAULT '',
  participant_id INTEGER REFERENCES participants(id) ON DELETE SET NULL,
  status TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open','booked','done','no_show','cancelled'))
);
CREATE TABLE incentives (
  id INTEGER PRIMARY KEY, study_id INTEGER NOT NULL REFERENCES studies(id) ON DELETE CASCADE,
  participant_id INTEGER NOT NULL REFERENCES participants(id) ON DELETE CASCADE,
  pence INTEGER NOT NULL, kind TEXT NOT NULL, status TEXT NOT NULL DEFAULT 'due' CHECK (status IN ('due','approved','given','declined')),
  reference TEXT NOT NULL DEFAULT '', updated_at TEXT NOT NULL
);
CREATE TABLE messages (
  id INTEGER PRIMARY KEY, study_id INTEGER NOT NULL REFERENCES studies(id) ON DELETE CASCADE,
  participant_id INTEGER NOT NULL REFERENCES participants(id) ON DELETE CASCADE,
  subject_enc BLOB, body_enc BLOB, status TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','sent','sent_by_hand','failed')),
  error TEXT NOT NULL DEFAULT '', author TEXT NOT NULL, created_at TEXT NOT NULL, sent_at TEXT NOT NULL DEFAULT ''
);
CREATE TABLE proposals (
  id INTEGER PRIMARY KEY, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, assistant TEXT NOT NULL,
  action TEXT NOT NULL, args_enc BLOB, summary_enc BLOB, status TEXT NOT NULL DEFAULT 'waiting' CHECK (status IN ('waiting','approved','rejected')),
  created_at TEXT NOT NULL, decided_by TEXT NOT NULL DEFAULT '', decided_at TEXT NOT NULL DEFAULT ''
);
CREATE TABLE audit (
  id INTEGER PRIMARY KEY, at TEXT NOT NULL, actor TEXT NOT NULL, via TEXT NOT NULL,
  action TEXT NOT NULL, object TEXT NOT NULL, detail TEXT NOT NULL, hash TEXT NOT NULL
);
CREATE TRIGGER audit_no_update BEFORE UPDATE ON audit BEGIN SELECT RAISE(ABORT, 'the audit log cannot be changed'); END;
CREATE TRIGGER audit_no_delete BEFORE DELETE ON audit BEGIN SELECT RAISE(ABORT, 'the audit log cannot be changed'); END;
