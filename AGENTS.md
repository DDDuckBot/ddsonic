## Agent skills

### Issue tracker

GitHub Issues in `DaphnisDuck/ddsonic`. See `docs/agents/issue-tracker.md`.

### Triage labels

The five canonical label names, unchanged. See `docs/agents/triage-labels.md`.

### Domain docs

Single-context. See `docs/agents/domain.md`.

## House style

Apply to every user-facing string you add or change (owner decision, #318):

- Title Case: menu destinations and Settings labels.
- Sentence case: setting choices (proper names keep their capitals) and keyboard action labels.
- Initial capital: playback states.
- Short statuses and errors: sentence case, no trailing period.
- Complete sentences: normal sentence punctuation.
- Provider names in their official capitalization; standard technical units and abbreviations.
- Typographic ellipsis (`…`) for ongoing activity where the output supports it.

Provider and user metadata, machine-readable output and contracts, and internal IDs pass through verbatim.

Settings stays minimal: concise labels and choices, with feature explanations in the docs. Beyond labels and choices, the screen carries only actionable errors, consent and material disclosures, restart-required and next-track indicators, and truthful unavailable or pending states.
