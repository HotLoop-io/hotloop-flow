# Upstream files the tests read

CI and the release gates read these files from this folder, so a test run never depends on a live download. Each is a verbatim copy at a pinned commit, with its own license beside it, and `MANIFEST.sha256` holds the SHA-256 of every file. `build/verify-upstream.sh` checks the manifest, and CI runs it before the tests.

| Path | From | Pinned at | License |
|---|---|---|---|
| `jsonata-test-suite/` | https://github.com/jsonata-js/jsonata, `test/test-suite`, tag v2.2.2 | 6c7e95fdbf4405a1e741852a7cd8cd985b4305bb | MIT, `jsonata-test-suite/LICENSE` |
| `sparkplug_b.proto` | https://github.com/eclipse/tahu, `sparkplug_b/sparkplug_b.proto` | 46f25e79f34234e6145d11108660dfd9133ae50d | EPL-2.0, in the file's own header |

These are test inputs. Neither is compiled into, or shipped in, the image or the binary.

To move to a newer upstream: copy the new files in, run `build/verify-upstream.sh --update`, change the commit in this table, and run the full suite. A file here is never edited by hand.
