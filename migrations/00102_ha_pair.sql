-- +goose Up
-- The HA pair deploy (internal/hasync), kept by the active node of an
-- EasyDNS pair: whether its standby serves the DNS version in force. One
-- row (id 1). degraded is set when the standby did not follow a deployment
-- (unreachable, its render failed, replication behind, a serial that
-- differs) and cleared when a later render serves the version; reason is
-- why in words, reason_code as hapeer.PairState says it (peer_lost,
-- unreachable, render_failed, replication_behind, serial_mismatch,
-- timeout); since is when it became degraded. version is the DNS version the standby last
-- served, standby_node the node (a or b) it was asked of (a row of the
-- other node's time as active is not this pair state), last_status the
-- standby's last render report (hapeer.RenderStatus; never a key).
CREATE TABLE ha_pair_state (
  id           TINYINT UNSIGNED NOT NULL PRIMARY KEY,
  degraded     BOOLEAN          NOT NULL DEFAULT FALSE,
  reason       VARCHAR(1000)    NOT NULL DEFAULT '',
  reason_code  VARCHAR(32)      NOT NULL DEFAULT '',
  since        DATETIME(6)      NULL,
  version      BIGINT UNSIGNED  NOT NULL DEFAULT 0,
  standby_node CHAR(1)          NOT NULL DEFAULT '',
  last_status  LONGTEXT         NULL,
  updated      DATETIME(6)      NOT NULL DEFAULT CURRENT_TIMESTAMP(6)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- +goose Down
DROP TABLE ha_pair_state;
