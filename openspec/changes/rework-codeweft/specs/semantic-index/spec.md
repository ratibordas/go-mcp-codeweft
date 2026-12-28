## ADDED Requirements

### Requirement: Scoped semantic code retrieval

The index SHALL support optional code embeddings alongside Markdown embeddings and preserve exact symbol lookup.

#### Scenario: Paraphrased question

- **WHEN** the query describes a concept with no literal symbol overlap in a curated fixture
- **THEN** the expected implementation appears with verified source provenance

#### Scenario: Changed encoder

- **WHEN** the embedding revision changes with the same dimension
- **THEN** old vectors are excluded and text and graph hits remain usable during reindexing

#### Scenario: Warm unchanged index

- **WHEN** the user repeats the same lookup without changes
- **THEN** no unchanged code unit is embedded again

#### Scenario: Bad dimension

- **WHEN** the provider returns vectors of an unexpected length
- **THEN** the result warns of degraded semantic coverage and retains validated lexical matches
