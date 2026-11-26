CREATE SCHEMA IF NOT EXISTS identity;
CREATE SCHEMA IF NOT EXISTS catalog;
CREATE SCHEMA IF NOT EXISTS inventory;
CREATE SCHEMA IF NOT EXISTS orders;
CREATE SCHEMA IF NOT EXISTS payments;
CREATE SCHEMA IF NOT EXISTS notifications;

CREATE TABLE identity.users (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 email text UNIQUE NOT NULL,
 password_hash bytea NOT NULL,
 role text NOT NULL DEFAULT 'CUSTOMER' CHECK (role IN ('CUSTOMER','SELLER','ADMIN')),
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE identity.sessions (
 token_hash bytea PRIMARY KEY,
 user_id uuid NOT NULL REFERENCES identity.users(id),
 family uuid NOT NULL DEFAULT gen_random_uuid(),
 expires_at timestamptz NOT NULL,
 rotated_at timestamptz,
 revoked_at timestamptz
);
CREATE INDEX sessions_family ON identity.sessions(family);
CREATE INDEX sessions_user ON identity.sessions(user_id);

CREATE TABLE catalog.categories (slug text PRIMARY KEY, name text NOT NULL);
CREATE TABLE catalog.products (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 seller_id uuid NOT NULL,
 category text NOT NULL REFERENCES catalog.categories(slug),
 name text NOT NULL,
 description text NOT NULL DEFAULT '',
 image text NOT NULL DEFAULT '',
 active boolean NOT NULL DEFAULT true,
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX products_browse ON catalog.products(category,created_at DESC) WHERE active;
CREATE INDEX products_seller ON catalog.products(seller_id,created_at DESC);
CREATE TABLE catalog.variants (
 sku text PRIMARY KEY,
 product_id uuid NOT NULL REFERENCES catalog.products(id),
 label text NOT NULL,
 price bigint NOT NULL CHECK (price BETWEEN 1 AND 100000000)
);
CREATE INDEX variants_product ON catalog.variants(product_id);

CREATE TABLE inventory.stock (
 sku text PRIMARY KEY,
 seller_id uuid NOT NULL,
 available integer NOT NULL CHECK (available >= 0)
);
CREATE TABLE inventory.reservations (
 order_id uuid PRIMARY KEY,
 items jsonb NOT NULL,
 status text NOT NULL CHECK (status IN ('HELD','RELEASED','COMMITTED','REJECTED')),
 expires_at timestamptz NOT NULL
);
CREATE INDEX reservations_expiry ON inventory.reservations(expires_at) WHERE status='HELD';
CREATE TABLE inventory.movements (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 sku text NOT NULL REFERENCES inventory.stock(sku),
 order_id uuid,
 delta integer NOT NULL,
 reason text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE orders.orders (
 id uuid PRIMARY KEY,
 customer_id uuid NOT NULL,
 email text NOT NULL,
 idempotency_key text NOT NULL,
 request_hash bytea NOT NULL,
 total bigint NOT NULL CHECK(total > 0),
 status text NOT NULL CHECK (status IN ('PENDING','STOCK_RESERVED','PAYMENT_PENDING','PAID','CONFIRMED','CANCELLED','FAILED','COMPLETED')),
 scenario text NOT NULL CHECK (scenario IN ('success','failure','timeout')),
 created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(customer_id,idempotency_key)
);
CREATE INDEX orders_customer ON orders.orders(customer_id,created_at DESC);
CREATE TABLE orders.items (
 order_id uuid NOT NULL REFERENCES orders.orders(id),
 sku text NOT NULL,
 seller_id uuid NOT NULL,
 name text NOT NULL,
 price bigint NOT NULL CHECK(price > 0),
 quantity integer NOT NULL CHECK(quantity BETWEEN 1 AND 99),
 PRIMARY KEY(order_id,sku)
);
CREATE INDEX order_items_seller ON orders.items(seller_id,order_id);
CREATE TABLE orders.audit (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 order_id uuid NOT NULL REFERENCES orders.orders(id),
 status text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE payments.payments (
 order_id uuid PRIMARY KEY,
 amount bigint NOT NULL CHECK(amount > 0),
 status text NOT NULL CHECK(status IN ('SUCCESS','FAILURE','TIMEOUT','CANCELLED','REFUNDED')),
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE payments.refunds (
 order_id uuid PRIMARY KEY REFERENCES payments.payments(order_id),
 amount bigint NOT NULL CHECK(amount > 0),
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE notifications.messages (
 event_id uuid PRIMARY KEY,
 order_id uuid NOT NULL,
 kind text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now()
);
DO $migration$
DECLARE service text;
BEGIN
 FOREACH service IN ARRAY ARRAY['identity','catalog','inventory','orders','payments','notifications'] LOOP
  EXECUTE format('CREATE TABLE %I.outbox (id uuid PRIMARY KEY DEFAULT gen_random_uuid(), kind text NOT NULL, payload jsonb NOT NULL, created_at timestamptz NOT NULL DEFAULT now(), published_at timestamptz)', service);
  EXECUTE format('CREATE INDEX ON %I.outbox(created_at,id) WHERE published_at IS NULL', service);
  EXECUTE format('CREATE TABLE %I.inbox (event_id uuid PRIMARY KEY, processed_at timestamptz NOT NULL DEFAULT now())', service);
 END LOOP;
END
$migration$;
CREATE TABLE payments.cancelled_orders(order_id uuid PRIMARY KEY);
