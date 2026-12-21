-- +goose Up
-- DNS plan deployments (internal/deploy). The draft and the plan in force
-- live in app_settings ("dns.plan"); every verified deployment is a version
-- in site_versions (history kind "dns").
--
-- dns_deploys: one row per deployment attempt. zones is what the attempt
-- rendered for each zone file (JSON [{zone, view, path, serial, hash,
-- changed}]); files the sha256 of each rendered file except keys.conf
-- (JSON [{path, sha256}]). The serials and hashes of the last verified row
-- are the renderer's Prior (a zone keeps its serial while its content is
-- unchanged); the highest serial any row wrote to a file is its floor (a
-- serial put back after a failed attempt is never reused). The last
-- verified row is the last known-good set. status: running, verified,
-- failed (refused or failed before named took it) or restored (installed,
-- failed verification, the previous files were put back).
CREATE TABLE dns_deploys (
  id          BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
  job_id      BIGINT UNSIGNED NULL,
  version_id  BIGINT UNSIGNED NULL,
  source      VARCHAR(32)     NOT NULL,
  status      VARCHAR(16)     NOT NULL,
  error       TEXT            NULL,
  actor_name  VARCHAR(128)    NOT NULL DEFAULT '',
  zones       LONGTEXT        NOT NULL,
  files       LONGTEXT        NOT NULL,
  started_at  DATETIME(6)     NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  finished_at DATETIME(6)     NULL,
  KEY dns_deploys_status (status, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- +goose Down
DROP TABLE dns_deploys;
