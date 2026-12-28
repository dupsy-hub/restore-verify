-- The shop's tables, with a day of past orders. Runs once, when the database
-- is first created.
CREATE TABLE customers (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name       text NOT NULL,
    email      text NOT NULL UNIQUE,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE orders (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    customer_id  bigint NOT NULL REFERENCES customers (id),
    amount_cents integer NOT NULL CHECK (amount_cents > 0),
    created_at   timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX orders_created_at ON orders (created_at);

INSERT INTO customers (name, email)
SELECT 'Customer ' || n, 'customer' || n || '@example.com'
FROM generate_series(1, 100) AS n;

INSERT INTO orders (customer_id, amount_cents, created_at)
SELECT 1 + (n % 100), 500 + (n * 37) % 20000, now() - interval '24 hours' + n * interval '86 seconds'
FROM generate_series(1, 1000) AS n;
