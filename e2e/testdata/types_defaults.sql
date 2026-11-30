-- Columns with an expression default. MySQL 8 reports these as DEFAULT_GENERATED, but they are ordinary
-- writable columns holding data, so every explicit value below must survive a backup and restore.
CREATE TABLE t_defaults (
  id INT UNSIGNED NOT NULL,
  created TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  uid VARCHAR(36) DEFAULT (UUID()),
  n INT DEFAULT 5,
  PRIMARY KEY (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

INSERT INTO t_defaults (id, created, updated, uid, n) VALUES
  (1, '2001-02-03 04:05:06', '2002-03-04 05:06:07', 'fixed-uuid-1', 9),
  (2, '2010-11-12 13:14:15', '2011-12-13 14:15:16', 'fixed-uuid-2', NULL);
