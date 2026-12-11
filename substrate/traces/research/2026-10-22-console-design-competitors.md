---
document_type: mycelium-research
status: completed
created_at: 2026-10-22
baseline_commit: 5a6c6d88a2bff9deedd6c4b16b84acbed08fc34b
working_branch: feature/user-company-projects
scope: Proposta di design della console Envai Teams, confrontata con OpenRouter, Dify e Langfuse
---

# Proposta di design della console Envai Teams

## Ambito e sintesi

Ricerca e proposta, non implementazione. L'utente ha chiesto di lasciare sospesi i conflitti con alpha e studiare i competitor, in particolare OpenRouter. Nessuna modifica alla console, ai runtime, ai permessi o ai workflow. La ricerca non autorizza nuove schermate gestionali o un nuovo flusso di esecuzione a consumo.

La direzione consigliata è una console operativa orientata al progetto: la chiarezza di ricerca, filtri e dettagli di OpenRouter, con configurazione dei team e workspace di Envai al centro. La pagina attuale del profilo diventerebbe la sezione Account; la futura home del progetto mostrerebbe attività e consumi verificabili, non una scheda anagrafica né un catalogo modelli.

## Fonti e metodo

- Osservazione diretta nel browser di [OpenRouter Models](https://openrouter.ai/models), incluse le viste lista e tabella, e del [dettaglio di un modello](https://openrouter.ai/recursive/flint-v1.0:free), il 22 ottobre 2026.
- Consultazione della [documentazione organizzazioni di OpenRouter](https://openrouter.ai/docs/cookbook/administration/organization-management). Le impostazioni autenticate non sono state esplorate: nessun account creato o login effettuato.
- Consultazione di [Manage Apps di Dify](https://docs.dify.ai/en/cloud/use-dify/workspace/app-management) e osservazione nel browser dello [screenshot ufficiale di modifica dell'app](https://assets-docs.dify.ai/dify-enterprise-mintlify/en/guides/management/63a449e9a8ae337b9c067165d1674a45.png). Lo screenshot documenta un pattern, non prova che ogni versione corrente della console abbia lo stesso aspetto.
- Consultazione della [documentazione dashboard di Langfuse](https://langfuse.com/docs/metrics/features/custom-dashboards). Il browser non ha caricato correttamente questa pagina; le osservazioni si basano sul testo ufficiale recuperato, non su un'ispezione della console privata.
- Lettura del codice corrente di `apps/console`, delle API company/progetti e dei servizi `UsageReport` e `ProjectLogs`. Controverifica tramite locator e analyzer indipendenti.
- Riferimento locale PostHog della skill `web-design-references` come confronto per superfici calde e accento ambra, non come fonte per funzioni o autorizzazioni.

## Cosa prendere dai riferimenti

| Riferimento | Osservazione verificata | Adattamento proposto |
| --- | --- | --- |
| OpenRouter Models | Ricerca e filtri in evidenza, passaggio lista/tabella, metadati confrontabili, ordinamento | Liste di team e agenti con informazioni utili prima di aprire il dettaglio |
| OpenRouter dettaglio modello | Nome e identificativo copiabile, azione primaria distinta, proprietà sintetiche, navigazione fra sezioni e tabelle di dettaglio | Dettaglio team/agente con identità, configurazione e sezioni leggibili |
| OpenRouter organizzazioni, documentazione | Cambio di contesto esplicito e attività filtrabile per key | Company e progetto sempre visibili; consumi attribuiti alle key del progetto |
| Dify, documentazione e screenshot | Configurazione distinta dalla preview, azioni contestuali e dialogo breve per nome/descrizione | Form ampi per prompt e strumenti; dialoghi soltanto per modifiche semplici |
| Langfuse, documentazione | Filtri condivisi fra viste analitiche, grafici e dettaglio operativo | Consumi per intervallo e attività con drill-down coerente |

Non importare il modello autorizzativo dei competitor. In Envai le key sono risorse condivise del progetto, non chiavi personali filtrate per creatore. Non copiare neppure crediti prepagati, BYOK, canvas workflow o dashboard personalizzabili: non sono requisiti di questa proposta.

## Direzione visiva

### Una console chiara, compatta e riconoscibile

- Superfici di lavoro bianche o quasi bianche, sfondo neutro leggermente caldo e testo grafite. Ridurre il beige dominante della prima base, senza applicare il viola di OpenRouter a tutto il prodotto.
- Mantenere l'ambra come accento di Envai, usato per azione primaria, focus e selezione; evitare di trasformarlo in sfondo di tutte le card.
- Sidebar chiara e stabile. Il grande pannello scuro della login non deve diventare una colonna scura permanente in ogni schermata.
- Tabelle come vista predefinita per inventari; card solo dove aiutano a capire composizione o riepilogo. Bordi per separare struttura, ombre leggere solo quando servono a distinguere livelli.
- Densità media: testo UI intorno a 14 px, campi a 16 px sul mobile, titoli di pagina 24-28 px, raggi indicativamente 8-10 px. Sono valori iniziali da validare, non token già applicati.
- Una famiglia sans leggibile; monospace soltanto per ID, nomi tecnici e snippet. Nessuna scelta di font richiede una chiamata esterna al caricamento.
- Stati con icona e testo, mai solo colore. Focus visibile e contrasti misurati su ogni superficie; animazioni brevi e nessuna decorazione continua.

La palette corrente è in [globals.css](../../../apps/console/src/app/globals.css). Va trattata come base tecnica modificabile dopo approvazione del design, non come identità di marca già approvata dall'utente.

## Struttura della navigazione proposta

La shell deve rendere evidente il confine `company -> progetto`. Due selettori persistenti nella sidebar e un breadcrumb nella pagina evitano che una modifica o una revoca avvengano nel progetto sbagliato.

```text
Envai Teams
[Azienda selezionata v]
[Progetto selezionato v]

Panoramica
Team
Agenti
Workspace
Attività
Consumi
Chiavi API
Strumenti

Azienda e membri       solo per chi è autorizzato
Account
Documentazione
```

Questa è l'architettura informativa futura. Le voci non vanno rese cliccabili nel prodotto finché non esistono schermate funzionanti.

- Il contesto progetto deve essere nell'URL e verificato dalle API su ogni richiesta. Cambiare progetto deve invalidare i dati della vista precedente; non introdurre un progetto corrente globale nella sessione Laravel.
- Azienda e membri sono un ambito separato dai dati del progetto. L'admin company ha gestione aziendale; il semplice user vede solo i progetti assegnati.
- Il menu Account ospita profilo, verifica email e logout. Il flag globale super admin non sostituisce il ruolo della company selezionata.
- Una futura palette da tastiera può inizialmente cercare pagine e azioni note, senza promettere una ricerca globale di contenuti o risorse non indicizzate.

## Schermate principali

### Panoramica del progetto

La home deve rispondere a quali risorse esistono, quale attività è stata registrata e quanto consumo è osservato. Non deve richiedere di leggere il profilo dell'utente prima di lavorare.

```text
Azienda / Progetto                              Account

Panoramica                         [Ultimi 7 giorni v]

[Spesa osservata] [Invocazioni] [Turni registrati]

Consumi nel periodo                Ripartizione per key
[grafico per valuta]               [tabella compatta]

Attività recente                   Risorse del progetto
[eventi con tipo e chat]           [Team] [Agenti] [Workspace]
```

I blocchi sono proposti, non dati già collegati nella console. Niente valori dimostrativi presentati come reali. Mostrare valuta, finestra temporale e costo non disponibile quando necessario; lo zero deve significare zero osservato, non dato mancante.

A progetto vuoto sostituire grafici e indicatori con onboarding contestuale: creare un team o un workspace per chi può farlo; creare un progetto solo per admin/super admin. Se un user non ha progetti assegnati, indicare il contatto con l'admin, non offrire un'azione che sarà vietata.

### Team e agenti

Lista con ricerca, ordinamento, nome, descrizione breve e proprietà realmente disponibili. In una riga team mostrare orchestratore e composizione; evitare un generico badge Attivo se il backend non fornisce quel significato.

Nel dettaglio team, una rappresentazione semplice `orchestratore -> agenti` aiuta più di un canvas libero. Affiancare un elenco accessibile degli stessi agenti; la grafica non deve essere l'unico modo di capire o modificare la composizione.

Il dettaglio agente usa sezioni Generale, Istruzioni, Strumenti e Permessi. Prompt e configurazioni complesse meritano una pagina dedicata, non una modale stretta. Non proporre `MAX_TOKENS` sull'agente o un editor di workflow a nodi senza requisiti ulteriori.

Una preview con esecuzione è una funzione separata: richiede una credenziale di progetto esplicitamente autorizzata e il relativo flusso di attribuzione. Non deve partire con la sola sessione umana o con una key presa automaticamente.

### Workspace

Elenco di workspace e dettaglio con Chat, Wiki, Skills, Memoria e File. Queste sezioni devono rimanere dentro il workspace, non diventare contenitori globali del progetto.

La creazione di una chat deve mostrare la scelta obbligatoria del team e comunicarne il vincolo. La cronologia della chat appartiene al workspace; non è il contenuto del pannello Attività. Nessuna interfaccia di versioning di memoria o skills viene proposta senza un relativo contratto.

### Attività e consumi

Attività in tabella con timestamp, tipo, chat, key di origine e, dove disponibile, key dell'azione. Filtri iniziali: periodo, tipo evento, chat e key. Una riga apre un pannello laterale di metadati, con collegamenti alle risorse autorizzate.

La vista Consumi separa grafico e tabella analitica, mantenendo periodo e filtri. Non confondere invocazioni provider e turni, né sommare valute diverse o duplicare proiezioni contabili. I log non devono esporre prompt, output dei tool o file.

### Chiavi API e impostazioni

Tabella con nome, identificativo, scope, stato e scadenza. Creazione in un dialogo breve; segreto mostrato e copiabile solo al momento dell'emissione. Dopo, si copia l'ID e si può revocare la key: non promettere di recuperare o copiare il token già emesso.

Membri, inviti e ruoli della company restano in una pagina aziendale, distinta dalle key del progetto. Descrivere esplicitamente il progetto nella conferma di revoca o cancellazione.

### Login e account

Login più compatta, logo piccolo, titolo breve, form e messaggi leggibili. Sul desktop un pannello secondario può restare, ma senza occupare metà pagina per testo generico; su mobile il form deve restare immediatamente utilizzabile.

L'attuale Panoramica account resta utile come Account. Non usare ID utente, email verificata o flag super admin come indicatori principali della futura home del progetto. Non aggiungere pulsanti SSO/OAuth, signup o reset soltanto per imitare i competitor: ogni flusso deve essere implementato e verificato.

## Cosa consentono già le API

| Elemento della proposta | Evidenza nel codice | Limite |
| --- | --- | --- |
| Selettori company/progetto | `IndexCompanyAction`, `IndexProjectAction`, `TenancyAccess` | API già presenti; non serve inventare un BFF per le liste autorizzate |
| Costi giornalieri, invocazioni, turni registrati, costi sconosciuti e ripartizione per key | `Services/Reporting/UsageReport.php` | Periodo limitato, valute separate, media con aggregati distinti |
| Consumi company per progetto | `UsageReport::company` | Riservati a admin company/super admin |
| Attività per progetto | `Services/Reporting/ProjectLogs.php` | Solo metadati sanitizzati; filtri periodo/chat/key/tipo |
| Schede di team, agenti, workspace e key | Route CRUD e Resource esistenti | UI ancora da realizzare e autorizzare |
| Profilo account | `/auth/me` e console corrente | È l'unico dato già collegato oggi alla UI |

Percentili di latenza, tasso di successo, totale token aggregato, budget e un riepilogo globale di tutti i progetti non sono forniti dai report attuali. Si possono valutare in seguito, ma non devono diventare card finte nella prima dashboard. `completion_count` va etichettato come turni registrati, non come esecuzioni riuscite.

Fonti locali principali: [UsageReport](../../../apps/control-plane/app/Services/Reporting/UsageReport.php), [ProjectLogs](../../../apps/control-plane/app/Services/Reporting/ProjectLogs.php), [IndexCompanyAction](../../../apps/control-plane/app/Actions/v1/Company/IndexCompanyAction.php), [IndexProjectAction](../../../apps/control-plane/app/Actions/v1/Project/IndexProjectAction.php), [direttiva tenancy](../../../apps/control-plane/substrate/directives/auth/DRC-envai-company-project-tenancy.md), [aspettativa company/progetti](../../../apps/control-plane/substrate/expectations/auth/EXP-company-project-access-and-accountability.md).

## Prossimo deliverable suggerito

Prima di implementare altre schermate, preparare e approvare tre mockup coerenti: panoramica del progetto popolata e vuota, lista team, dettaglio agente. Includere una variante mobile, gli stati di caricamento/errore e una sessione senza permessi amministrativi. La login può seguire lo stesso sistema visivo senza bloccare la validazione dei flussi principali.

Questa ricerca non è un piano esecutivo approvato. PR e conflitti restano sospesi come richiesto; nessun commit, push o modifica della demo è stato effettuato. Test applicativi e coverage N/A per il solo documento; verifica pertinente: fonti, link e Markdown.
