# DISCOM Net-Metering Tracker

Track rooftop solar net-metering applications through a distribution licensee's stages, with an
SLA clock that runs against the party actually holding the application and an append-only history
that can support a delay complaint.

Part of [Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/) — free, open-source
software for micro and small businesses in India and the Philippines.
Explainer: <https://sreenivas-sadhu-prabhakara.github.io/discom-net-metering-tracker/>

---

## What it does

- **Follows each application through your licensee's stages** — the stages you entered, in the order
  its procedure sets them out, with the documents it asks for at each one.
- **Runs an SLA clock split by whose court the application is in.** When the DISCOM asks you for a
  document you record a hold; when you supply it you record a hand-back. The days in between accrue
  to you, are shown separately, and are **excluded** from the comparison against the licensee's
  timeline. A stage that is your own work — installing the plant — is measured against you.
- **Reports the states most tools hide.** A stage with no timeline entered reads *no SLA set*, never
  *on time*. A stage the application has moved past with nothing recorded reads *no record for this
  stage*, and says the tool makes no finding either way. An application whose profile has gone
  missing is reported at the top of the board, not quietly dropped from it.
- **Keeps an append-only history.** No edit path, no delete path, no back-dating. A correction is a
  new entry naming the one it supersedes; both stay visible. Every stage position and day count is
  derived by replaying that history — nothing is stored as a running total.
- **Produces a status snapshot for the customer** — one self-contained file stating the date it was
  prepared and that it is not a live page, plus a short text version and a prepared WhatsApp message
  you send yourself.

## Who it's for

Rooftop solar installers and small EPCs in India with roughly ten to a hundred pending connections,
where the final payment on a job sits behind a commissioning certificate and nobody can say which
applications are genuinely late and which are waiting on the installer's own paperwork.

## The named rules it implements

This tool implements **no licensee's rules**. It implements the arithmetic, and the rules are data
you enter. That is deliberate, and this table is the honest version of the usual "rules implemented"
section.

| What | Where it comes from | What this tool does |
|---|---|---|
| The legal framework for connectivity and metering of distributed generation | **Electricity Act, 2003**, and the technical standards published by the **Central Electricity Authority (CEA)** | Named here as the framework the subject sits under. No provision, regulation number or standard is quoted or encoded. |
| Net-metering stages, timelines, fees, forms and document checklists | Each **state electricity regulatory commission's** net-metering / rooftop solar regulations, and each **distribution licensee's published procedure** under them | **Entered by you, per licensee, with the source you read each figure in.** None is shipped, seeded or suggested. |
| Whether a figure can be relied on | You, confirming it against the current document | Until every entered figure has a source **and** a confirmation tick, every finding on that application is stamped **DRAFT** on screen and in anything exported, with each unconfirmed figure listed. |
| Day counting | This tool's own, stated convention | Elapsed calendar days. A stage opened and closed on one day took nought days. Weekends, public holidays and "working days" conventions are **not** applied, because they differ by licensee and state. |
| Money and quantities | — | Fees are integer **paise**; plant ratings are integer **watt-peak**. No floating point touches either. A total says so when it is partial. |

**No specific regulation, notification, circular, schedule, fee, timeline or form number appears
anywhere in this tool or its documentation.** Every citation in your register is one you typed.

## Install and run

Go 1.25 or later. Standard library only; no dependencies.

```sh
git clone https://github.com/Sreenivas-Sadhu-Prabhakara/discom-net-metering-tracker.git
cd discom-net-metering-tracker

go build -o discom-net-metering-tracker .
./discom-net-metering-tracker

# or straight from source
go run .

# a different port or data file
./discom-net-metering-tracker -addr 127.0.0.1:20332 -data ~/net-metering.json

# the tests
gofmt -l . && go vet ./... && go test ./...
```

Then open <http://127.0.0.1:20332/>. It binds to the loopback address and is not reachable from your
network unless you deliberately change `-addr`.

**First run:** go to *DISCOM profiles*, load the empty shape, rename its stages to your licensee's
own, delete the ones it does not have, add the ones it does, and fill in the timelines, fees, forms
and documents from its published procedure — with a note of where you read each figure. Then add
your connections.

## Your data, and who can read it

Everything lives in **one JSON file** at the path given by `-data`, printed at startup and shown in
the interface. It is written mode `0600` and written atomically (temporary file in the same
directory, then renamed), so an interrupted write cannot corrupt what you had. Back it up by copying
that one file. If the file is unreadable the tool **stops** rather than starting empty — an empty
register would look like an installer with no pending connections.

**That file holds personal data**: your customers' names, service addresses, consumer numbers and
phone numbers. Exactly who can read it:

- **you**, and anyone who can log in as you on that machine;
- **anyone with administrator or root rights** on that machine, who can read any file on it;
- **anyone holding a copy or a backup** of the file — a synced folder, a pen drive, a cloud backup;
- **nobody else.** The tool makes no outbound network call of any kind: no account, no telemetry, no
  analytics, no update check, no third-party script or font, and no connection to any DISCOM portal.
  The interface is embedded in the binary and served on loopback.

Exported files carry **no customer identifier in their names** — not the name, not the consumer
number, not your job reference — because a file name is the part of a file that is readable without
opening it. Nothing identifying is written to the tool's log output either.

## Scope and accuracy — what it does NOT do

- **It does not know any DISCOM's stages, timelines, fees or forms**, and it never will. There are
  dozens of licensees, their procedures differ, and the regulations behind them are amended. A
  number invented here would be wrong for almost every user and believed anyway.
- **It ships no example profile.** An operator who downloads an example copies its numbers. The tool
  shows the *shape* — the fields, with every value blank — in the interface and as a JSON download.
- **It gives the customer no live link.** There is no server and no hosting, so a page that updates
  itself cannot exist. You send a snapshot that states the date it was taken and says on its face
  that it is not live.
- **It sends no message.** The WhatsApp button opens WhatsApp on your own device with the text
  prepared. Nothing is ever displayed as sent, because the tool cannot know whether it was.
- **It applies no working-day calendar**, and no weekend or holiday rule.
- **It makes nobody compliant, certified or eligible.** A breach it reports is a finding against the
  timeline *you* entered from the source *you* named — not a determination by any authority.
- **It computes nothing about generation, tariff or subsidy.** It tracks an application through an
  office.
- **It cannot see anything you did not record.** An application you did not add cannot appear, a
  stage you did not record cannot be judged, and a date typed wrongly stays wrong.
- **It is not legal advice and not a filing service.** Confirm every stage, timeline, fee, form and
  document with your own licensee's current published procedure before acting on anything here.

## How it is built

```
main.go                    flags, loopback listener, embedded interface
server.go                  stdlib net/http JSON API; the only write path into a history is POST /api/event
store.go                   one local JSON file, atomic owner-only writes
internal/netmeter/
  date.go                  calendar dates and recording stamps, no clocks and no zones
  profile.go               the DISCOM profile: stages, parties, timelines, fees, and what "confirmed" means
  register.go              applications and the append-only history, with the timeline validation
  clock.go                 the SLA clock, the verdicts and the board
  status.go                the self-contained customer snapshot and the prepared message
web/                       the local interface (embedded in the binary)
docs/                      the explainer published at GitHub Pages
```

Tests cover the clock case by case — a stage pending on the applicant, a hand-over mid-stage, a
stage with no SLA configured, a stage completed the same day, an application that skipped a stage —
plus the append-only guarantees, the refusals, the money and date arithmetic, and the snapshot's
self-containment.

## Licence

MIT. See [LICENSE](LICENSE).
