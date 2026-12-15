package netmeter

import (
	"bytes"
	"fmt"
	"html/template"
	"strings"
)

// StatusSnapshot is the customer-facing status of one application, frozen at
// the moment it was produced.
//
// It is a file, not a link. There is no server in this tool and no hosting of
// any kind, so there is nothing a customer could refresh and nothing that
// could update itself after it leaves the installer's machine. Saying "here is
// your status link" would be a lie about the architecture; the page says, in
// its own heading, that it is a snapshot taken on a stated date and that a
// newer one has to be asked for.
type StatusSnapshot struct {
	Reference      string
	CustomerName   string
	ConsumerNumber string
	CapacityWp     int64
	Profile        string
	GeneratedOn    Date
	Draft          bool
	Summary        Summary
}

// CapacityKWp renders watt-peak as kWp without floating point: 5400 Wp is
// "5.4 kWp", and the arithmetic is integer division on whole watts.
func CapacityKWp(wp int64) string {
	if wp <= 0 {
		return ""
	}
	whole, fraction := wp/1000, wp%1000
	text := fmt.Sprintf("%d.%03d", whole, fraction)
	text = strings.TrimRight(text, "0")
	return strings.TrimSuffix(text, ".") + " kWp"
}

var statusTemplate = template.Must(template.New("status").Funcs(template.FuncMap{
	"kwp": CapacityKWp,
}).Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex, nofollow">
<title>Net-metering application status snapshot</title>
<style>
:root{color-scheme:light dark}
body{margin:0;background:#f7f6f3;color:#17161a;font:16px/1.55 -apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,Helvetica,Arial,sans-serif}
.wrap{max-width:760px;margin:0 auto;padding:24px 16px 56px}
h1{font-size:1.5rem;line-height:1.2;margin:0 0 6px}
h2{font-size:1.05rem;margin:28px 0 8px}
.meta{color:#6c6a76;font-size:.88rem;margin:0 0 18px}
.banner{border:1px solid #d3d1c7;border-left:4px solid #b45309;background:#f0efea;border-radius:8px;padding:12px 14px;font-size:.9rem;margin:16px 0}
.draft{border-left-color:#b91c1c}
table{width:100%;border-collapse:collapse;font-size:.9rem}
th,td{text-align:left;padding:8px 6px;border-bottom:1px solid #e2e0d8;vertical-align:top}
td.num{text-align:right;font-variant-numeric:tabular-nums}
.v{font-weight:700}
.v-breach{color:#b91c1c}
.v-nosla,.v-skip{color:#b45309}
.v-ok{color:#15803d}
.because{color:#45434d;font-size:.86rem;margin:4px 0 0}
.foot{color:#6c6a76;font-size:.82rem;border-top:1px solid #e2e0d8;margin-top:28px;padding-top:14px}
@media (prefers-color-scheme:dark){
 body{background:#121116;color:#f3f1ef}
 .banner{background:#222027;border-color:#39363f}
 th,td{border-color:#2c2a33}
 .meta,.foot{color:#918e9c}
 .because{color:#c3c0cb}
 .v-breach{color:#f28b82}.v-nosla,.v-skip{color:#f0a35a}.v-ok{color:#57c98a}
}
</style>
</head>
<body>
<div class="wrap">

<h1>Net-metering application &mdash; status snapshot</h1>
<p class="meta">Prepared on {{.GeneratedOn}} &middot; application reference {{.Reference}}{{if .Profile}} &middot; {{.Profile}}{{end}}</p>

<div class="banner">
  <strong>This is a snapshot, not a live page.</strong> It was produced on {{.GeneratedOn}} from the
  installer's own records and it will never change. It is a file on your device: there is nothing here
  to refresh, nothing is being fetched from anywhere, and no part of it is hosted. For a newer position,
  ask the installer for a newer snapshot.
</div>

{{if .Draft}}
<div class="banner draft">
  <strong>DRAFT &mdash; the timelines below are unconfirmed.</strong> At least one timeline or fee used
  here has not been confirmed against the distribution licensee's current published procedure or the
  regulation behind it. Treat every &ldquo;within&rdquo; and &ldquo;breached&rdquo; finding as
  provisional until the installer has confirmed the figures.
</div>
{{end}}

<h2>The connection</h2>
<table>
  <tr><th>Applicant</th><td>{{if .CustomerName}}{{.CustomerName}}{{else}}&mdash;{{end}}</td></tr>
  <tr><th>Consumer number</th><td>{{if .ConsumerNumber}}{{.ConsumerNumber}}{{else}}&mdash;{{end}}</td></tr>
  <tr><th>Plant</th><td>{{if .CapacityWp}}{{kwp .CapacityWp}}{{else}}&mdash;{{end}}</td></tr>
  <tr><th>Distribution licensee</th><td>{{if .Profile}}{{.Profile}}{{else}}&mdash;{{end}}</td></tr>
</table>

<h2>Where it has got to</h2>
{{with .Summary}}
<p class="meta">
{{if .Completed}}Every stage on record is complete.{{else if .CurrentName}}Current stage: <strong>{{.CurrentName}}</strong>, with {{.Holder.Label}}.{{else}}No stage has been started yet.{{end}}
Days counted so far: {{.DiscomDays}} with the licensee, {{.ApplicantDays}} with the applicant or installer.
</p>

{{range .Warnings}}<div class="banner draft">{{.}}</div>{{end}}

<table>
<thead><tr><th>Stage</th><th>Started</th><th>Completed</th><th class="num">Days counted</th><th>Finding</th></tr></thead>
<tbody>
{{range .Stages}}
<tr>
  <td>{{.Name}}</td>
  <td>{{if .Started}}{{.Started}}{{else}}&mdash;{{end}}</td>
  <td>{{if .Completed}}{{.Completed}}{{else}}&mdash;{{end}}</td>
  <td class="num">{{if or (eq .State "not reached") (eq .State "skipped")}}&mdash;{{else}}{{.AgainstDays}}{{end}}</td>
  <td><span class="v {{if .Verdict.Breach}}v-breach{{else if eq .Verdict "no SLA set"}}v-nosla{{else if eq .Verdict "no record for this stage"}}v-skip{{else if eq .State "completed"}}v-ok{{end}}">{{.Verdict}}</span></td>
</tr>
<tr><td colspan="5"><p class="because">{{.Because}}</p></td></tr>
{{end}}
</tbody>
</table>

{{if .OpenRequests}}
<h2>Waiting on the applicant or the installer</h2>
<ul>{{range .OpenRequests}}<li>{{.}}</li>{{end}}</ul>
{{end}}

{{if .Unverified}}
<h2>Figures used here that are not yet confirmed</h2>
<table>
<thead><tr><th>Stage</th><th>Figure</th><th>Value</th><th>Source given</th></tr></thead>
<tbody>{{range .Unverified}}<tr><td>{{.StageName}}</td><td>{{.Field}}</td><td>{{.Value}}</td><td>{{if .Source}}{{.Source}}{{else}}<em>none given</em>{{end}}</td></tr>{{end}}</tbody>
</table>
{{end}}
{{end}}

<p class="foot">
Day counts are elapsed calendar days, split by whose court the application was in. Time during which
the licensee was waiting for a document from the applicant or the installer
is not counted against the licensee's own timeline; it is counted and shown separately.
Every timeline above was typed in by the installer from the licensee's own published procedure
&mdash; this tool ships with no timelines of its own and asserts none.
Prepared with the Open MSME DISCOM Net-Metering Tracker, which runs entirely on the installer's machine.
</p>

</div>
</body>
</html>
`))

// StatusPage renders the self-contained snapshot. The result references
// nothing outside itself: no stylesheet, no script, no image, no font.
func StatusPage(summary Summary, generatedOn Date) ([]byte, error) {
	if generatedOn.Zero() {
		generatedOn = Today()
	}
	snapshot := StatusSnapshot{
		Reference:      summary.Reference,
		CustomerName:   summary.Customer.Name,
		ConsumerNumber: summary.Customer.ConsumerNumber,
		CapacityWp:     summary.Customer.CapacityWp,
		Profile:        summary.Profile,
		GeneratedOn:    generatedOn,
		Draft:          summary.Draft,
		Summary:        summary,
	}
	var buffer bytes.Buffer
	if err := statusTemplate.Execute(&buffer, snapshot); err != nil {
		return nil, fmt.Errorf("could not produce the status snapshot: %w", err)
	}
	return buffer.Bytes(), nil
}

// StatusMessage is the same position in a few lines, for an installer who
// wants to paste an update into a message rather than attach a file.
//
// It is text the operator sends from their own device. This tool sends
// nothing, so nothing in it is ever marked as sent.
func StatusMessage(summary Summary, generatedOn Date) string {
	if generatedOn.Zero() {
		generatedOn = Today()
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Net-metering application %s", summary.Reference)
	if summary.Profile != "" {
		fmt.Fprintf(&b, " (%s)", summary.Profile)
	}
	fmt.Fprintf(&b, "\nPosition as on %s:\n", generatedOn)

	switch {
	case summary.Completed:
		b.WriteString("- Every stage on record is complete.\n")
	case summary.CurrentName != "":
		fmt.Fprintf(&b, "- Current stage: %s, with %s.\n", summary.CurrentName, summary.Holder.Label())
	default:
		b.WriteString("- No stage has been started yet.\n")
	}
	fmt.Fprintf(&b, "- Days counted: %d with the licensee, %d with the applicant or installer.\n",
		summary.DiscomDays, summary.ApplicantDays)
	if summary.Breaches > 0 {
		fmt.Fprintf(&b, "- %d stage(s) past the licensee's own timeline.\n", summary.Breaches)
	}
	if summary.NoSLA > 0 {
		fmt.Fprintf(&b, "- %d stage(s) have no timeline entered, so this tool makes no finding on them.\n", summary.NoSLA)
	}
	if summary.Skipped > 0 {
		fmt.Fprintf(&b, "- %d stage(s) have no record at all and cannot be reported on.\n", summary.Skipped)
	}
	for _, request := range summary.OpenRequests {
		fmt.Fprintf(&b, "- Awaited from your side: %s\n", request)
	}
	if summary.Draft {
		b.WriteString("- DRAFT: the timelines used have not been confirmed against the licensee's current published procedure.\n")
	}
	b.WriteString("This is the position as on the date above, not a live status.")
	return b.String()
}
