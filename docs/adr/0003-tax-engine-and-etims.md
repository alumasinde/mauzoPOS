# ADR 0003 - Tax engine and KRA eTIMS (OSCU)

Status: accepted (Phase 10)

## Context

Kenyan VAT-registered businesses must transmit every sale to KRA through eTIMS and print
KRA's signature on the receipt. The till must keep selling when the internet or KRA is
down, and KRA numbers invoices per device: a gap or a reused number is a compliance
problem that cannot be undone.

## Decisions

1. **Tax types, not free rates.** Products carry a KRA tax type (A-E). Rates are
   effective-dated rows (`tax_rates`); a sale stores the code and rate it was charged
   (`sale_items.tax_code`, `tax_rate`). An hourly job moves `products.vat_rate` (what tills
   price with, also offline) to the rate in force. Prices are VAT-inclusive; tax is computed
   per line and rounded half-up (`pkg/taxcalc`), the same way the invoice is built.
2. **OSCU, one device per branch.** No local VSCU/hardware. The communication key is
   stored AES-GCM-encrypted with `ENCRYPTION_KEY`.
3. **The queue is derived from the database.** `etims_invoices` rows are created
   idempotently (unique per source) both at checkout and by a sweep over sales, returns and
   voids since the device went live. A crash between committing a sale and queuing it
   cannot lose an invoice.
4. **Numbering under a named lock.** `GET_LOCK('mauzo.etims.<device>')` serialises every
   sender (API replicas and the worker). Invoices go FIFO; the number is taken at the first
   send and kept until KRA settles it:
   - accepted → signed; counter advances;
   - unknown outcome (timeout, 5xx, 999) → resend the *same* number later (backoff);
   - 994 on a resend → KRA has it; marked *review*; 994 on a first send → our counter was
     behind; skip ahead;
   - rejected (data) → number released and reused by the next invoice;
   - device refused (900-903) → device in error, retried every 10 min, recovers by itself.
   An unsettled numbered invoice blocks the ones behind it, so numbers stay in order.
5. **Credit notes, never deletions.** Refunds and voids become `rcptTyCd = R` invoices
   pointing at the original's number and wait until the original is signed. A sale voided
   before it was ever sent is cancelled instead.
6. **Checkout waits briefly.** The online checkout waits up to 6 s for KRA so the first
   receipt carries the stamp; otherwise the receipt prints *awaiting KRA signature* and the
   stored snapshot is completed with the stamp when read later (reprints, back office). The
   receipt snapshot itself is never re-rendered.

## Consequences

- One slow or broken invoice holds a branch's queue until it is settled - by design, since
  numbers must stay in order. The eTIMS page surfaces it with the KRA answer.
- Rotating `ENCRYPTION_KEY` requires re-initialising devices.
- Everything is tested against `etims/etimstest`, a fake OSCU that enforces headers,
  sequence, arithmetic and credit-note rules; a sandbox run is still required per
  business before production.
