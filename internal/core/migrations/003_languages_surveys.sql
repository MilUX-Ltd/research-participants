-- 'late' means someone booked too close to the session to need a reminder.
ALTER TABLE slots ADD COLUMN reminded_at TEXT NOT NULL DEFAULT '';
ALTER TABLE templates ADD COLUMN lang TEXT NOT NULL DEFAULT 'en';
ALTER TABLE templates ADD COLUMN reminder INTEGER NOT NULL DEFAULT 0;
UPDATE templates SET reminder=1 WHERE id=(SELECT min(id) FROM templates WHERE name='Reminder');
CREATE UNIQUE INDEX templates_reminder ON templates(lang) WHERE reminder=1;
ALTER TABLE messages ADD COLUMN lang TEXT NOT NULL DEFAULT 'en';

-- The language someone last used on their own page.
ALTER TABLE study_people ADD COLUMN lang TEXT NOT NULL DEFAULT 'en';
-- The language someone consented in and, if it was not English, the words they saw.
ALTER TABLE consents ADD COLUMN lang TEXT NOT NULL DEFAULT 'en';
ALTER TABLE consents ADD COLUMN shown TEXT NOT NULL DEFAULT '';

-- Keyed by the English text, so a translation lapses when the English changes.
CREATE TABLE translations (
  owner TEXT NOT NULL, lang TEXT NOT NULL, source TEXT NOT NULL, text TEXT NOT NULL, PRIMARY KEY (owner, lang, source)
);

CREATE TABLE surveys (
  id INTEGER PRIMARY KEY AUTOINCREMENT, study_id INTEGER NOT NULL REFERENCES studies(id) ON DELETE CASCADE,
  title TEXT NOT NULL, intro TEXT NOT NULL DEFAULT '', repeats INTEGER NOT NULL DEFAULT 0,
  status TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','open','closed')), created_at TEXT NOT NULL
);
ALTER TABLE questions ADD COLUMN survey_id INTEGER REFERENCES surveys(id) ON DELETE CASCADE; -- empty for the screener
CREATE TABLE survey_answers (
  id INTEGER PRIMARY KEY AUTOINCREMENT, survey_id INTEGER NOT NULL REFERENCES surveys(id) ON DELETE CASCADE,
  study_id INTEGER NOT NULL REFERENCES studies(id) ON DELETE CASCADE,
  participant_id INTEGER NOT NULL REFERENCES participants(id) ON DELETE CASCADE,
  answers_enc BLOB, recorded_by TEXT NOT NULL, answered_at TEXT NOT NULL
);
CREATE INDEX survey_answers_who ON survey_answers(survey_id, participant_id);

-- The identity at the single sign-on provider that an account is tied to.
ALTER TABLE users ADD COLUMN sso_subject TEXT NOT NULL DEFAULT '';
CREATE UNIQUE INDEX users_sso ON users(sso_subject) WHERE sso_subject<>'';
