# Changelog

## Unreleased

- Performance: matches are passed to kubectl in a file instead of by name. kubectl looks up names at about 5 per second, so 50 matches took 8 seconds; they now take a fraction of a second.
- Performance: `-A` downloads the list once instead of twice, and the extra `kubectl api-resources` calls are gone.
- Change: `get` always runs as one call and prints one table. `--batch-size` applies to `delete` and `describe`.
- Change: kubectl alone resolves resource names. If a shortname exists in several API groups, kubectl's own choice is used.
- Install: `go install github.com/alex-vee-sh/kube-wild/cmd/kubectl-wild@latest` works. The module path now matches the repository.
- Releases: built by GoReleaser with the latest Go, after the full test suite passes. Archive names are unchanged.

## v1.1.0

- Safety: pod health filters (`--unhealthy`, `--pod-status`, `--restarts`, `--containers-not-ready`, `--reason`) now work with `po` and `pod`. They used to be ignored unless the resource was typed `pods`, so `delete po --unhealthy` selected every pod. With any other resource they are now an error.
- Safety: with `-A`, `--exclude` is always honored, and patterns match the resource name only. A pattern that contains a `/`, such as `prod/web-*`, matches `namespace/name`.
- Fix: kubectl flags with a separate value work (`-o wide`, `-l app=web`, `--context prod`), as do compact forms (`-owide`, `-nprod`, `--ns=prod`). The value used to be read as a name pattern.
- Fix: `--context`, `--kubeconfig` and similar flags now apply to every kubectl call.
- Fix: delete-only flags such as `--force` and `--grace-period 0` work, and `--dry-run=client` and `--dry-run=server` are accepted.
- Fix: `--regex`, `--contains` and `--fuzzy` without a pattern match everything. `--prefix` with `--regex` matches the literal prefix; with `--contains` or `--fuzzy` it is an error.
- Change: unknown flags are an error. Put a flag after `--` to send it to the final kubectl command unchecked. `--all`, `-f`, `-k`, `-R` and `--raw` are rejected because they select resources without the pattern.
- CI: tests, linting, vulnerability scanning and an end-to-end test on a real cluster run on every pull request.

## v1.0.12

- UX: `--fail-if-empty` flag — exit 1 when no resources matched (for scripting and pipelines)
- UX: zero-match hint — show a tip when nothing matched ("Tip: use a prefix like 'name*' or --contains/--regex")
- UX: delete confirm prompt now includes count and resource name ("Delete 12 pods? [y/N]")

## v1.0.11
- Stern-like pattern matching: in glob mode, a bare pattern with no `*` or `?` is treated as prefix (e.g. `kubectl wild get pods x` matches all pods whose name starts with `x`).
- Duration support for days: `--older-than` and `--younger-than` now accept `Nd` (e.g. `7d`, `1d`) in addition to `1h`, `15m`, etc.
- Resource shortnames / multiple API groups: when a shortname matches more than one resource (e.g. different API groups), the plugin now collects all matches, sorts by canonical name, picks the first deterministically, and prints a warning to stderr so users can disambiguate with the full resource name.
- Progress for large batches: when stderr is not a TTY and get/delete runs on ≥10 items (single-namespace or cluster-scoped), a progress line is printed (e.g. `Deleting 20/50 ...`) and updated per batch.
- Invalid regex handling: include/exclude, namespace, label-key, annotation-key, and node regex patterns are validated with clear error messages instead of panicking.
- Help and README: documented stern-style pattern and duration examples; first help example is stern-style.
- Go 1.26; dependency `golang.org/x/term` for TTY detection.
- Tests: `TestSternLikeGlobPrefix`, `TestParseDuration_Days`, `TestResolveCanonical_AmbiguousShortnameWarnsAndPicksFirst`, `TestRunCommand_InvalidRegexReturnsError`.
- UX_IDEAS.md: list of UX improvement ideas and done items.

## v1.0.10
- Performance optimizations (major improvements for large-scale workloads):
  - Pre-computed filter grouping: label/annotation filter duplicate detection computed once before filtering loop (zero allocations in hot path)
  - sync.Pool for strings.Builder: reusable string builders eliminate allocations for namespace/name concatenation
  - Single-pass regex matching: label/annotation key regex filters checked in single iteration through labels/annotations with early exit
  - Fast namespace/node exact matching: O(1) map-based lookup for 4+ exact namespaces/nodes (vs O(n) iteration)
  - Optimized string comparisons: fast-path exact matches before case-insensitive matching in pod status filtering
  - Pre-allocated slices: estimated capacity allocation for reasons, owners, and container maps in resource discovery
  - Optimized fuzzy matching: strings.Builder for cumulative token building in fuzzy pattern matching
- Accuracy improvements:
  - Nil map handling: graceful handling of nil label/annotation maps (prevents panics, correct filtering behavior)
  - Empty string handling: early exit optimization for empty targets in fuzzy matching
- Test coverage improvements:
  - Added comprehensive optimization tests (nil maps, empty strings, single-pass regex, map lookups, duplicate detection)
  - Added performance benchmarks for all critical paths (14 benchmarks)
  - Test coverage increased from 63.1% to 64.6%
  - Added BENCHMARKS.md and TESTING.md documentation

## v1.0.9
- Performance optimizations:
  - Pre-compile regex patterns for include/exclude filters when using `--regex` mode
  - Pre-compile regex patterns for label and annotation regex filters (`--label-regex`, `--annotation-regex`)
  - Pre-compile node regex filters (`--node-regex`) for faster node filtering
  - All regex patterns compiled once per query instead of per-resource check
- Stability improvements:
  - Improved error handling for time parsing in resource discovery (invalid timestamps handled gracefully)
- Test coverage improvements:
  - Added comprehensive tests for `labelValueMatches` (all label modes: glob, prefix, contains, regex)
  - Added tests for `containsFlag` and `containsFlagWithPrefix` functions
  - Added tests for `runVerbPassthrough` optimization path
  - Added tests for `matchSingle` function (all match modes)
  - Overall test coverage increased from 60.8% to 63.1%

## v1.0.8
- New `top` verb: `kubectl wild top pods|nodes` for resource usage metrics (CPU/memory)
  - Supports pods and nodes resources only
  - OpenShift compatibility: automatically uses `oc adm top` when `WILD_KUBECTL=oc` is set
  - Handles `kubectl top` limitations: multiple pod matches show all pods in namespace
- Annotation filtering: mirror of label filtering functionality
  - `--annotation key=glob`, `--annotation-prefix key=prefix`, `--annotation-contains key=sub`, `--annotation-regex key=regex`
  - `--annotation-key-regex regex` for filtering by annotation key presence
  - AND logic across different keys, OR logic across multiple filters of the same key
- Performance optimizations:
  - Regex pre-compilation: regex patterns compiled once per query instead of per-resource check
  - Lazy nsname computation: namespace/name string only computed when needed
  - Optimized Matches call order: check name match first, avoid unnecessary nsname checks

## v1.0.7
- Removed hardcoded resource normalization; fully dynamic resolution via `kubectl api-resources`
- Passthrough optimization: resources already in canonical form (with dots) skip discovery when no filtering needed
- Support `WILD_KUBECTL`/`KUBECTL` environment variables to use `oc` instead of `kubectl` (OpenShift compatibility)
- Resource resolution: core resource shortnames stay as-is (e.g., `svc` stays `svc`); only CRDs resolve to canonical form
- Discovery-first approach: try discovery with resource as-is, only resolve if discovery fails (for CRDs)
- Performance improvement for canonical resources (e.g., `clusteroperators.config.openshift.io`) when no filtering needed

## v1.0.6
- Accept equals form for namespace: `-n=NS`, `--namespace=NS` with wildcard detection
- Debug logs now show `AllNamespaces`, `Namespace`, and `DiscoveryFlags` to aid troubleshooting

## v1.0.5
- Ensure namespace wildcard via `-n "pattern"` is included in released binaries:
  - `-n` with globs implies `-A` for discovery and is translated to prefix/regex filters
  - Keeps single-table `get` output with the NAMESPACE column
- Documentation refined for `-n` wildcard behavior; no functional changes beyond packaging

## v1.0.4
- Namespace wildcard filtering via `-n "prod-*"` (implicitly uses `-A` for discovery), works across all resources.
- Dynamic CRD support: resources are canonicalized against `kubectl api-resources`, so singular/shortname/group-qualified forms resolve (e.g., `bgppeer`, `bgpp`, `bgppeers.metallb.io`).
- Respect cluster-scoped kinds: suppress `-A`/`-n` and handle get/describe/delete without per-namespace logic.
- Added tests validating `-A` single-table output for services/routes, wildcard `-n` behavior, cluster-scoped handling, and CRD canonicalization.
- README updated with examples and behavior notes.
## v1.0.3
- Labels:
  - New selectors: `--label key=glob`, `--label-prefix key=pfx`, `--label-contains key=sub`, `--label-regex key=re`
  - Label key presence: `--label-key-regex re` (AND across repeats)
  - Grouping UX: `--group-by-label key` (adds `-L key` to kubectl table); optional `--colorize-labels` summary
- Node filters: `--node`, `--node-prefix`, `--node-regex`
- Pod health:
  - Restarts filter: `--restarts >N|>=N|<N|<=N|=N`
  - `--containers-not-ready` matches pods with any not-ready containers
  - Reason filtering: `--reason Reason` with optional `--container-name name`
- Discovery enriched: nodeName, restart counts, ready flags, ownerReferences, reasons per-container
- CI: release artifacts embed version metadata via ldflags (`version`, `commit`, `date`)
- Tests: added coverage for label filters, node prefix, restart expressions, container-scoped reasons, label-key regex

## v1.0.2
- Pod status filtering tightened:
  - `--pod-status Running` now excludes pods with error reasons (e.g., CrashLoopBackOff/Error)
  - Added `--unhealthy` (alias: `-unhealthy`) to show non-healthy pods (not clean Running and not Succeeded)
- Fuzzy matching refined to avoid inner-substring overmatches (e.g., `ngin` no longer matches `pending-forever`)
- Fixed batching infinite loop when batch size was zero (tests could hang)
- More deterministic tests; expanded coverage for fuzzy/age/status/namespace filters
- Manual test scenarios validated; single-table `get -A` preserved

## v0.0.3
- Namespace filters: `--ns`, `--ns-prefix`, `--ns-regex`
- Safety: `--confirm-threshold`, `--server-dry-run`
- Previews: default table on -A; red list shows NAMESPACE	RESOURCE/NAME
- Docs update

## v0.0.2
- Prefix matching flag `--prefix` and `-p`
- Delete preview improvements:
  - Red column preview; resource/name with namespace
  - Table preview (`--preview table`) and default table when using `-A`
  - Bright red confirmation prompt
- Get with `-A` shows a single kubectl table with NAMESPACE column
- README, LICENSE, Krew manifest updates

## v0.0.1
- Initial release: wildcard matching (glob/regex/contains), include/exclude, ignore-case
- Verbs: get, describe, delete (with confirmation, `--dry-run`, `-y`)
- All-namespaces handling and batching to avoid long arg lists
- Makefile, tests, Krew manifest template, GitHub Actions release workflow
