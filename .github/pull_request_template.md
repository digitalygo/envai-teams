# Sommario - Backend PR

- Descrivi il problema risolto e l'impatto della modifica
- Riporta eventuali decisioni architetturali, nuovi endpoint o cambiamenti rilevanti

## Azioni introdotte

- Elenca le Action (file/namespace) create o modificate, includendo la rotta interessata

## Modelli coinvolti

- Specifica quali model (Eloquent) sono stati toccati, perché e in che modo (relazioni, attributi, cast, policy, ecc.)

## Test

- [ ] `make test`
- [ ] Altri comandi eseguiti: `_____`
- Evidenzia log, screenshot o link utili per la verifica

## Checklist

- [ ] Il branch segue il Gitflow (`feature/*`, `fix/*`, `refactor/*`, `chore/*`) e punta a `alpha` o è una branch hotfix (`hotfix`) e punta a `main` 
- [ ] Workflow Action-First rispettato (`php artisan make:action-request`, Form Request, Resource e test aggiornati)
- [ ] Copertura ≥ 90% per Action/Form Request/Resource interessati, target 100%
- [ ] Tutti i test passano
- [ ] Documentazione aggiornata se necessario (README, CONTRIBUTING, diagrammi, ecc.)
- [ ] Nessun segreto o dato proprietario esposto nei commit, nel codice o nei file di Opencode
- [ ] Pint completato con successo
- [ ] L'env.example è stato aggiornato con eventuali nuove variabili di ambiente

## Riferimenti

- Ticket / Issue collegata (se presente):
- Attività di follow-up o monitoraggi: `_____`

## Note per i revisori

- Indica passi di validazione specifici, rischi, istruzioni di rollback o ambiti su cui concentrare la review. Se è un bug fix spiega come riprodurlo se non è scritto nel ticket relativo.
