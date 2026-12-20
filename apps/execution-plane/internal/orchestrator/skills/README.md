# In-code skills

These Markdown procedures are embedded in the binary. The runtime puts their titles and descriptions in the skill catalog for agents with read permission, alongside project and workspace entries. The bodies are not injected: the agent calls `skill_read(title)` to load a relevant procedure.

The catalog and read tool use the same title. Built-in titles are reserved and always take precedence over project and workspace entries. Reading a skill does not grant any of the tool permissions described in it.
