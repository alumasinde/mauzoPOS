# KRA eTIMS - go-live guide

Mauzo POS talks to KRA through an **OSCU** (Online Sales Control Unit): one device per
branch, registered on the KRA eTIMS portal. Every sale, refund and void becomes a fiscal
invoice (refunds and voids are credit notes against the original invoice), sent in order
with gap-free invoice numbers. KRA's signature, internal data, CU invoice number and
verification QR code are printed on the receipt.

The code is complete. To go live a business only needs its KRA details.

## 1. What you need from KRA

| Item | Where it comes from |
|---|---|
| Business KRA PIN (e.g. `P051234567X`) | the taxpayer |
| KRA branch ID (`00` = head office) | eTIMS portal → branches |
| OSCU device serial number | eTIMS portal → register an **OSCU** device for the branch |
| Sandbox access | apply on the eTIMS portal; use it until KRA certifies the integration |

## 2. Server setup (once)

- `ENCRYPTION_KEY` must be set (≥ 32 characters, `openssl rand -base64 32`). It encrypts the
  communication key (`cmcKey`) KRA hands out. **Changing it later means initialising every
  device again.**
- `ETIMS_BASE_URL` - leave blank. Each device uses the official endpoint for its
  environment:
  - sandbox `https://etims-api-sbx.kra.go.ke/etims-api`
  - production `https://etims-api.kra.go.ke/etims-api`
- The **worker** must run (`docker compose` runs it; `dev` runs it too). It resends anything
  KRA could not take at checkout, every 30 s, in order.

## 3. Business setup (back office → KRA eTIMS)

1. **Business KRA PIN**: entered in the setup wizard's business details (Configuration →
   Setup wizard). It must match the PIN of every branch device.
2. **Products**: every product needs a **tax type** (A exempt, B 16 %, C zero-rated,
   D non-VAT, E 8 %) and a **KRA item classification**. The readiness panel lists products
   still missing them; the CSV import accepts `tax_code` and `etims_item_class` columns.
3. **Set up** each branch: environment, KRA PIN, branch ID, device serial → **Save**.
4. **Initialise with KRA** - KRA returns the communication key and CU ID.
   If KRA answers "device installed" (the serial was initialised elsewhere before), tick
   *already initialised* in the setup form and enter the key and CU ID KRA gave you.
5. **Download KRA codes** - units, packaging and the item-classification list (the product
   form searches it).
6. **Go live**. From then on every sale from that branch is sent to KRA.

Sales made before *Go live* are not sent. Pausing a branch keeps its sales queued; they go
out when it is switched back on.

## 4. How a sale is fiscalised

1. The till records the sale (online) and the API sends it to KRA at once, waiting up to
   **6 s** for the signature, so the receipt normally prints with KRA's stamp.
2. If KRA is slow or unreachable, the receipt prints **"eTIMS: awaiting KRA signature"**
   and the invoice stays queued. The worker sends it shortly after; any reprint (till or
   back office) then carries the full stamp and QR code.
3. Offline sales are queued on upload and sent by the worker.

> KRA's TIS guidance is to print only after the OSCU exchange. The 6 s wait achieves that
> whenever KRA is reachable; the "awaiting" receipt exists so a shop is never stuck at the
> counter during a KRA outage. If a business must never hand out an unsigned receipt, keep
> the till online and reprint once the invoice shows *Signed* on the KRA eTIMS page.

## 5. Guarantees (and the tests that hold them)

| Guarantee | How |
|---|---|
| Gap-free, in-order invoice numbers per device, even with several API replicas and the worker racing | MySQL named lock per device; FIFO queue; the number is taken at first send (`TestConcurrentSubmissionsAreGapFree`) |
| A lost answer never creates a second invoice | the same number is resent; KRA's "duplicate" (994) on a resend marks it *check on portal* (`TestLostAnswerIsResentWithSameNumber`) |
| A number KRA refused is reused, never skipped | rejection releases the number (`TestRejectedNumberIsReused`) |
| Our counter behind KRA's (e.g. after a restore) catches up by itself | 994 on a first send advances (`TestCounterBehindKRAAdvances`) |
| KRA outage | invoices queue in order and resume (`TestOutageQueuesInOrder`) |
| Device refused (900-903), e.g. a rotated key | the device shows the error and recovers by itself once KRA accepts it again (`TestDeviceErrorRecoversByItself`) |
| A crash between saving the sale and queuing it | the worker derives the invoices every sale/refund/void owes from the database (`TestRefundsAndVoidsBecomeCreditNotes`) |
| Arithmetic | inclusive prices; tax per line, rounded half-up; header totals are the line sums; checked against the sale total before sending |
| Device identity cannot change once it has numbered invoices | `TestIdentityLockedOnceUsed` |

## 6. Day-to-day

- **KRA eTIMS → Invoices** shows every invoice: *Waiting to send*, *Signed*, *Refused by
  KRA* (fix the cause - usually a product's classification - then **Resend**), *Check on
  KRA portal* (KRA has the number but the signature was lost: confirm it on the portal).
- **Send waiting invoices now** pushes the queue without waiting for the worker.
- The platform console's dashboard shows refused invoices and devices across tenants.

## 7. Tax rates

Statutory rates live in the platform console (**Tax rates**), effective-dated and
future-only. On the effective date the worker moves every product to the new rate; past
sales keep the rate they were charged.

## 8. Not yet verified against KRA

The integration follows KRA's OSCU specification (v2.0) and is tested against a faithful
fake OSCU. Run the full flow on the **sandbox** (initialise, codes, a sale, a refund, a
void, an outage) before switching a branch to production, and keep the KRA certification
evidence with the business.
