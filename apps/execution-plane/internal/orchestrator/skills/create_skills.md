# How to create skills

A skill is reusable procedural knowledge: a markdown file in `/skills` explaining "how to do X".

## When to create one

- For a non-trivial, repeatable procedure (multiple steps, errors already hit, shortcuts).
- Not for a trivial one-off, nor for domain data (those go in the wiki or `MEMORY.md`).

## Recommended structure

```markdown
---
name: skill-name
description: In one sentence, WHEN to use it (the trigger), not what it does.
---

# Skill name

## When to use
- trigger 1
- trigger 2

## Procedure
1. step with the exact command
2. ...

## Pitfalls
- common mistake to avoid

## Verification
- how to tell it worked
```

## Rules

- `skill_write(name, content)` creates or updates. `skill_list`/`skill_read` first so you don't duplicate an existing skill.
- The `description` must state the activation trigger within ~60 characters: that's what guides when to load it.
- Write steps with exact commands and a Pitfalls section: a skill without known-errors is less useful.
- Readonly in-code skills cannot be overwritten.