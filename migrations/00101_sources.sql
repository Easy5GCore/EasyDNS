-- +goose Up
-- Paired appliances (internal/sources): one row per EasyOpen5GS core (and,
-- later, EasyIMS) whose DNS manifest EasyDNS serves. EasyDNS is the link's
-- client: base_urls, the pinned appliance CA (ca_pem, pin) and the link's
-- id come from the pairing; the link token lives in the secret store
-- (token_secret names it) and never in this table.
--
-- manifest is the last DNS manifest received (GET /link/dns) with its
-- revision and ETag; accepted_manifest the one whose records the DNS plan
-- serves (equal to manifest under the auto policy once it merged without a
-- conflict; under hold, until an administrator approves). policy: auto
-- (deploy validated generated changes) or hold. state: linked,
-- unreachable, unlinked (the appliance revoked the link), trust_failed
-- (its certificate no longer matches the pinned CA) or error.
--
-- A high-availability core is one row: ha holds its nodes (JSON: each
-- node's API URL and its own pinned CA, learned from the core's api_nodes
-- over a trusted connection; its role, last answer, pin state and client
-- addresses as EasyDNS saw them), the node that answered last, and the
-- last full resync. Changes are told by manifest_hash (the content EasyDNS
-- serves), never by the core's revision, which can repeat or go back
-- after a failover; accepted_hash is the served manifest's.
CREATE TABLE dns_sources (
  id                VARCHAR(40)   NOT NULL PRIMARY KEY,
  kind              VARCHAR(16)   NOT NULL,
  instance_id       VARCHAR(64)   NOT NULL,
  name              VARCHAR(128)  NOT NULL,
  product           VARCHAR(64)   NOT NULL DEFAULT '',
  version           VARCHAR(64)   NOT NULL DEFAULT '',
  base_urls         TEXT          NOT NULL,
  ca_pem            TEXT          NOT NULL,
  pin               VARCHAR(128)  NOT NULL,
  link_id           VARCHAR(64)   NOT NULL,
  token_secret      VARCHAR(128)  NOT NULL,
  scopes            TEXT          NOT NULL,
  policy            VARCHAR(16)   NOT NULL DEFAULT 'auto',
  state             VARCHAR(24)   NOT NULL,
  paired_at         DATETIME(6)   NOT NULL,
  paired_by         VARCHAR(128)  NOT NULL DEFAULT '',
  last_heartbeat_at DATETIME(6)   NULL,
  last_sync_at      DATETIME(6)   NULL,
  last_error        TEXT          NULL,
  last_error_at     DATETIME(6)   NULL,
  peer_status       LONGTEXT      NULL,
  revision          BIGINT        NOT NULL DEFAULT 0,
  etag              VARCHAR(80)   NOT NULL DEFAULT '',
  manifest          LONGTEXT      NULL,
  accepted_revision BIGINT        NOT NULL DEFAULT 0,
  accepted_manifest LONGTEXT      NULL,
  accepted_at       DATETIME(6)   NULL,
  ha                LONGTEXT      NULL,
  manifest_hash     VARCHAR(80)   NOT NULL DEFAULT '',
  accepted_hash     VARCHAR(80)   NOT NULL DEFAULT '',
  UNIQUE KEY dns_sources_instance (kind, instance_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- +goose Down
DROP TABLE dns_sources;
