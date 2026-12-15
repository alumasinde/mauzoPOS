# Deploying Mauzo POS to customer sites

How a multi-customer install is laid out: one central server hosts every
shop, and the only software inside a shop is the till app. This is the
rollout runbook; `deploy/README.md` is the technical reference for the
compose stack itself.

## The split

**Your VPS (one box hosts all shops):**

- The Docker stack in `deploy/`: MariaDB, `api`, `worker`, `web` (nginx +
  the back office + platform admin), `migrate`, `backup`.
- Three hostnames pointed at the server, one TLS certificate covering all
  of them:
  - `app.<domain>` - the back office every shop owner logs into
  - `admin.<domain>` - the platform admin, yours only
  - `api.<domain>` - what tills and the web apps call
- `.env.production`: `ENCRYPTION_KEY` (encrypts each shop's Daraja
  credentials and eTIMS communication keys - losing it means every shop
  re-enters them), DB passwords, SMTP for password recovery, and
  `PUBLIC_BASE_URL` which must be real https because Safaricom's M-Pesa
  callbacks and KRA's eTIMS service reach the server over it.

**Inside each shop:** tills only. No local server, no database at the
shop, nothing to back up on site. The shop owner's computer just needs a
browser for the back office.

## Onboarding a new supermarket

Everything below is self-service for the shop once you hand over a login.

1. **You** (platform admin, `admin.<domain>`):
   - Create the tenant and its subscription plan.
   - Set module entitlements: enable `mpesa`, `butchery`, `liquor`,
     `loyalty`, `credit`, `delivery`, etc. only where they apply (a
     butcher counter needs butchery; a licensed wines & spirits section
     needs liquor; a minimart probably needs neither).
   - Optionally force-enable/lock modules per tenant.
2. **The shop owner** (back office, `app.<domain>`):
   - Runs the setup wizard: business profile, branches, receipt options.
   - Adds employees, roles and cashier PINs.
   - Loads products, prices, stock, suppliers.
   - Enters **their own** Daraja credentials under M-Pesa settings
     (consumer key/secret, STK passkey, shortcode) and maps branch
     tills/paybills. Every shop uses its own Safaricom account - yours is
     never involved.
   - Configures **their own** eTIMS device per branch under KRA eTIMS
     (KRA PIN, branch ID, device serial, communication key), then
     initialises and goes live. Sales are signed by your server's
     `etims-sweep` worker talking to KRA - not by the tills.
   - Chooses enabled tender methods under Settings
     (`payments.methods`).

## Installing a till

Per checkout lane (or back-office PC that needs POS access):

1. Copy `MauzoPOS.exe` to the Windows machine and run it. There is no
   installer today - the exe is self-contained; a proper installer is
   just a `wails build` flag away if you want Start-menu entries.
2. On the activation screen enter:
   - **API URL**: `https://api.<domain>`
   - **Activation code**: issued in the shop's back office under
     Team & access → POS terminals → Activate (one-time, expires).
3. The till exchanges the code for a device token, downloads the full
   catalog into a local SQLite database, and is ready.
4. It sells **offline**: sales queue in a local outbox and upload when
   connectivity returns. Internet is needed to sync, not to sell.
5. Re-pairing a replacement PC: issue a new code for the same terminal
   (the back office warns that pairing moves the till).

Peripherals attach to the till directly: ESC/POS receipt printer
(and cash drawer kicked by it), keyboard-wedge barcode scanner, and a
serial scale reading continuous weight frames (set
`pos.scale_serial_port` / `pos.scale_serial_baud` in Settings).

## What talks to what

```text
Shop till (MauzoPOS.exe)
  └─ https → api.<domain>   activate, catalog sync, sale upload,
                            heartbeat, M-Pesa STK status
Shop browser
  └─ https → app.<domain>   back office SPA → api.<domain>
Safaricom Daraja
  └─ https → api.<domain>   STK callbacks (per-shop credentials)
KRA eTIMS (OSCU)
  └─ ← api/worker           invoice signing, per-branch device keys
Platform admin (you)
  └─ https → admin.<domain> tenants, plans, modules, POS releases, tax
                            rates, cross-tenant sync/eTIMS health
```

## Updates

- **Server**: `deploy/update.sh` - backs up and restore-checks, rebuilds
  or pulls tagged images, migrates, restarts, waits for health.
- **Tills**: publish a build on the platform POS releases page (stable /
  beta channels, optional minimum supported version). Tills learn about
  it in their heartbeat and show an update notice; the cashier downloads
  it. No re-activation.

## Sizing and reliability notes

- A 2 vCPU / 4 GB VPS comfortably hosts several shops; the stack is
  light. 3 supermarkets with 6-15 tills total is well inside that.
- One `api` replica is the supported shape (PIN lockouts, supervisor
  grants and rate limits live in memory until they move to Redis).
- Backups run nightly and are restore-checked automatically, but set
  `BACKUP_COPY_CMD` so a copy leaves the box (rclone to B2/S3).
- If a shop's internet drops, tills keep selling from local stock; they
  catch up when the link returns. If _your_ server drops, every shop
  keeps selling but nothing syncs and no M-Pesa pushes arrive - the VPS
  is the single point of failure for back-office work, so monitoring
  (`--profile monitoring`) is worth enabling once you have real shops.
