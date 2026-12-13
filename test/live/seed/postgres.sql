CREATE SCHEMA analytics;

CREATE TABLE customers (
  id          bigserial PRIMARY KEY,
  email       text NOT NULL UNIQUE,
  full_name   text,
  country     char(2),
  is_active   boolean,
  balance     numeric(14,4) NOT NULL DEFAULT 0,
  created_at  timestamptz NOT NULL DEFAULT now(),
  api_token   text
);
INSERT INTO customers (email, full_name, country, is_active, balance, created_at, api_token)
SELECT 'user' || g || '@example.test',
       'Customer ' || g,
       (ARRAY['US','FR','DE','JP','BR','CM'])[1 + g % 6],
       CASE WHEN g % 10 = 0 THEN NULL ELSE g % 3 <> 0 END,
       round((g * 13.37)::numeric % 100000, 4),
       timestamptz '2025-01-01 00:00:00+00' + (g || ' minutes')::interval,
       'zq-hidden-' || g
FROM generate_series(1, 100000) g;

CREATE TABLE orders (
  id           bigserial PRIMARY KEY,
  customer_id  bigint NOT NULL REFERENCES customers(id),
  total        numeric(12,2) NOT NULL,
  status       text NOT NULL,
  placed_at    timestamptz NOT NULL
);
INSERT INTO orders (customer_id, total, status, placed_at)
SELECT 1 + (g * 7) % 100000, (g % 997) + 0.99,
       (ARRAY['pending','paid','shipped','refunded'])[1 + g % 4],
       timestamptz '2025-06-01 00:00:00+00' + (g || ' seconds')::interval
FROM generate_series(1, 200000) g;
CREATE INDEX orders_customer_idx ON orders(customer_id);

CREATE TABLE edge_types (
  id           bigint PRIMARY KEY,
  big          bigint,
  exact        numeric(30,10),
  flag         boolean,
  raw          bytea,
  span         interval,
  pt           point,
  doc          jsonb,
  uid          uuid,
  day          date,
  at           timestamptz,
  label        text
);
INSERT INTO edge_types VALUES
  (9007199254740993, 9007199254740993, 12345678901234567890.0123456789, NULL, '\xdeadbeef00ff', '1 day 02:03:04', '(1.5,-2.25)', '{"a":[1,2,{"b":null}],"n":9007199254740993}', 'a0eebc99-9c0b-4ef8-bb6d-6bb9bd380a11', '2026-01-01', '2026-03-29 01:30:00+00', '  leading and trailing  '),
  (2, -9223372036854775808, 0.0000000001, true, '', '-3 months', '(0,0)', '[]', NULL, '1970-01-01', NULL, 'héllo wörld — 日本語 — 🚀🔥 — مرحبا'),
  (3, NULL, NULL, false, NULL, NULL, NULL, 'null', NULL, NULL, NULL, ''),
  (4, 0, -1.5, NULL, '\x00', '0', '(1e10,1e-10)', '{"quote":"he said \"hi\"","tab":"a\tb","nl":"a\nb"}', gen_random_uuid(), 'infinity', '-infinity', '=cmd|'' /C calc''!A0');

CREATE TABLE wide_table (id serial PRIMARY KEY);
DO $$
DECLARE i int;
BEGIN
  FOR i IN 1..150 LOOP
    EXECUTE format('ALTER TABLE wide_table ADD COLUMN col_%s text DEFAULT %L', i, 'value ' || i);
  END LOOP;
END $$;
INSERT INTO wide_table (id) SELECT g FROM generate_series(1, 500) g;

CREATE TABLE empty_table (id int PRIMARY KEY, note text);
CREATE TABLE "Mixed Case Table" ("Weird Column" text, "select" int);
INSERT INTO "Mixed Case Table" VALUES ('quoted identifiers', 1);

CREATE VIEW analytics.revenue_by_country AS
  SELECT c.country, count(o.id) AS orders, sum(o.total) AS revenue
  FROM orders o JOIN customers c ON c.id = o.customer_id
  GROUP BY c.country;

CREATE FUNCTION analytics.slow(seconds int) RETURNS int LANGUAGE plpgsql AS $$
BEGIN
  PERFORM pg_sleep(seconds);
  RETURN seconds;
END;
$$;

-- ER-diagram scale: FK-linked table clusters, a shared lookup, a composite
-- key, and FK-less tables that must not stack into one tall column.
CREATE SCHEMA erd;
CREATE TABLE erd.currencies (code char(3) PRIMARY KEY, name text NOT NULL);
DO $$
DECLARE k int; j int;
BEGIN
  FOR k IN 1..13 LOOP
    FOR j IN 1..10 LOOP
      EXECUTE format(
        'CREATE TABLE erd.c%s_t%s (id bigint PRIMARY KEY, name text, amount numeric(12,2), currency char(3), parent_id bigint, sibling_id bigint, created_at timestamptz DEFAULT now())',
        k, j);
      IF j > 1 THEN
        EXECUTE format('ALTER TABLE erd.c%s_t%s ADD CONSTRAINT c%s_t%s_parent FOREIGN KEY (parent_id) REFERENCES erd.c%s_t%s(id)', k, j, k, j, k, j / 2);
      END IF;
      IF j > 2 AND j % 3 = 0 THEN
        EXECUTE format('ALTER TABLE erd.c%s_t%s ADD CONSTRAINT c%s_t%s_sibling FOREIGN KEY (sibling_id) REFERENCES erd.c%s_t%s(id)', k, j, k, j, k, j - 1);
      END IF;
    END LOOP;
    IF k <= 3 THEN
      EXECUTE format('ALTER TABLE erd.c%s_t1 ADD CONSTRAINT c%s_t1_currency FOREIGN KEY (currency) REFERENCES erd.currencies(code)', k, k);
    END IF;
  END LOOP;
  FOR j IN 1..28 LOOP
    EXECUTE format('CREATE TABLE erd.lookup_%s (id int PRIMARY KEY, label text NOT NULL)', j);
  END LOOP;
END $$;
CREATE TABLE erd.shipments (region text, seq int, note text, PRIMARY KEY (region, seq));
CREATE TABLE erd.shipment_events (id bigserial PRIMARY KEY, region text, seq int,
  FOREIGN KEY (region, seq) REFERENCES erd.shipments(region, seq));

CREATE TABLE live_seed_done (ok boolean);
INSERT INTO live_seed_done VALUES (true);
