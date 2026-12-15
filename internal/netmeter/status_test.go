package netmeter

import (
	"regexp"
	"strings"
	"testing"
	"time"
)

func snapshotFor(t *testing.T, profile Profile, entries []entry, asOf Date) (string, Summary) {
	t.Helper()
	r, id := build(t, profile, entries)
	summary := statusOf(t, r, id, asOf)
	page, err := StatusPage(summary, asOf)
	if err != nil {
		t.Fatalf("rendering the snapshot: %v", err)
	}
	return string(page), summary
}

// TestStatusPageIsSelfContained: there is no server in this tool, so the page
// an installer sends a customer must reference nothing outside itself. A
// single src or href to anywhere would turn it into a page that fetches.
func TestStatusPageIsSelfContained(t *testing.T) {
	page, _ := snapshotFor(t, testProfile(), []entry{
		{kind: KindStageStarted, stage: "feasibility", on: day(2026, time.January, 5)},
		{kind: KindStageCompleted, stage: "feasibility", on: day(2026, time.January, 12)},
		{kind: KindStageStarted, stage: "agreement", on: day(2026, time.January, 12)},
	}, day(2026, time.February, 1))

	for _, forbidden := range []string{"src=", "href=", "http://", "https://", "fetch(", "<script", "@import", "url("} {
		if strings.Contains(strings.ToLower(page), forbidden) {
			t.Errorf("the snapshot contains %q, so it is not self-contained", forbidden)
		}
	}
}

// TestStatusPageNeverClaimsToBeLive: the catalogue entry asks for a
// "per-customer status link". Without a server there is no such thing, and
// saying otherwise would be the lie the customer notices last.
func TestStatusPageNeverClaimsToBeLive(t *testing.T) {
	page, _ := snapshotFor(t, testProfile(), []entry{
		{kind: KindStageStarted, stage: "feasibility", on: day(2026, time.January, 5)},
	}, day(2026, time.February, 1))

	for _, phrase := range []string{"snapshot, not a live page", "nothing here", "ask the installer for a newer snapshot"} {
		if !strings.Contains(page, phrase) {
			t.Errorf("the snapshot does not say %q", phrase)
		}
	}
	if !strings.Contains(page, "Prepared on 2026-02-01") {
		t.Error("the snapshot does not state the date it was produced")
	}
	for _, forbidden := range []string{"live status", "refresh this page", "updates automatically", "track your application online"} {
		if strings.Contains(strings.ToLower(page), forbidden) {
			t.Errorf("the snapshot implies it is live: %q", forbidden)
		}
	}
}

// TestStatusPageCarriesEveryVerdictWithItsBasis.
func TestStatusPageCarriesEveryVerdictWithItsBasis(t *testing.T) {
	page, summary := snapshotFor(t, testProfile(), []entry{
		{kind: KindStageStarted, stage: "feasibility", on: day(2026, time.January, 5)},
		{kind: KindHeldForApplicant, stage: "feasibility", on: day(2026, time.January, 10), document: "Wiring diagram"},
	}, day(2026, time.February, 4))

	if !strings.Contains(page, "Test Licensee") {
		t.Error("the snapshot does not name the profile the timelines came from")
	}
	for _, stage := range summary.Stages {
		if !strings.Contains(page, string(stage.Verdict)) {
			t.Errorf("verdict %q for %q is missing from the snapshot", stage.Verdict, stage.Name)
		}
	}
	if !strings.Contains(page, "5 days ran against the DISCOM") {
		t.Error("the snapshot does not show the day count the verdict rests on")
	}
	if !strings.Contains(page, "Wiring diagram") {
		t.Error("the snapshot does not tell the customer what is outstanding from their side")
	}
	if !strings.Contains(page, "none has been entered") {
		t.Error("the stage with no SLA is not reported as such on the snapshot")
	}
	if !strings.Contains(page, "is not counted against the licensee") {
		t.Error("the snapshot does not explain that the applicant's own wait is excluded")
	}
}

// TestStatusPageStampsDraft: an unconfirmed figure has to reach the customer's
// copy, not just the operator's screen.
func TestStatusPageStampsDraft(t *testing.T) {
	profile := testProfile()
	profile.Stages[0].SLAConfirmed = false

	page, summary := snapshotFor(t, profile, []entry{
		{kind: KindStageStarted, stage: "feasibility", on: day(2026, time.January, 5)},
	}, day(2026, time.February, 4))

	if !summary.Draft {
		t.Fatal("the summary is not marked draft")
	}
	if !strings.Contains(page, "DRAFT") {
		t.Error("the snapshot of an unconfirmed profile carries no DRAFT stamp")
	}
	if !strings.Contains(page, "Figures used here that are not yet confirmed") {
		t.Error("the snapshot does not list the unconfirmed figures")
	}

	// And the confirmed version does not cry wolf.
	profile.Stages[0].SLAConfirmed = true
	page, _ = snapshotFor(t, profile, []entry{
		{kind: KindStageStarted, stage: "feasibility", on: day(2026, time.January, 5)},
	}, day(2026, time.February, 4))
	if strings.Contains(page, "DRAFT") {
		t.Error("a fully confirmed profile still produces a DRAFT snapshot")
	}
}

// TestStatusPageShowsASkippedStage: the gap must reach the customer's copy too.
func TestStatusPageShowsASkippedStage(t *testing.T) {
	page, _ := snapshotFor(t, testProfile(), []entry{
		{kind: KindStageStarted, stage: "feasibility", on: day(2026, time.January, 5)},
		{kind: KindStageCompleted, stage: "feasibility", on: day(2026, time.January, 12)},
		{kind: KindStageStarted, stage: "meter", on: day(2026, time.February, 1)},
	}, day(2026, time.February, 4))

	if !strings.Contains(page, "no record for this stage") {
		t.Error("the skipped stage is not flagged on the snapshot")
	}
	if !strings.Contains(page, "has no entry in this history") {
		t.Error("the snapshot does not explain the gap")
	}
}

// TestStatusPageEscapesWhatTheOperatorTyped: a customer's name is somebody
// else's text going into a file that gets emailed on.
func TestStatusPageEscapesWhatTheOperatorTyped(t *testing.T) {
	r, id := build(t, testProfile(), nil)
	if _, err := r.SetCustomer(id, Customer{Name: `<script>alert(1)</script>`, ConsumerNumber: "A&B"}); err != nil {
		t.Fatal(err)
	}
	summary := statusOf(t, r, id, day(2026, time.February, 4))
	page, err := StatusPage(summary, day(2026, time.February, 4))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(page), "<script>alert") {
		t.Error("a typed name reached the snapshot as live markup")
	}
	if !strings.Contains(string(page), "A&amp;B") {
		t.Error("the consumer number was not escaped into the snapshot")
	}
}

// TestStatusMessageIsHonestAboutWhatItIs.
func TestStatusMessageIsHonestAboutWhatItIs(t *testing.T) {
	profile := testProfile()
	profile.Stages[0].SLAConfirmed = false
	r, id := build(t, profile, []entry{
		{kind: KindStageStarted, stage: "feasibility", on: day(2026, time.January, 5)},
		{kind: KindHeldForApplicant, stage: "feasibility", on: day(2026, time.January, 10), document: "Wiring diagram"},
	})
	message := StatusMessage(statusOf(t, r, id, day(2026, time.February, 4)), day(2026, time.February, 4))

	for _, phrase := range []string{"JOB-1", "Test Licensee", "2026-02-04", "Wiring diagram",
		"DRAFT", "not a live status"} {
		if !strings.Contains(message, phrase) {
			t.Errorf("the prepared message does not mention %q:\n%s", phrase, message)
		}
	}
	if strings.Contains(strings.ToLower(message), "sent") {
		t.Errorf("the prepared message claims something was sent:\n%s", message)
	}
	// It is a few lines, not a wall: it is going into a chat window.
	if lines := strings.Count(message, "\n"); lines > 12 {
		t.Errorf("the prepared message runs to %d lines", lines+1)
	}
}

// TestStatusMessageReportsNoSLAStages: an application sitting in a stage with
// no timeline entered must not produce a message that reads as progress.
func TestStatusMessageReportsNoSLAStages(t *testing.T) {
	r, id := build(t, testProfile(), []entry{
		{kind: KindStageStarted, stage: "inspection", on: day(2026, time.January, 5)},
	})
	message := StatusMessage(statusOf(t, r, id, day(2026, time.February, 4)), day(2026, time.February, 4))
	if !strings.Contains(message, "no timeline entered") {
		t.Errorf("the message does not say the stage has no timeline:\n%s", message)
	}
	if !regexp.MustCompile(`\d+ stage\(s\) have no timeline`).MatchString(message) {
		t.Errorf("the message does not count the stages it cannot judge:\n%s", message)
	}
}
