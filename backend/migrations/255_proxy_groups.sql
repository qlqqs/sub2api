-- Inference exits are independent of regular account proxies.
CREATE TABLE IF NOT EXISTS proxy_groups (
    id BIGSERIAL PRIMARY KEY,
    name VARCHAR(120) NOT NULL,
    notes TEXT NOT NULL DEFAULT '',
    enabled BOOLEAN NOT NULL,
    revision BIGINT NOT NULL DEFAULT 1,
    UNIQUE(name)
);

CREATE TABLE IF NOT EXISTS proxy_nodes (
    id BIGSERIAL PRIMARY KEY,
    group_id BIGINT NOT NULL REFERENCES proxy_groups(id) ON DELETE CASCADE,
    name VARCHAR(120) NOT NULL,
    protocol TEXT NOT NULL,
    host TEXT NOT NULL,
    port INTEGER NOT NULL CHECK (port BETWEEN 1 AND 65535),
    username TEXT NOT NULL DEFAULT '',
    binding_epoch BIGINT NOT NULL DEFAULT 1,
    password_encrypted TEXT NOT NULL DEFAULT '',
    enabled BOOLEAN NOT NULL,
    UNIQUE(group_id, protocol, host, port, username)
);
CREATE TABLE IF NOT EXISTS inference_exits (
    account_id BIGINT PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
    group_id BIGINT NOT NULL,
    assignment UUID NOT NULL UNIQUE,
    FOREIGN KEY (group_id) REFERENCES proxy_groups(id) ON DELETE RESTRICT
);
CREATE INDEX IF NOT EXISTS inference_exits_group ON inference_exits(group_id);

-- Each assignment is unique across deployments, accounts and explicit resets.
CREATE TABLE IF NOT EXISTS proxy_bindings (
    assignment UUID NOT NULL REFERENCES inference_exits(assignment) ON DELETE CASCADE,
    identity_hash TEXT NOT NULL,
    node_id BIGINT NOT NULL REFERENCES proxy_nodes(id) ON DELETE RESTRICT,
    PRIMARY KEY (assignment, identity_hash)
);
CREATE INDEX IF NOT EXISTS proxy_bindings_node ON proxy_bindings(node_id);
