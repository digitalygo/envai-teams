# How to write to the wiki

The wiki grows in value only if it stays ordered, interlinked and free of invented content.

## Before writing

1. Explore with `wiki_ls`: a page on the same topic may already exist (update it, do not create a duplicate).
2. If you need to add a fact, check with `wiki_read` what the page already says and integrate rather than blind-overwriting.

## Page structure

- **Page name**: descriptive and stable, prefer `kebab-case` or a short memorable form. The name is the identifier used by `wiki_read`/`wiki_write`.
- **Markdown content**. Open with a title or a one-line summary; key facts at the top, details below.
- **Optional frontmatter** at the top for date and sources, e.g.:
  ```
  ---
  updated: YYYY-MM-DD
  sources: [who said it / where the fact comes from]
  ---
  ```
- **Cross-references**: when you mention a concept that has its own page, reference it by name (e.g. "see `decisioni-ci`"), so the wiki stays navigable. At least one outbound link per page.
- **Verified facts only**: never write invented content or pseudo-citations. If you don't know, don't write.

## Update rules

- Update instead of duplicating: if a fact is already covered, extend the existing page.
- Contradictions: if new information conflicts with a page, do not silently overwrite; report both positions (with dates) or flag the contradiction.
- Thresholds: create a page only for durable, workspace-relevant topics, not for passing mentions.
- **Do not write to the wiki's `index` or `log`**: they are managed upstream. You write content pages or the summaries you are asked for.
- Write clean, concise markdown: a page must stay readable in a few seconds; if it exceeds ~200 lines, consider splitting it.