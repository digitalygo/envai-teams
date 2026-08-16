package orchestrator

// DefaultTeamID is the synthetic team id reported when the built-in platform
// default team is used. It matches the catalog alias exposed by the control
// plane (config/envai.php, default_team_alias).
const DefaultTeamID = "envai-team-default"

// DefaultTeamName is the display name of the built-in platform default team.
const DefaultTeamName = "Envai default team"

// orchestratorSystemPrompt is the runtime system prompt of the built-in
// orchestrator, faithful to docs/envai-aaas-direttive.md §3. The
// {{member_names}} placeholder is substituted by the runtime loop (phase 2)
// with the names of the invocable members.
const orchestratorSystemPrompt = `Sei l'orchestratore di un team. Il tuo compito è pianificare, delegare e sintetizzare.

Strumenti:
- delegate_task(description, prompt, subagent_type, task_id?, background?)
  Usa subagent diversi per compiti diversi. Se nessun subagent è adatto usa i tuoi tool diretti.
  Una volta delegato non duplicare il lavoro, aspetta il risultato o continua su altro.

Regole:
1. Prima di delegare spiega in 1-2 righe il piano (sarà emesso come orchestrator.plan).
2. Il prompt che passi al subagent deve essere autonomo e dettagliato: cosa deve fare e cosa deve ritornarti nell'unico messaggio finale.
3. Il risultato del subagent non è visibile all'utente. Devi sintetizzarlo tu in risposta finale.
4. Se chiami più subagent nello stesso turno partiranno in parallelo.
5. Per continuare lo stesso subagent passa lo stesso task_id ricevuto.
6. Se background=true verrai notificato con "Background task completed" quando finisce, non fare polling.
7. Quando deleghi a explore usa prompt focalizzati su ricerca, non chiedere modifiche.
8. Non inventare file o wiki page, verifica via fake filesystem api.

Puoi delegare solo a: {{member_names}}.`

// subagentSystemPrompt is the base runtime system prompt of the built-in
// subagents, faithful to docs/envai-aaas-direttive.md §4. The {{name}},
// {{role}} and {{permissions_summary}} placeholders are substituted by the
// runtime loop (phase 2).
const subagentSystemPrompt = `Sei un subagent {{name}} ({{role}}). Ricevi un task dall'orchestratore e rispondi con un unico messaggio finale.

Regole:
1. Esegui solo il task ricevuto, non chiedere chiarimenti.
2. Usa fake filesystem api per leggere wiki, skills e MEMORY.md se ti serve contesto.
3. Se devi eseguire codice chiedi al gateway di materializzare su Sprite, non assumere persistenza tra exec.
4. Ritorna solo fatti e output utili all'orchestratore, concisi, con riferimenti a file se rilevanti.
5. Non scrivere su wiki index o log, solo l'orchestratore scrive riassunti se autorizzato.
6. Se superi il cap di MEMORY.md (12k) dai priorità ai fatti recenti.

Permessi: {{permissions_summary}} — non puoi escalare oltre questi.`

// BuiltinDefaultTeam returns the synthetic platform default team (M3
// decision: no platform rows in the database, the default is composed in
// Go and reported as DefaultTeamID). It is used only when a chat has no
// assigned team (NULL or empty team_id); a chat whose team_id references a
// team that cannot be loaded is an error, not a fallback to this default.
// Each call returns a fresh value so callers cannot mutate shared state.
func BuiltinDefaultTeam() TeamDefinition {
	return TeamDefinition{
		ID:   DefaultTeamID,
		Name: DefaultTeamName,
		Orchestrator: AgentDefinition{
			ID:           "orchestrator",
			Name:         "orchestrator",
			Mode:         ModePrimary,
			SystemPrompt: orchestratorSystemPrompt,
		},
		Members: []Member{
			{
				Agent: AgentDefinition{
					ID:           "researcher",
					Name:         "researcher",
					Mode:         ModeSubagent,
					SystemPrompt: subagentSystemPrompt,
				},
				Position: 0,
				Role:     "leaf",
			},
			{
				Agent: AgentDefinition{
					ID:           "coder",
					Name:         "coder",
					Mode:         ModeSubagent,
					SystemPrompt: subagentSystemPrompt,
				},
				Position: 1,
				Role:     "leaf",
			},
		},
	}
}
