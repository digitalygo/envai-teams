# Configurazione di Stripe e del webhook nella demo locale

Questa guida raccoglie i passaggi operativi per collegare Stripe in modalità test alla demo locale già attiva (`envai-console-demo-20261022`). Per il riferimento completo del sottosistema finanziario consulta la [guida al credito aziendale e ai limiti di spesa](billing.md).

La demo è già attiva con le migrazioni applicate; non servono nuove migrazioni, reseed o riattivazioni iniziali, e nessun pagamento live è stato verificato.

## 1. Dove inserire le chiavi segrete di Stripe

Lo stack della demo non legge il file `.env` nella root del repository. Le credenziali segrete risiedono esclusivamente nel file privato dell'host `/home/lorenzo/.cache/envai-demo-billing-20261030/billing.secrets.env` con permessi `0600`.

Apri `/home/lorenzo/.cache/envai-demo-billing-20261030/billing.secrets.env` e modifica solo le due variabili di Stripe con valori di test:

```dotenv
STRIPE_SECRET=sk_test_...
STRIPE_WEBHOOK_SECRET=whsec_...
```

Rispetta questi vincoli quando aggiorni il file:

- Usa una chiave `sk_test_...` proveniente dallo stesso account o sandbox Stripe su cui autentichi la Stripe CLI.
- Lascia invariato il segreto HMAC già generato (`ENVAI_BILLING_SERVICE_SECRET`) e non copiarlo né sostituirlo: è condiviso tra `control-plane`, `queue`, `scheduler` e `gateway`.
- Mantieni i permessi `0600` sul file e non sovrascriverlo per intero.
- Non incollare mai segreti reali in chat e non committarli in Git.

## 2. Come installare e avviare il tunnel webhook con Stripe CLI

La consegna locale dei webhook di test usa `stripe listen` e non richiede un URL pubblico, ngrok o un endpoint registrato nella dashboard di Stripe.

1. Installa la Stripe CLI seguendo la [guida ufficiale all'uso di Stripe CLI](https://docs.stripe.com/stripe-cli/use-cli) e consulta la [documentazione ufficiale sui webhook di Stripe](https://docs.stripe.com/webhooks) per i dettagli sul funzionamento degli eventi.
2. Esegui il login sull'account o sandbox Stripe associato alla tua `sk_test_...`:

   ```bash
   stripe login
   ```

3. Avvia il forwarding verso l'edge locale sulla porta `8111`. Se esegui la Stripe CLI direttamente sulla macchina demo:

   ```bash
   stripe listen --forward-to http://127.0.0.1:8111/api/v1/billing/webhooks/stripe
   ```

   Se invece esegui la Stripe CLI dal tuo Mac collegato in VPN, inoltra verso l'indirizzo VPN della macchina demo al posto di `127.0.0.1`:

   ```bash
   stripe listen --forward-to http://100.115.67.57:8111/api/v1/billing/webhooks/stripe
   ```

4. Lascia il terminale aperto per tutta la durata dei test e non passare il flag `--live`.
5. Copia il segreto `whsec_...` stampato da `stripe listen` nella variabile `STRIPE_WEBHOOK_SECRET` dentro `/home/lorenzo/.cache/envai-demo-billing-20261030/billing.secrets.env`. Questo segreto appartiene alla sessione della CLI ed è diverso dal segreto di un eventuale endpoint configurato nella dashboard di Stripe. Se la CLI stampa un nuovo `whsec_...` in una sessione successiva, aggiorna `STRIPE_WEBHOOK_SECRET` e riesegui il reload dello stack descritto al punto 4.

## 3. Classificazione fiscale del prodotto

Le impostazioni runtime non segrete della demo si trovano in `/home/lorenzo/.cache/envai-demo-billing-20261030/billing.overlay.yaml` (mai in `billing.secrets.env`). I flag di attivazione e gli URL di ritorno sono già configurati in quel file; non modificare le policy di business esistenti.

1. Configura Stripe Tax nel tuo account Stripe di test.
2. Apri `/home/lorenzo/.cache/envai-demo-billing-20261030/billing.overlay.yaml` e individua l'ancora condivisa per i servizi PHP che definisce `BILLING_STRIPE_TAX_CODE`.
3. Imposta `BILLING_STRIPE_TAX_CODE` con il codice Stripe Tax effettivo della classificazione fiscale del prodotto (ad esempio `txcd_...`). Non inserire codici fiscali personali o partite IVA, non inventare un codice Stripe Tax e non cablare un'aliquota fissa del 22%.

Finché `STRIPE_SECRET`, `STRIPE_WEBHOOK_SECRET` o `BILLING_STRIPE_TAX_CODE` restano vuoti, i pagamenti risultano non pronti (`payments_configured: false`).

## 4. Come ricaricare i container della demo dopo le modifiche

Dopo aver salvato `STRIPE_SECRET`, `STRIPE_WEBHOOK_SECRET` e `BILLING_STRIPE_TAX_CODE`, spostati nella root del repository ed esegui il target di reload dedicato:

```bash
cd /home/lorenzo/Documents/github-digitalygo/1-1-5-envai-aaas
make -f Makefile -f /home/lorenzo/.cache/envai-demo-billing-20261030/verification.mk DEMO_BILLING_APPROVED=1 demo-billing-reload
```

Questo comando ricrea esclusivamente i container `control-plane`, `queue`, `scheduler` e `gateway` per recepire le variabili aggiornate, senza toccare `console` né i database PostgreSQL.

## 5. Come verificare il pagamento in console

1. Accedi come amministratore aziendale alla [pagina di fatturazione della company](http://100.115.67.57:8111/console/settings/company/billing/). In alternativa, il [percorso legacy opzionale](http://100.115.67.57:8111/console/billing/) reindirizza gli amministratori aziendali alla stessa pagina.
2. Verifica che il pulsante **Ricarica** sia disponibile e che non compaia l'avviso di configurazione Stripe mancante. I flag API `enabled` e `payments_configured` sono facoltativi: controllali solo se identifichi esplicitamente la risposta API del wallet, senza bisogno degli strumenti per sviluppatori del browser.
3. Avvia una ricarica di test reale tramite Stripe Checkout dalla pagina della console e completa il pagamento di test con il terminale `stripe listen` aperto.

Non usare `stripe trigger` per verificare l'accredito del wallet: gli eventi generici generati dalla CLI non contengono i metadati locali (`company_id`, `topup_id`, `quote_version`, `credit_minor`, `fee_minor`) né una riga corrispondente nella tabella `company_credit_topups`.
