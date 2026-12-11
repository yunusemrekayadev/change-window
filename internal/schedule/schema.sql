CREATE EXTENSION IF NOT EXISTS btree_gist WITH SCHEMA public;

CREATE TABLE IF NOT EXISTS services (
    id smallint PRIMARY KEY,
    name varchar(70) NOT NULL,
    name_tr varchar(70) NOT NULL
);
INSERT INTO services VALUES
  (1,'Payments API','Ödeme API’si'), (2,'Customer portal','Müşteri portalı'),
  (3,'Data platform','Veri platformu'), (4,'Edge gateway','Uç ağ geçidi')
ON CONFLICT DO NOTHING;

CREATE TABLE IF NOT EXISTS users (
    username varchar(40) PRIMARY KEY,
    role varchar(12) NOT NULL CHECK (role IN ('requester','approver')),
    password_hash bytea NOT NULL
);
CREATE TABLE IF NOT EXISTS sessions (
    token_hash bytea PRIMARY KEY CHECK (octet_length(token_hash) = 32),
    username varchar(40) NOT NULL REFERENCES users(username) ON DELETE CASCADE,
    expires_at timestamptz NOT NULL
);
CREATE INDEX IF NOT EXISTS sessions_expiry ON sessions(expires_at);

CREATE TABLE IF NOT EXISTS changes (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    request_key uuid NOT NULL UNIQUE,
    service_id smallint NOT NULL REFERENCES services(id),
    title varchar(120) NOT NULL,
    title_tr varchar(120) NOT NULL DEFAULT '',
    impact varchar(12) NOT NULL CHECK (impact IN ('low','medium','high')),
    reason varchar(1200) NOT NULL,
    rollback_plan varchar(1200) NOT NULL,
    start_at timestamptz NOT NULL,
    end_at timestamptz NOT NULL,
    original_zone varchar(40) NOT NULL,
    state varchar(12) NOT NULL DEFAULT 'pending' CHECK (state IN ('pending','approved','declined','cancelled')),
    requested_by varchar(40) NOT NULL REFERENCES users(username),
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK (end_at > start_at AND end_at <= start_at + interval '24 hours'),
    CONSTRAINT approved_service_window_excl EXCLUDE USING gist
      (service_id WITH =, tstzrange(start_at, end_at, '[)') WITH &&) WHERE (state = 'approved')
);
CREATE INDEX IF NOT EXISTS changes_start_at ON changes(start_at,id);
CREATE INDEX IF NOT EXISTS changes_service_state ON changes(service_id,state);

CREATE TABLE IF NOT EXISTS change_events (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    change_id bigint NOT NULL REFERENCES changes(id),
    actor varchar(40) NOT NULL REFERENCES users(username),
    action varchar(12) NOT NULL CHECK (action IN ('submitted','approved','declined','cancelled')),
    note varchar(700) NOT NULL DEFAULT '',
    recorded_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE(change_id,action)
);
