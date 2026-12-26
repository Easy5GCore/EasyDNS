-- +goose Up
-- Sessions opened by the owning EasyOpen5GS core for a person using
-- EasyManager's console (POST /owner/sso, GET /sso). The session belongs to
-- the owner's service account; sso_user, sso_display and sso_role say who
-- the person is and what role they were given (capped at the owner
-- account's rights). All NULL for an ordinary sign-in.
ALTER TABLE sessions
  ADD COLUMN sso_user    VARCHAR(64)  NULL,
  ADD COLUMN sso_display VARCHAR(128) NOT NULL DEFAULT '',
  ADD COLUMN sso_role    VARCHAR(32)  NULL;

-- +goose Down
ALTER TABLE sessions DROP COLUMN sso_role, DROP COLUMN sso_display, DROP COLUMN sso_user;
