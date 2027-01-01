CREATE TABLE order_items (
  id BIGINT PRIMARY KEY,
  order_id BIGINT NOT NULL REFERENCES orders(id) ON DELETE RESTRICT,
  unit_price_cents BIGINT NOT NULL,
  quantity INT NOT NULL,
  total_cents BIGINT NOT NULL
);

CREATE TABLE member_profiles (
  id BIGINT PRIMARY KEY,
  email TEXT NOT NULL,
  is_verified BOOLEAN NOT NULL DEFAULT FALSE,
  verified_at TIMESTAMPTZ
);

CREATE TABLE order_items_computed (
  id BIGINT PRIMARY KEY,
  order_id BIGINT NOT NULL REFERENCES orders(id) ON DELETE RESTRICT,
  unit_price_cents BIGINT NOT NULL CHECK (unit_price_cents >= 0),
  quantity INT NOT NULL CHECK (quantity > 0),
  total_cents BIGINT GENERATED ALWAYS AS (unit_price_cents * quantity) STORED
);

CREATE TABLE member_profiles_checked (
  id BIGINT PRIMARY KEY,
  email TEXT NOT NULL,
  is_verified BOOLEAN NOT NULL DEFAULT FALSE,
  verified_at TIMESTAMPTZ,
  CHECK (is_verified = (verified_at IS NOT NULL))
);

CREATE TABLE comments (
  id BIGINT PRIMARY KEY,
  author_id BIGINT NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
  target_type TEXT NOT NULL,
  target_id BIGINT NOT NULL,
  body TEXT NOT NULL
);

CREATE TABLE uploaded_assets (
  id BIGINT PRIMARY KEY,
  post_id BIGINT REFERENCES posts(id) ON DELETE RESTRICT,
  comment_id BIGINT REFERENCES comments(id) ON DELETE RESTRICT,
  message_id BIGINT REFERENCES messages(id) ON DELETE RESTRICT,
  storage_key TEXT NOT NULL
);

CREATE TABLE uploaded_assets_checked (
  id BIGINT PRIMARY KEY,
  post_id BIGINT REFERENCES posts(id) ON DELETE RESTRICT,
  comment_id BIGINT REFERENCES comments(id) ON DELETE RESTRICT,
  storage_key TEXT NOT NULL
);

ALTER TABLE uploaded_assets_checked
  ADD CONSTRAINT one_owner CHECK ((post_id IS NOT NULL)::int + (comment_id IS NOT NULL)::int = 1);

CREATE TABLE audit_logs (
  id BIGINT PRIMARY KEY,
  actor_id BIGINT REFERENCES users(id) ON DELETE SET NULL,
  target_type TEXT NOT NULL,
  target_id TEXT NOT NULL,
  action TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE support_tickets (
  id BIGINT PRIMARY KEY,
  created_by_id BIGINT REFERENCES users(id) ON DELETE SET NULL,
  assigned_to_id BIGINT REFERENCES users(id) ON DELETE SET NULL,
  title TEXT NOT NULL
);

CREATE TABLE invoices (
  id BIGINT PRIMARY KEY,
  user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  amount_cents BIGINT NOT NULL,
  issued_at TIMESTAMPTZ NOT NULL
);

CREATE TABLE payment_ledger (
  id BIGINT PRIMARY KEY,
  account_id BIGINT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
  delta_cents BIGINT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL
);

CREATE TABLE user_sessions (
  id BIGINT PRIMARY KEY,
  user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  token_hash TEXT NOT NULL,
  expires_at TIMESTAMPTZ NOT NULL
);

CREATE TABLE invoices_safe (
  id BIGINT PRIMARY KEY,
  user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
  amount_cents BIGINT NOT NULL,
  issued_at TIMESTAMPTZ NOT NULL
);
