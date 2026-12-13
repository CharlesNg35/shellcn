SET SESSION cte_max_recursion_depth = 200000;

CREATE TABLE customers (
  id         BIGINT AUTO_INCREMENT PRIMARY KEY,
  email      VARCHAR(255) NOT NULL UNIQUE,
  full_name  VARCHAR(255),
  country    CHAR(2),
  is_active  TINYINT(1),
  balance    DECIMAL(14,4) NOT NULL DEFAULT 0,
  created_at DATETIME(6) NOT NULL,
  api_token  VARCHAR(64)
) CHARACTER SET utf8mb4;

INSERT INTO customers (email, full_name, country, is_active, balance, created_at, api_token)
WITH RECURSIVE seq(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM seq WHERE n < 100000)
SELECT CONCAT('user', n, '@example.test'), CONCAT('Customer ', n),
       ELT(1 + n % 6, 'US','FR','DE','JP','BR','CM'),
       IF(n % 10 = 0, NULL, n % 3 <> 0),
       ROUND(MOD(n * 13.37, 100000), 4),
       TIMESTAMP('2025-01-01') + INTERVAL n MINUTE,
       CONCAT('zq-hidden-', n)
FROM seq;

CREATE TABLE orders (
  id          BIGINT AUTO_INCREMENT PRIMARY KEY,
  customer_id BIGINT NOT NULL,
  total       DECIMAL(12,2) NOT NULL,
  status      ENUM('pending','paid','shipped','refunded') NOT NULL,
  placed_at   DATETIME NOT NULL,
  FOREIGN KEY (customer_id) REFERENCES customers(id)
);
INSERT INTO orders (customer_id, total, status, placed_at)
WITH RECURSIVE seq(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM seq WHERE n < 100000)
SELECT 1 + MOD(n * 7, 100000), MOD(n, 997) + 0.99, ELT(1 + n % 4, 'pending','paid','shipped','refunded'),
       TIMESTAMP('2025-06-01') + INTERVAL n SECOND
FROM seq;

CREATE TABLE edge_types (
  id     BIGINT UNSIGNED PRIMARY KEY,
  big    BIGINT,
  exact  DECIMAL(30,10),
  flag   TINYINT(1),
  raw    VARBINARY(64),
  doc    JSON,
  day    DATE,
  at     TIMESTAMP NULL,
  span   TIME,
  label  VARCHAR(255)
) CHARACTER SET utf8mb4;
INSERT INTO edge_types VALUES
  (18446744073709551615, 9007199254740993, 12345678901234567890.0123456789, NULL, UNHEX('DEADBEEF00FF'), '{"a":[1,2,{"b":null}],"n":9007199254740993}', '2026-01-01', '2026-03-29 01:30:00', '-838:59:59', '  leading and trailing  '),
  (2, -9223372036854775808, 0.0000000001, 1, '', '[]', '1970-01-01', NULL, '00:00:00', 'héllo wörld — 日本語 — 🚀🔥 — مرحبا'),
  (3, NULL, NULL, 0, NULL, 'null', NULL, NULL, NULL, ''),
  (4, 0, -1.5, NULL, UNHEX('00'), '{"quote":"he said \\"hi\\""}', '2000-02-29', '2038-01-19 03:14:07', '12:34:56', '=cmd|'' /C calc''!A0');

CREATE TABLE empty_table (id INT PRIMARY KEY, note TEXT);
CREATE TABLE `Mixed Case Table` (`Weird Column` TEXT, `select` INT);
INSERT INTO `Mixed Case Table` VALUES ('quoted identifiers', 1);

CREATE VIEW revenue_by_country AS
  SELECT c.country, COUNT(o.id) AS orders, SUM(o.total) AS revenue
  FROM orders o JOIN customers c ON c.id = o.customer_id
  GROUP BY c.country;

CREATE TABLE live_seed_done (ok BOOLEAN);
INSERT INTO live_seed_done VALUES (true);
