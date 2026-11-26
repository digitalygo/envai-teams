# Diagnosi del test E2E intermittente sugli inviti

## Ambito

Ispezione read-only del singolo failure segnalato nella suite completa della console Envai Teams. Checkout osservato: `feature/user-company-projects`, HEAD `fffb36240625fc5629b94508c12e30acfd7a174b`. Nessuna esecuzione di test, modifica applicativa, accesso al database, riavvio di servizi o chiamata provider durante questa diagnosi. Questo documento è l'unica aggiunta intenzionale.

## Riepilogo

Il failure riguarda Playwright, non Pest: `invitation acceptance page › submits the resolved email even when the dom value is tampered with`, in `apps/console/e2e/invitations.spec.ts:218`. L'asserzione a riga 252 riceve `undefined` perché non trova ancora il POST di login nel registro delle richieste. Il test non attende quel POST, che il codice invia soltanto dopo il recupero asincrono del CSRF. Il difetto di sincronizzazione è verificato nel sorgente ed è una spiegazione ad alta confidenza del failure, ma manca una timeline della singola richiesta nel run fallito. Lo stesso test e il percorso di login sono invariati e risultano PASS nell'ultima esecuzione completa verificata: 226/226.

## Materiale esaminato

- [Test inviti](../../../apps/console/e2e/invitations.spec.ts), righe 218-252.
- [Fixture onboarding](../../../apps/console/e2e/auth-onboarding-support.ts), righe 35-48, 74-92 e 104-134.
- [Filtro delle richieste](../../../apps/console/e2e/support.ts), righe 615-619.
- [Form di login](../../../apps/console/src/components/login/login-form.tsx), righe 74-121 e 155-158.
- [Servizio autenticazione](../../../apps/console/src/lib/auth/service.ts), righe 23-33 e 49-66.
- [Hook autenticazione](../../../apps/console/src/lib/auth/hooks.ts), righe 47-56 e 88-100.
- [Flusso invito](../../../apps/console/src/components/auth/invitation-accept-view.tsx), righe 282-315.
- [Configurazione Playwright](../../../apps/console/playwright.config.ts).
- [Record operativo console](../operations/2026-10-23-console-ui-polish.md), righe 695-710 e 723-737.
- [Aspettativa di accesso e inviti](../../../apps/control-plane/substrate/expectations/auth/EXP-company-project-access-and-accountability.md).
- Log di test nelle directory `/tmp/envai-agent-editor-20261110/` e `/tmp/envai-events-picker-20261110/checks/`, letti soltanto tramite estrazione in memoria di metadati di errore e risultati. Nessun payload, header, credenziale o log applicativo riprodotto.

## Riscontri verificati

### Cosa fallisce

Dopo aver alterato il valore DOM dell'email in sola lettura e compilato la password, il test clicca `Accedi` a riga 248. Subito dopo:

- Riga 250 verifica la lunghezza complessiva di `loginRequests`, non la presenza del login.
- Riga 251 filtra le richieste per `/auth/login` e prende il primo elemento.
- Riga 252 confronta il suo body con le credenziali attese.

Nei log il risultato effettivo è `Received: undefined`, stack `/workspace/e2e/invitations.spec.ts:252:32`. Non è un body contenente un indirizzo email errato: è l'assenza dell'elemento nel registro al momento della lettura.

### Perché l'attesa è insufficiente

Il registro riceve già le richieste iniziali di identità, CSRF e risoluzione dell'invito. La lunghezza maggiore di zero è quindi soddisfatta indipendentemente dal login. La verifica su un numero ordinario, anche preceduta da `await`, non acquisisce il retry automatico delle asserzioni su locator né attende una nuova richiesta.

Il percorso applicativo comprende inoltre due passaggi asincroni prima che il mock registri il POST:

1. `useLogin.onMutate` attende la cancellazione delle query della sessione.
2. `login()` attende `fetchCsrfToken()` e solo dopo invia `/auth/login`.

La fixture registra il login quando il route handler del POST viene invocato, prima di rispondere. L'asserzione immediatamente successiva al click può precedere quel momento. Negli altri casi dello stesso file, il test normalmente attende un URL o la comparsa del pulsante di accettazione prima di leggere il registro; questo caso non contiene tale barriera.

### Comportamento del prodotto

`LoginForm` costruisce il payload dall'email risolta ricevuta come prop quando opera dentro un invito; non legge il valore DOM alterato. L'input è in sola lettura e non usa il normale aggiornamento dello stato email. Nessun difetto applicativo del controllo sull'email è dimostrato dal failure osservato.

La pagina inviti non naviga automaticamente dopo il login inline: richiede una nuova lettura della sessione e la successiva conferma esplicita. Pertanto il solo completamento del click non equivale al completamento dell'intero flusso.

### Evidenza delle esecuzioni precedenti

| Artefatto | Risultato documentato | Risultato del caso inviti |
| --- | --- | --- |
| `/tmp/envai-agent-editor-20261110/leader-final/console-e2e.log` | 220 scenari, 219 PASS, 1 FAIL | `undefined` a riga 252 |
| `/tmp/envai-agent-editor-20261110/leader-after-visual/console-e2e.log` | 221 scenari, 220 PASS, 1 FAIL | Stesso failure |
| `/tmp/envai-agent-editor-20261110/leader-final/invitation-signal.log` | Un solo scenario, un worker | Stesso failure |
| `/tmp/envai-agent-editor-20261110/leader-final/invitation-outside-signal.log` | Un solo scenario, un worker | Stesso failure |
| `/tmp/envai-events-picker-20261110/checks/console-e2e-bounded.log` | 226 scenari, 223 PASS, 3 FAIL | Ancora FAIL |
| `/tmp/envai-events-picker-20261110/checks/console-e2e-final.log` | 226 scenari, sei worker, 207 PASS, 19 FAIL | Inviti PASS; il nome del log non indica una suite interamente verde |
| `/tmp/envai-events-picker-20261110/checks/console-e2e-verified.log` | 226 scenari, due worker, 226 PASS | PASS, durata registrata 1,9 secondi |

La cache Playwright corrente riporta `status: passed` e zero test falliti. Il confronto Git fra baseline `d0fce9eaa950dca209d23963590321d2dbb6e0a1` e HEAD corrente non rileva modifiche al test inviti, fixture onboarding, form login, servizio e hook autenticazione. I run isolati falliti mostrano che il problema non richiede necessariamente concorrenza fra file o sovraccarico della suite completa.

## Interpretazione e limiti

- Confermato: manca una sincronizzazione sul POST di cui viene controllato il body.
- Confermato: il test alterna failure e successo senza modifiche ai sorgenti interessati; il segnale è intermittente e non una regressione attualmente riprodotta da questa indagine.
- Alta confidenza: la lettura anticipata del registro spiega il failure `undefined`.
- Non dimostrato: l'esatto ordine temporale delle richieste nel singolo run fallito. Non è stato conservato un trace network utilizzabile negli artefatti esaminati; la directory corrente dei risultati contiene soltanto `.last-run.json`.
- Non dimostrato: un errore backend, SMTP, OpenRouter, filesystem o una violazione della protezione dell'email. Questo scenario usa API simulate nel browser.

## Raccomandazione

Correggere soltanto la sincronizzazione del test in un task implementativo separato: attendere esplicitamente il POST di login o lo stato autenticato prima di leggere e confrontare il body. L'attesa sulla richiesta va predisposta prima del click. Conservare integralmente l'asserzione sull'email risolta e sulla password; non introdurre sleep fissi, aumenti arbitrari dei timeout o retry per mascherare il segnale. Verificare poi il caso isolato e la suite completa. Nessuna correzione è stata applicata durante questa ispezione.
