---
status: completed
created_at: 2026-11-10
files_edited:
  - apps/console/e2e/invitations.spec.ts
  - substrate/traces/operations/2026-11-10-invitation-e2e-login-wait.md
rationale:
  - Sincronizzare il test sugli inviti con la risposta del login prima di verificare il payload registrato.
  - Conservare la regressione sull'email risolta senza modificare applicazione, fixture, timeout o retry.
supporting_docs:
  - ../research/2026-11-10-invitation-e2e-request-race.md
  - ../status/2026-11-10-invitation-e2e-wait-fix-workspace-state.md
  - ../../../docs/contributing/console.md
  - ../../../apps/control-plane/substrate/directives/auth/DRC-envai-company-project-tenancy.md
  - ../../../apps/control-plane/substrate/expectations/auth/EXP-company-project-access-and-accountability.md
---

# Attesa deterministica del login nel test E2E inviti

## Riepilogo delle modifiche

L'utente ha approvato la correzione proposta nella [diagnosi](../research/2026-11-10-invitation-e2e-request-race.md). Un unico delegato frontend ha modificato soltanto il test `submits the resolved email even when the dom value is tampered with` in `apps/console/e2e/invitations.spec.ts`.

Prima del click su `Accedi`, il test registra un'attesa della risposta a `POST /api/v1/auth/login`. Dopo il click attende quella risposta prima di cercare il body nel registro delle richieste. È stata rimossa esclusivamente la verifica inefficace sulla lunghezza totale del registro; l'asserzione esatta su email risolta e password è rimasta identica.

## Motivazioni tecniche

Il login acquisisce il CSRF prima di inviare il POST. Le richieste iniziali della pagina rendevano già positivo il controllo della lunghezza totale, senza garantire che il login fosse stato registrato. La fixture aggiunge il login al registro prima di rispondere: attendere la risposta elimina questa race anche rispetto al route handler del mock, senza affidarsi al solo evento di richiesta.

La modifica segue il pattern già presente nei test browser di fatturazione. Nessun ritardo fisso, retry, aumento di timeout, skip, modifica alle fixture condivise o indebolimento dell'asserzione. Nessuna modifica al flusso applicativo, all'autenticazione o all'accettazione esplicita dell'invito.

## Impatto

Il branch approvato resta `feature/user-company-projects`, HEAD `fffb36240625fc5629b94508c12e30acfd7a174b`. Sincronizzazione dotfiles riuscita; fetch origin con zero commit avanti o indietro. Lo snapshot iniziale registra il pin MongoDB e i due documenti non tracciati preesistenti, tutti preservati. Nessun commit o push.

Il delta eseguibile è limitato al singolo test. Il runtime utente non richiede aggiornamenti perché il codice distribuito non è cambiato; gli otto servizi Envai Teams osservati conservano i loro ID container e immagini. Nessuna operazione sul gateway, filesystem, database, email o provider. I test browser usano API simulate e un runner senza rete; tutti i container di verifica sono stati rimossi e nessun server di prova resta sulla porta 4173.

## Verifiche indipendenti

Il leader ha letto il diff e il sorgente modificato, verificato la conservazione letterale dell'asserzione sul payload, del numero di casi e l'assenza di skip, retry o timeout aggiunti. Ha poi eseguito personalmente i controlli tramite root Make e il profilo locale esistente.

Per includere realmente i file E2E nei controlli statici, `CONSOLE_RUN` è stato sovrascritto con il runner `console-e2e`, che monta anche `apps/console/e2e`:

```bash
runner='docker compose -f compose.yaml -f /var/home/cristian/.cache/envai-teams-local/mailpit.compose.yaml --profile console-dev run --build --rm --no-deps console-e2e'
for target in console-lint console-formatcheck console-typecheck console-test console-build; do
  make -f Makefile -f /var/home/cristian/.cache/envai-teams-local/runtime.mk \
    "CONSOLE_RUN=$runner" "$target"
done
```

Risultati:

- Lint, Prettier e TypeScript: PASS.
- Vitest: 2267 test in 122 file PASS; coverage applicativa esistente 97,05% delle linee.
- Build statica: PASS.
- Caso inviti ripetuto dieci volte con due worker: 10/10 PASS, 27,6 secondi.
- Suite browser completa con due worker: 226/226 PASS, nessuno skip, 3,4 minuti. Il caso corretto passa in 1,7 secondi.
- `git diff --check`: PASS. Il solo altro file tracciato modificato resta il Dockerfile preesistente; i documenti precedenti restano intatti.

Le esecuzioni browser hanno usato regole temporanee GNU Make, senza creare o modificare Makefile, tramite il normale `CONSOLE_E2E_RUN`:

```bash
make -f Makefile -f /var/home/cristian/.cache/envai-teams-local/runtime.mk \
  --eval='invitation-repeat: console-prepare ; $(CONSOLE_E2E_RUN) bun run e2e -- --workers=2 --repeat-each=10 --grep "submits the resolved email even when the dom value is tampered with" --output=/tmp/playwright-invitation-repeat' \
  invitation-repeat
make -f Makefile -f /var/home/cristian/.cache/envai-teams-local/runtime.mk \
  --eval='invitation-full-e2e: console-prepare ; $(CONSOLE_E2E_RUN) bun run e2e -- --workers=2 --output=/tmp/playwright-invitation-full' \
  invitation-full-e2e
```

La baseline del file e i log delle verifiche sono in `/tmp/envai-invitation-e2e-fix-20261110/`, directory privata `0700`, file `0600`; i log del leader sono nella sottocartella `leader/`.

## Esito dei gate e limiti

Quality gate `quality-gate-a`: PASS sul delta e sulle verifiche indipendenti. Il reviewer ha confermato che la risposta attesa implica la registrazione già avvenuta nel mock e che la nuova sincronizzazione rafforza, anziché indebolire, l'asserzione.

Coverage delle nuove linee applicative N/A: non sono state aggiunte o modificate linee di prodotto. Il valore Vitest riportato sopra non è presentato come coverage delle asserzioni Playwright; il delta è esercitato dalle dieci ripetizioni e dalla suite completa. Review security automatica N/A per la correzione esclusivamente E2E, senza modifiche a superfici applicative o gestione di segreti. Questi controlli non certificano login reale, invio email, esecuzioni AI o disponibilità del filesystem remoto.
