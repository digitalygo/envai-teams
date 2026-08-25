# Debug ui

Pagina singola per provare le api del monorepo senza client esterni: workspaces,
agents, chats, stream SSE e risoluzione manuale dei client tools.

## Avvio

```bash
./run.sh
```

Lo script avvia `server.mjs` su porta 3333 (override con `PORT`) e inoltra le
chiamate `/api/v1/*` all'edge configurato con `EDGE_URL` (default
`http://localhost:8111`). Serve Node.js, nessuna dipendenza npm.

## Uso

1. Incolla una bearer jwt api key nel campo dedicato e premi Test.
2. Registra un client tool sul workspace (sezione Client tools).
3. Autorizza l'agente con i nomi dei tool nel campo External tools enabled del
   pannello Agents.
4. Apri una chat e invia un messaggio: quando il modello chiama un client tool
   compare una card pending con args e signature.
5. Incolla il risultato a mano nella textarea della card e premi Resolve.

## Note di sicurezza

Il bearer jwt incollato resta in `localStorage` del browser sotto la chiave
`envai-debug-api-key` ed è inviato solo all'edge locale. Non incollare chiavi di
produzione.
