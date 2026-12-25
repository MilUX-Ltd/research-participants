-- Each study has its own rules. Until now one set covered the whole kit, so every
-- study starts with what was in force. A control that is missing here takes its
-- government value.
CREATE TABLE study_rules (
  study_id INTEGER NOT NULL REFERENCES studies(id) ON DELETE CASCADE,
  key TEXT NOT NULL, value TEXT NOT NULL, PRIMARY KEY (study_id, key)
);
INSERT INTO study_rules(study_id, key, value)
  SELECT s.id, substr(k.key, 8), CAST(k.value AS TEXT) FROM studies s, settings k WHERE k.key IN (
    'policy.require_ethics', 'policy.require_gatekeeper', 'policy.require_consent', 'policy.incentive_approval',
    'policy.rest_days', 'policy.reminders', 'policy.reminder_hours', 'policy.ai_read_screener',
    'policy.ai_read_surveys', 'policy.ai_read_consent', 'policy.ai_read_sessions', 'policy.ai_read_incentives',
    'policy.ai_read_messages', 'policy.ai_write_recruitment', 'policy.ai_write_sessions', 'policy.ai_write_messages',
    'policy.ai_write_incentives', 'policy.sensitive_questions', 'policy.retention_months', 'policy.public_forms',
    'policy.outbound_email', 'policy.ai_require_consent', 'policy.ai_read_profile', 'policy.ai_read_contact',
    'policy.ai_read_notes', 'policy.ai_write_studies');
-- AI was a switch for the whole kit, with another for each study.
INSERT INTO study_rules(study_id, key, value)
  SELECT s.id, 'ai_in_study', CAST(k.value AS TEXT) FROM studies s, settings k WHERE k.key = 'policy.ai_enabled';
-- These now belong only to studies.
DELETE FROM settings WHERE key IN ('policy.ai_new_studies',
    'policy.require_ethics', 'policy.require_gatekeeper', 'policy.require_consent', 'policy.incentive_approval',
    'policy.rest_days', 'policy.reminders', 'policy.reminder_hours', 'policy.ai_read_screener',
    'policy.ai_read_surveys', 'policy.ai_read_consent', 'policy.ai_read_sessions', 'policy.ai_read_incentives',
    'policy.ai_read_messages', 'policy.ai_write_recruitment', 'policy.ai_write_sessions', 'policy.ai_write_messages',
    'policy.ai_write_incentives');
