CREATE TABLE IF NOT EXISTS code_vectors (
    project_id String, encoder String, revision String, dimensions UInt16, policy String,
    path String, unit_id String, source_hash FixedString(32), embedding Array(Float32),
    CONSTRAINT valid_size CHECK length(embedding) = dimensions AND dimensions > 0
) ENGINE = ReplacingMergeTree
ORDER BY (project_id, encoder, revision, dimensions, policy, path, unit_id, source_hash);
