# Export Proceeds Radar (EDPMS / eBRC)

A free, single-binary tool for small Indian exporters. Log each **shipping bill** and each **inward remittance**, map staggered buyer payments to the bills they settle, and see — months ahead — which bills are closing in on their FEMA realisation due date before RBI's EDPMS shows them overdue. Once the money lands, it nudges you to generate the **eBRC** and have your bank close the bill in **EDPMS**.

Part of **[Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/)** — free, open-source tools for micro and small businesses in India and the Philippines. Explainer: <https://sreenivas-sadhu-prabhakara.github.io/export-proceeds-radar-edpms-ebrc/>

## What it does

- **Shipping-bill register** — port code, number, shipping bill date, date of export, buyer, country, invoice currency, full export value, any reduction/write-off the AD bank approved, a per-bill realisation period override (use it for a warehouse or project export, or one settled in rupees), an extension date, AD bank, eBRC number and date, and an "EDPMS closed by bank" tick.
- **Remittance register** — IRM / bank reference, date credited, remitter, currency, amount, and a **many-to-many mapping** to shipping bills. Every line is checked: same currency, the remittance is never mapped beyond its own amount, and no bill is mapped beyond what it expects across all remittances.
- **Suggested mapping** — proposes how to spread a remittance: bills of a buyer matching the remitter first, then oldest due date first. It proposes; you save.
- **Radar for any date** — per bill: due date and its basis, days to due, realised %, outstanding, stage (open / watch / due very soon / overdue / realised-close-it / closed) and the next action. Realisations count from the date credited, so you can look back or ahead.
- **Nudges** — chase the buyer, ask the bank about an extension before the due date, map unmapped remittance money, generate the eBRC, have the bank close the bill in EDPMS, check a late realisation with the bank.
- **Per-currency exposure** — expected, realised, outstanding, overdue, ageing bands, unmapped receipts. Currencies are never added together.
- **CSV** — import shipping bills (merge, per-line warnings); export the bills and the radar.

## Who it's for

Small exporters — garment and handicraft units, spice and food exporters, engineering shops, merchant exporters — with many shipping bills and buyers who pay late, in parts, or several invoices in one wire.

## The named rules it implements

| Rule | Source | How the tool uses it |
|---|---|---|
| Full export value to be realised and repatriated within nine months — from the date of shipment for goods, the date of invoice for services | Foreign Exchange Management Act, 1999; Regulation 5(1)(a), Foreign Exchange Management (Export **and Import** of Goods and Services) Regulations, 2026 (Notification No. FEMA 23(R)/2026-RB dated 13 January 2026, in force from 1 October 2026; "nine months" substituted for "fifteen months" by FEMA 23(R)/(1)/2026-RB dated 22 September 2026, w.e.f. the same day) | Due date = date of export + period. **Default 9 months, editable — check current rules.** Per-bill override. |
| Twelve months where the export is invoiced and/or settled in Indian Rupees | First proviso to Regulation 5(1) of the same Regulations ("eighteen months" substituted by "twelve months" by FEMA 23(R)/(1)/2026-RB dated 22 September 2026) | A bill whose invoice currency is INR gets the rupee period. **Default 12 months, editable — check current rules.** A foreign-currency invoice *settled* in rupees is not something the tool can see: set the months on that bill. |
| Nine months from the date of sale for goods sent to a warehouse outside India; project exports as per the contract's payment terms | Regulation 5(1)(b) and 5(1)(c) of the same Regulations | Not modelled: enter the date of sale from the warehouse as the date of export, and set the months per bill for a project export. |
| The 2026 Regulations supersede the 2015 Regulations, and A.P. (DIR Series) Circular No. 20 dated 16 January 2026 supersedes the Master Direction on Export of Goods and Services, both from 1 October 2026 | Preamble to FEMA 23(R)/2026-RB; para 7 of A.P. (DIR Series) Circular No. 20 dated 16 January 2026 (RBI/2025-26/194) | RBI still publishes FED Master Direction No. 16/2015-16 reading "nine months" and citing the 2015 Regulations. Finding that figure there is **not** confirmation that it is current: this tool cites the Regulations. |
| Extension of the realisation period; reduction / write-off of export value | Second proviso to Regulation 5(1) — the AD bank may extend on the exporter's request stating the reasons for the delay; Regulation 5(2) puts the follow-up on the AD bank | You record what the bank approved: an extended date replaces the due date; a reduction lowers what is expected. The tool does not judge eligibility. |
| Shipping bills outstanding until the AD bank reports realisation | RBI Export Data Processing and Monitoring System (EDPMS) | Nudges you to have every remittance mapped by the bank; a bill stays "realised — close it" until you tick that the bank has closed it. No caution-list threshold is stated: that decision rests with RBI and the AD bank. |
| Electronic Bank Realisation Certificate | DGFT eBRC | Nudges once a bill is fully realised; records its number and date. Refuses an eBRC on a bill with nothing mapped, and refuses to unmap the last remittance behind a recorded eBRC. |

**Shipments exported between 13 November 2025 and 30 September 2026 carry an unconfirmed due date.** RBI raised the general period from nine months to fifteen by Notification No. FEMA 23(R)/(7)/2025-RB dated 13 November 2025 and restored nine by FEMA 23(R)/(8)/2026-RB dated 5 June 2026, and the 2026 Regulations save "things done or omitted to be done before such supersession". No RBI text states which period a shipment made inside that window keeps, and secondary advisories contradict each other on it, so the tool does not pick a side: it marks the due date **period unconfirmed** next to the countdown, in the nudge list and in the radar CSV, until you set the months on that bill. Nothing here is a substitute for asking your AD bank.

Tool conventions (not law): due-date months clamp to the end of a shorter month (31 May + 9 months = end of February), realisation on the due date counts as in time, reminder points 90/30/7 days (editable), fixed ageing bands.

## Install and run

Go 1.25 or later, standard library only.

```sh
go build -o export-proceeds-radar-edpms-ebrc .
./export-proceeds-radar-edpms-ebrc                       # http://127.0.0.1:8080/
./export-proceeds-radar-edpms-ebrc -addr 127.0.0.1:8165 -data ~/exports.json

gofmt -l . && go vet ./... && go test ./...
```

Data lives in one JSON file (`-data`, default `./export-proceeds-radar-edpms-ebrc-data.json`), written atomically with owner-only permissions. Back it up by copying it.

Layout: `main.go` (flags), `server.go` (stdlib JSON API + embedded `web/`), `store.go` (the JSON file), `internal/radar/` (pure logic and tests), `docs/` (the Pages explainer).

## Scope and accuracy

What it does **not** do:

- It does **not** connect to EDPMS, ICEGATE, the DGFT platform or any bank, and makes no network call at all. It knows only what you type in; a bill can be open in EDPMS whatever this tool shows.
- It does **not** convert currencies or hold exchange rates. A remittance can only be mapped to bills in its own currency; bank charges deducted abroad are not modelled — enter the amount as the bank reports it and handle any shortfall as a reduction your bank approves.
- It does **not** decide whether you qualify for an extension or write-off, or state the caution-list threshold, or model warehouse exports (nine months from the date of sale), project exports (the contract's payment terms), or an export settled in rupees against a foreign-currency invoice — set the months on those bills after checking with your AD bank. There is no separate period for SEZ units, status holders, EOUs or EHTP/STP/BTP units: Regulation 5(1) applies to all of them.
- It does **not** generate the eBRC; it reminds you and records the number.
- All currencies are treated as two-decimal (enter zero-decimal currencies such as JPY with `.00`).
- Not legal or banking advice. Confirm the realisation period and any extension or write-off with your AD bank and RBI's current Regulations and A.P. (DIR Series) circulars — not the Master Direction, which has been superseded since 1 October 2026 but is still published.

Decisions made while building (no questions asked): both realisation periods are settings rather than constants because RBI has changed them twice inside a year; a bill in the 13 Nov 2025 – 30 Sep 2026 window gets a due date marked unconfirmed rather than a guessed cohort rule; "date of export" defaults to the shipping bill date unless you enter one; mapping suggestions prefer an exact (case-insensitive) buyer = remitter name match.

## License

MIT — see [LICENSE](LICENSE).
