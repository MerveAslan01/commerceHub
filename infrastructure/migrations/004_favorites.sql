CREATE TABLE catalog.favorites (
 customer_id uuid NOT NULL,
 product_id uuid NOT NULL REFERENCES catalog.products(id) ON DELETE CASCADE,
 created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY (customer_id, product_id)
);
CREATE INDEX favorites_customer_created ON catalog.favorites(customer_id, created_at DESC, product_id);
CREATE INDEX favorites_product ON catalog.favorites(product_id);
