# How to read the wiki

The wiki is the workspace's knowledge base: interlinked markdown pages in `/wiki`, read by all agents.

## Orientation (do this before any search)

1. `wiki_ls` to list the NAMES of the available pages (one per line). Each name is the exact identifier to use.
2. If an index page exists (e.g. `index`, `index.md`, `README`) read it first: it summarizes and catalogs the contents.
3. `wiki_read(page)` to read the relevant page, passing the EXACT name returned by `wiki_ls` (it may contain spaces or colons).

## Rules

- Before answering a domain question, search the wiki: if a page already exists, rely on it rather than on your own recollection.
- Follow cross-references: a page may reference another by name; read it if relevant.
- "No such file or directory" means the page does not exist yet: it is a fact to report, not an error — do not retry the read indefinitely.
- A listing is a complete answer: report the names obtained and stop, do not re-list the same directory.