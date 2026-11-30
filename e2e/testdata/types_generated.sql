CREATE TABLE t_generated (
  id INT UNSIGNED NOT NULL,
  name VARCHAR(50) NOT NULL,
  is_empty TINYINT(1) GENERATED ALWAYS AS (name = '') STORED,
  name_len INT GENERATED ALWAYS AS (CHAR_LENGTH(name)) VIRTUAL,
  PRIMARY KEY (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

INSERT INTO t_generated (id, name) VALUES
  (1, 'abc'),
  (2, ''),
  (3, '日本語');
