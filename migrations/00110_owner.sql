-- +goose Up
-- Ownership by EasyOpen5GS (internal/owner, architecture §7.2).
--
-- owner_code: the node's open owner code (one row, id 1). secret is the
-- code's one-time secret sealed with the key-encryption key (never shown
-- again after the code was made); state is the protocol's view (failures,
-- the server nonces handed out, the nonces seen, the last core that
-- proved the code), JSON.
--
-- owner: the EasyOpen5GS core that owns this appliance (one row, id 1):
-- its instance ID and name, its nodes (JSON: API URL and certificate pin
-- each), the addresses it calls from (JSON CIDRs, the owner token's
-- allowed sources), and the service account (role owner) whose token it
-- holds. Both tables live in the management database, so an EasyDNS HA
-- pair (whose database is replicated) shares them.
CREATE TABLE owner_code (
  id          TINYINT UNSIGNED NOT NULL PRIMARY KEY,
  code_id     VARCHAR(32)   NOT NULL,
  secret      VARBINARY(256) NOT NULL,
  address     VARCHAR(64)   NOT NULL,
  fingerprint VARCHAR(128)  NOT NULL,
  created_at  DATETIME(6)   NOT NULL,
  expires_at  DATETIME(6)   NOT NULL,
  created_by  VARCHAR(128)  NOT NULL DEFAULT '',
  state       LONGTEXT      NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE owner (
  id               TINYINT UNSIGNED NOT NULL PRIMARY KEY,
  instance_id      VARCHAR(64)   NOT NULL,
  name             VARCHAR(128)  NOT NULL,
  product          VARCHAR(64)   NOT NULL DEFAULT '',
  version          VARCHAR(64)   NOT NULL DEFAULT '',
  nodes            TEXT          NOT NULL,
  caller_addresses TEXT          NOT NULL,
  account_id       BIGINT UNSIGNED NOT NULL,
  token_prefix     VARCHAR(16)   NOT NULL,
  claimed_at       DATETIME(6)   NOT NULL,
  claimed_from     VARCHAR(64)   NOT NULL DEFAULT '',
  updated_at       DATETIME(6)   NOT NULL,
  CONSTRAINT fk_owner_account FOREIGN KEY (account_id) REFERENCES users(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- +goose Down
DROP TABLE owner;
DROP TABLE owner_code;
