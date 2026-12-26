-- +goose Up
-- Ownership by EasyManager (internal/owner): the owner transfer.
--
-- owner_code.transfer_to / transfer_from: a code made by the owner's
-- transfer (POST /owner/transfer) names the product that may claim it
-- ("easymanager") and the instance ID of the owner that made it; an empty
-- transfer_to is an ordinary code for an unowned node.
--
-- owner_delegate: the previous owner (the EasyOpen5GS core) after a manager
-- claimed the node by a transfer: one row, id 1, the same columns as
-- owner. Its service account keeps its token and holds the built-in role
-- core-delegate. A release by the manager moves this row back into owner.
ALTER TABLE owner_code
  ADD COLUMN transfer_to   VARCHAR(32) NOT NULL DEFAULT '',
  ADD COLUMN transfer_from VARCHAR(64) NOT NULL DEFAULT '';

CREATE TABLE owner_delegate (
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
  CONSTRAINT fk_owner_delegate_account FOREIGN KEY (account_id) REFERENCES users(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- +goose Down
DROP TABLE owner_delegate;
ALTER TABLE owner_code DROP COLUMN transfer_to, DROP COLUMN transfer_from;
