-- Database objects other than tables: views, triggers, stored routines and events.
CREATE TABLE t_items (
  id INT UNSIGNED NOT NULL AUTO_INCREMENT,
  label VARCHAR(50) NOT NULL,
  qty INT NOT NULL DEFAULT 0,
  PRIMARY KEY (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE t_audit (
  id INT UNSIGNED NOT NULL AUTO_INCREMENT,
  item_id INT UNSIGNED NOT NULL,
  note VARCHAR(100) NOT NULL,
  PRIMARY KEY (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE VIEW v_stocked AS SELECT id, label, qty FROM t_items WHERE qty > 0;

-- Sorts before the table it reads, so views must be created after tables.
CREATE VIEW a_labels AS SELECT id, label FROM t_items;

CREATE TRIGGER trg_items_ai AFTER INSERT ON t_items
FOR EACH ROW INSERT INTO t_audit (item_id, note) VALUES (NEW.id, CONCAT('added ', NEW.label));

CREATE FUNCTION fn_double(x INT) RETURNS INT DETERMINISTIC RETURN x * 2;

CREATE PROCEDURE sp_restock(IN item INT, IN amount INT)
BEGIN
  UPDATE t_items SET qty = qty + amount WHERE id = item;
END;

CREATE EVENT ev_cleanup ON SCHEDULE AT '2030-01-01 00:00:00' DISABLE
DO DELETE FROM t_audit WHERE id < 0;

-- Rows are inserted last so the trigger populates t_audit during seeding.
INSERT INTO t_items (label, qty) VALUES ('alpha', 5), ('beta', 0), ('gamma', 12);
