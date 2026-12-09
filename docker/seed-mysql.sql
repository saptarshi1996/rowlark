-- Sample data for trying the app on the MySQL, MySQL 9 and MariaDB test
-- servers. Safe to run again: it replaces what it made. Load it with
-- scripts/seed-test-data.sh.
DROP VIEW IF EXISTS active_users;
DROP TABLE IF EXISTS orders;
DROP TABLE IF EXISTS users;
DROP TABLE IF EXISTS notes_nokey;
DROP TABLE IF EXISTS seed_digits;

CREATE TABLE seed_digits (d int PRIMARY KEY);
INSERT INTO seed_digits VALUES (0), (1), (2), (3), (4), (5), (6), (7), (8), (9);

CREATE TABLE users (
  id bigint AUTO_INCREMENT PRIMARY KEY,
  email varchar(100) NOT NULL UNIQUE,
  name varchar(100) NULL,
  plan varchar(10) NOT NULL DEFAULT 'free',
  balance decimal(12,2) NOT NULL DEFAULT 0,
  created_at datetime NOT NULL,
  is_active tinyint(1) NOT NULL DEFAULT 1,
  bio text NULL
);

-- 2,000 rows. Every 17th name is NULL and every 50th bio is long, so NULLs and
-- long values can be tried.
INSERT INTO users (email, name, plan, balance, created_at, is_active, bio)
SELECT CONCAT('user', n, '@example.com'),
       IF(n % 17 = 0, NULL, CONCAT('Person ', n)),
       ELT(1 + n % 3, 'free', 'pro', 'team'),
       ROUND((n * 37 % 10000) / 3, 2),
       TIMESTAMP('2024-01-01 00:00:00') + INTERVAL n HOUR,
       n % 5 <> 0,
       IF(n % 50 = 0, REPEAT('A long biography that goes on. ', 60), NULL)
FROM (SELECT a.d + 10 * b.d + 100 * c.d + 1000 * e.d + 1 AS n
      FROM seed_digits a, seed_digits b, seed_digits c, seed_digits e) AS numbers
WHERE n <= 2000
ORDER BY n;

CREATE TABLE orders (
  id int AUTO_INCREMENT PRIMARY KEY,
  user_id bigint NOT NULL,
  total decimal(10,2) NOT NULL,
  status enum('new', 'paid', 'shipped', 'refunded') NOT NULL DEFAULT 'new',
  placed_at timestamp NOT NULL DEFAULT CURRENT_TIMESTAMP,
  FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE
);

INSERT INTO orders (user_id, total, status, placed_at)
SELECT u.id, ROUND(u.id * 7 % 500 + 9.99, 2), ELT(1 + (u.id + s.d) % 4, 'new', 'paid', 'shipped', 'refunded'),
       u.created_at + INTERVAL s.d DAY
FROM users u JOIN seed_digits s ON s.d < 3
WHERE u.id <= 1000
ORDER BY u.id, s.d;

-- A table without a primary key: it opens read-only.
CREATE TABLE notes_nokey (a int, b text);
INSERT INTO notes_nokey VALUES (1, 'first'), (2, NULL), (2, 'same a twice'), (3, 'last');

CREATE VIEW active_users AS SELECT id, email, name, plan FROM users WHERE is_active;

DROP TABLE seed_digits;
