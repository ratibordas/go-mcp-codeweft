# Graph refresh, ranking and SCIP

Use one host with a local ClickHouse instance and one trust boundary per server. For an existing installation, stop older writers first. Back up the database. Run the new binary against a disposable copy and check `index_status` and `refresh_index` before switching clients. Migration 004 adds the document profile column. Legacy document rows without a matching profile need refreshing. These graph changes add no schema or background services.

## Incremental refresh

Use `refresh_index` with `mode: "delta"` after edits. The server still validates the active manifest, rebuilds adjacency in memory and publishes an immutable snapshot. A running process can reuse committed parser rows for up to 50,000 units and 150,000 edges per project. Unknown generations or missing writes force a database reload. Full refresh and restart load the stored graph. An unchanged project takes the existing fast path.

For Go, a warm parser compares declarations, receivers, initializers and imports. An edit confined to a function body can skip reverse importers. The owner package still refreshes. Missing fingerprints, syntax errors, directives and cgo trigger conservative invalidation. This is file and package invalidation. No parser tree persists across restarts.

## Ranking and impact

Direct and reranked retrieval apply personalized PageRank after lexical and optional vector retrieval. Up to eight leading hits seed 12 iterations at damping 0.85 over at most 256 scoped candidates. Adjacency lists above 64 entries are skipped. Calls, references, implementations, embeddings of types and resolved fetches can transfer weight. Exact matches retain priority. To compare against fusion alone set `CODEWEFT_PAGERANK=false` and restart. Neither option adds a model call.

For `impact_analysis`, use a qualified symbol or a path relative to the selected repository. A file query includes local dependencies of the declarations defined in it. A symbol narrows the result. Cross-repository links still require a [reviewed workspace mapping](workspace.md). A missing link cannot establish absence. Check dispatch, queues, dynamic registrations and retries directly.

## Optional SCIP input

Supply a trusted [SCIP protobuf](https://github.com/scip-code/scip/blob/main/scip.proto) produced separately from the same immutable source snapshot. Codeweft never starts the producer. Keep the index and its companion outside the source tree. Treat both as sensitive. Do not load artifacts from untrusted contributors.

For one repository, export `CODEWEFT_SCIP=/absolute/path/index.scip`. For a workspace, leave that variable unset and add a per-repository path in the operator's JSON file.

```json
{"repositories":[{"id":"client","root":"/work/client","scip":"/indexes/client.scip"},{"id":"server","root":"/work/server"}]}
```

For producers omitting document text, write `index.scip.sha256.json` beside the index in the **same build**. Supply lowercase SHA-256 over the exact protobuf bytes and source bytes, with slash-separated repository-relative paths. Extra entries in the manifest are ignored. Never bind an old index to a new checkout. Example for a trusted Git checkout without uncommitted edits, from its root, immediately after indexing the same snapshot.

```sh
python3 - /indexes/client.scip <<'PY'
import hashlib, json, pathlib, subprocess, sys
index = pathlib.Path(sys.argv[1])
root = pathlib.Path.cwd().resolve()
def digest(p):
    with p.open('rb') as source:
        return hashlib.file_digest(source, 'sha256').hexdigest()
files = {}
for item in subprocess.check_output(['git','ls-files','-z']).split(b'\0'):
    if not item:
        continue
    name = item.decode()
    p = root / name
    if p.resolve() == p and p.is_file() and p.suffix in ('.ts','.tsx','.js','.jsx','.go','.py'):
        files[name] = digest(p)
with open(str(index) + '.sha256.json', 'x') as f:
    json.dump(dict(sha256=digest(index), files=files), f)
PY
```

The example needs Python 3.11+ and tracked sources. Include every indexed document. Launching a selected repository fails on malformed artifacts or missing bindings. Limits are 32 MiB of protobuf, 4 MiB of companion JSON, 20,000 documents and 500,000 occurrences. All indexed documents must be active under repository policy. Any stale, deleted or excluded document suppresses the entire overlay. The overlay also drops out above 20 million site-to-unit comparisons or 100,000 reference edges. Normal parser results remain available. Rebuild the bundle and restart after edits.

A reference needs a unique global definition and an unambiguous enclosing unit. The importer uses one-based lines converted from single-line SCIP ranges. It ignores column offsets, document-local symbols, imports and forward declarations. It does not infer calls or runtime dispatch. Look for `relation: references` and `resolution: scip` in impact results. Parser edges may already cover the same pair. References stay in memory.

For rollback remove the SCIP settings, disable PageRank, restart and request a full refresh. To revert the software, stop writers and restore the previous binary and pre-upgrade database together. Older binaries may mix embedding profiles.
