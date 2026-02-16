# UX improvement ideas

Quick reference for possible UX improvements. Not all are planned; pick by impact and effort.

## Done recently

- **Stern-like pattern**: Bare pattern (no `*` or `?`) in glob mode is treated as prefix (e.g. `get pods x` → match names starting with `x`).
- **Duration "d"**: `--older-than` / `--younger-than` now accept days, e.g. `7d`, `1d` (in addition to `1h`, `15m`, etc.).
- **Help and README**: Stern-style and duration examples documented.
- **Resource shortnames / multiple API groups**: When a shortname matches more than one resource (e.g. different API groups), we now collect all matches, sort by canonical name, pick the first, and print a warning to stderr so users can disambiguate with the full resource name.
- **Progress for large batches**: When stderr is not a TTY and get/delete runs on ≥10 items, a progress line is printed (e.g. `Deleting 20/50 ...`) and updated per batch; only for single-namespace or cluster-scoped batched runs.

---

## High impact / low effort

- **Exit code when zero matches**: Today `No pods matched...` still exits 0. Option: exit 1 when nothing matched (or a flag like `--fail-if-empty`) so scripts can branch. Risk: might break existing scripts that rely on exit 0.
- **Zero-match hint**: When 0 matches, add a one-line tip, e.g. “Tip: use a prefix like 'name*' or --regex for other modes.”
- **Invalid duration error**: Already improved by wrapping with `%w`; ensure message suggests “e.g. 15m, 2h, 7d”.

---

## Medium impact

- **Confirm prompt**: Current “Proceed? [y/N]” is clear. Optional: accept Enter as explicit “No” and document it.
- **Delete preview**: Already list vs table. Optional: show count in prompt, e.g. “About to delete 12 pods. Proceed? [y/N]”.
- ~~**Resource shortnames**~~: Done — ambiguous shortnames warn and we pick first (sorted by canonical name).

---

## Nice to have

- **“Did you mean?”**: When pattern matches 0 items but a small edit would match (e.g. typo), suggest a correction. Higher effort; may be noisy.
- ~~**Progress for large batches**~~: Done — progress when not TTY and ≥10 items (get/delete).
- **Man page / long help**: `kubectl wild help` could point to README or a “Pattern matching” section with glob vs regex vs prefix vs fuzzy.

---

## Docs / discoverability

- **README**: Already has stern-style and duration examples.
- **Help examples**: First example is now stern-style; keep one regex and one safety (delete) example.
- **Krew description**: Short description and examples in the plugin manifest help users find and try the plugin.

---

## Not recommended (or deferred)

- **Aliases for verbs**: e.g. `kubectl wild g` for `get` — adds ambiguity and diverges from kubectl style.
- **Default confirm-threshold**: Changing default could surprise users; current “no default threshold” is safe.
- **Parsing “1day” / “2days”**: “Nd” is enough; extra variants add code and surface area.
