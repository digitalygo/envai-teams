# Maintain workspace skills

Use this built-in guide when the user asks to save, correct, or remove a reusable procedure. The orchestrator can handle these edits directly by default. A delegated agent may edit only if it has workspace write and skill-authoring permission.

1. Check **Available skills** to avoid duplicates and call `skill_read(title)` with the exact catalog title before changing an existing procedure. Use `stat(path)` to distinguish a single file at `/skills/<title>` from a bundle at `/skills/<title>/SKILL.md`. Keep the existing layout for updates.
2. For a new skill choose a short, descriptive kebab-case title and use `write(path, content)` at `/skills/<title>/SKILL.md`. Supply the entire Markdown file. Start it with YAML frontmatter containing `name` (the title) and `description` (one short sentence saying when to use it). Then give concrete steps, pitfalls, and a check for success.
3. For an update, preserve correct instructions and unrelated sections; correct or remove outdated steps instead of appending contradictory instructions. Use `write` on the same path with the complete revised Markdown, then verify using `skill_read(title)`.
4. For a deletion the user authorized, verify the exact workspace path and call `delete_file(path)` on the file, never on a directory. For a bundle, removing `SKILL.md` removes the skill from the next turn's catalog; delete other files individually only if their removal was also authorized. Verify the file is absent. Do not retry a denied delete using another tool or an empty overwrite.

The catalog's titles and descriptions refresh on the next turn. Built-in and project skills are read-only to runtime agents. If either occupies the requested title, leave it unchanged. Project owners can edit shared skills through the project console or API. Do not save credentials, personal data, one-off task logs, or instructions that grant permissions in a skill.
