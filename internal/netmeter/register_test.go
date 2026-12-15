package netmeter

import (
	"strings"
	"testing"
	"time"
)

// TestHistoryIsAppendOnly: a correction is a new entry that names the one it
// supersedes. Both stay in the history, and the derived numbers follow the
// correction.
func TestHistoryIsAppendOnly(t *testing.T) {
	r, id := build(t, testProfile(), []entry{
		{kind: KindStageStarted, stage: "feasibility", on: day(2026, time.January, 5)},
	})

	// The start date was read off the wrong acknowledgement: it was the 15th.
	app, _ := r.Application(id)
	original := app.History[0]
	correction, err := r.Append(id, Event{Kind: KindStageStarted, Stage: "feasibility",
		OccurredOn: day(2026, time.January, 15), Supersedes: original.Seq,
		Note: "acknowledgement re-read: the date stamped on it is the 15th"})
	if err != nil {
		t.Fatalf("correcting: %v", err)
	}

	app, _ = r.Application(id)
	if len(app.History) != 2 {
		t.Fatalf("history has %d entries, want the original and the correction", len(app.History))
	}
	if app.History[0].OccurredOn != day(2026, time.January, 5) {
		t.Error("the original entry was changed; it must be left exactly as it was")
	}
	if !app.Superseded()[original.Seq] {
		t.Error("the original is not marked as superseded")
	}
	if !correction.Correction() || correction.Supersedes != original.Seq {
		t.Errorf("the correction does not reference what it replaces: %+v", correction)
	}

	effective := app.Effective()
	if len(effective) != 1 || effective[0].OccurredOn != day(2026, time.January, 15) {
		t.Fatalf("the replay did not follow the correction: %+v", effective)
	}
	stage := stageOf(t, statusOf(t, r, id, day(2026, time.January, 25)), "feasibility")
	if stage.Started != day(2026, time.January, 15) || stage.DiscomDays != 10 {
		t.Errorf("after the correction the stage reads started %s with %d DISCOM days, want 2026-01-15 and 10",
			stage.Started, stage.DiscomDays)
	}
}

// TestCorrectionReplaysWhereTheOriginalSat: a correction is appended, so it
// carries the highest sequence number, but it belongs where the entry it
// replaces sat. Correcting the first entry after three more have been made
// must not reorder the stage behind the hold that followed it.
func TestCorrectionReplaysWhereTheOriginalSat(t *testing.T) {
	r, id := build(t, testProfile(), []entry{
		{kind: KindStageStarted, stage: "feasibility", on: day(2026, time.January, 5)},
		{kind: KindHeldForApplicant, stage: "feasibility", on: day(2026, time.January, 10), document: "Load sanction letter"},
		{kind: KindReturnedToDiscom, stage: "feasibility", on: day(2026, time.January, 20)},
	})

	// Entry 1's date was read off the wrong acknowledgement.
	if _, err := r.Append(id, Event{Kind: KindStageStarted, Stage: "feasibility",
		OccurredOn: day(2026, time.January, 7), Supersedes: 1, Note: "acknowledgement re-read"}); err != nil {
		t.Fatalf("correcting the first entry: %v", err)
	}

	app, _ := r.Application(id)
	effective := app.Effective()
	if len(effective) != 3 {
		t.Fatalf("the replay has %d entries, want three", len(effective))
	}
	if effective[0].Kind != KindStageStarted || effective[0].OccurredOn != day(2026, time.January, 7) {
		t.Fatalf("the correction did not take the first entry's place: %+v", effective[0])
	}
	if effective[1].Kind != KindHeldForApplicant || effective[2].Kind != KindReturnedToDiscom {
		t.Fatalf("the rest of the history was reordered: %+v", effective)
	}

	stage := stageOf(t, statusOf(t, r, id, day(2026, time.January, 25)), "feasibility")
	if stage.DiscomDays != 8 || stage.ApplicantDays != 10 {
		t.Errorf("after the correction the split is %d/%d, want 8 DISCOM days (7th–10th plus 20th–25th) and 10 applicant days",
			stage.DiscomDays, stage.ApplicantDays)
	}
}

// TestVoidedEntryStopsCountingButStaysVisible.
func TestVoidedEntryStopsCountingButStaysVisible(t *testing.T) {
	r, id := build(t, testProfile(), []entry{
		{kind: KindStageStarted, stage: "feasibility", on: day(2026, time.January, 5)},
		{kind: KindHeldForApplicant, stage: "feasibility", on: day(2026, time.January, 8), document: "Site photograph"},
	})
	app, _ := r.Application(id)
	hold := app.History[1]

	if _, err := r.Append(id, Event{Kind: KindVoid, Supersedes: hold.Seq,
		Note: "recorded against the wrong job"}); err != nil {
		t.Fatalf("voiding: %v", err)
	}

	app, _ = r.Application(id)
	if len(app.History) != 3 {
		t.Fatalf("history has %d entries, want the void kept alongside the original", len(app.History))
	}
	if len(app.Effective()) != 1 {
		t.Fatalf("the voided hold still counts: %+v", app.Effective())
	}
	stage := stageOf(t, statusOf(t, r, id, day(2026, time.January, 15)), "feasibility")
	if stage.ApplicantDays != 0 || stage.DiscomDays != 10 {
		t.Errorf("after the void the split is %d/%d, want 10 DISCOM days and 0 applicant days",
			stage.DiscomDays, stage.ApplicantDays)
	}
	if stage.Holder != PartyDiscom {
		t.Errorf("holder is %q after voiding the hold, want the DISCOM", stage.Holder)
	}
}

// TestCorrectionRules: only an existing, uncorrected entry can be corrected,
// and a void has to name what it voids.
func TestCorrectionRules(t *testing.T) {
	r, id := build(t, testProfile(), []entry{
		{kind: KindStageStarted, stage: "feasibility", on: day(2026, time.January, 5)},
	})

	if _, err := r.Append(id, Event{Kind: KindVoid, Note: "void nothing"}); err == nil {
		t.Error("a void with nothing to supersede was accepted")
	}
	if _, err := r.Append(id, Event{Kind: KindStageStarted, Stage: "feasibility",
		OccurredOn: day(2026, time.January, 6), Supersedes: 99}); err == nil {
		t.Error("a correction of an entry that does not exist was accepted")
	}
	if _, err := r.Append(id, Event{Kind: KindStageStarted, Stage: "feasibility",
		OccurredOn: day(2026, time.January, 6), Supersedes: 1}); err != nil {
		t.Fatalf("a valid correction was refused: %v", err)
	}
	if _, err := r.Append(id, Event{Kind: KindStageStarted, Stage: "feasibility",
		OccurredOn: day(2026, time.January, 7), Supersedes: 1}); err == nil {
		t.Error("correcting an already-corrected entry was accepted; the chain has to run through the correction")
	}
}

// TestNoBackDating: the recording time is the tool's, never the operator's,
// and nothing may be asserted to have happened in the future.
func TestNoBackDating(t *testing.T) {
	r, id := build(t, testProfile(), nil)

	before := Now()
	event, err := r.Append(id, Event{Kind: KindStageStarted, Stage: "feasibility",
		OccurredOn: day(2026, time.January, 5),
		RecordedAt: Stamp{time.Date(2001, time.January, 1, 0, 0, 0, 0, time.UTC)}})
	if err != nil {
		t.Fatalf("appending: %v", err)
	}
	if event.RecordedAt.Year() == 2001 {
		t.Error("the operator's own recording time was kept; the tool must set it")
	}
	if event.RecordedAt.Before(before.Time.Add(-2 * time.Second)) {
		t.Errorf("recording time %s predates the append", event.RecordedAt)
	}
	if event.OccurredOn != day(2026, time.January, 5) {
		t.Error("the asserted date was not kept separately from the recording time")
	}

	future := Today().AddDays(1)
	if _, err := r.Append(id, Event{Kind: KindStageCompleted, Stage: "feasibility", OccurredOn: future}); err == nil {
		t.Error("an entry dated in the future was accepted")
	}
}

// TestTimelineRefusesTheImpossible: every shape that would produce a confident
// wrong day count is refused at the point of entry.
func TestTimelineRefusesTheImpossible(t *testing.T) {
	base := []entry{{kind: KindStageStarted, stage: "feasibility", on: day(2026, time.January, 5)}}

	cases := []struct {
		name  string
		setup []entry
		bad   Event
		want  string
	}{
		{
			name: "completing a stage that never started",
			bad:  Event{Kind: KindStageCompleted, Stage: "agreement", OccurredOn: day(2026, time.January, 6)},
			want: "no start date",
		},
		{
			name:  "starting the same stage twice",
			setup: base,
			bad:   Event{Kind: KindStageStarted, Stage: "feasibility", OccurredOn: day(2026, time.January, 9)},
			want:  "already has a start date",
		},
		{
			name:  "handing back what was never asked for",
			setup: base,
			bad:   Event{Kind: KindReturnedToDiscom, Stage: "feasibility", OccurredOn: day(2026, time.January, 9)},
			want:  "nothing to hand back",
		},
		{
			name: "holding twice over",
			setup: append(append([]entry{}, base...),
				entry{kind: KindHeldForApplicant, stage: "feasibility", on: day(2026, time.January, 7), document: "x"}),
			bad:  Event{Kind: KindHeldForApplicant, Stage: "feasibility", OccurredOn: day(2026, time.January, 9), Document: "y"},
			want: "already waiting on the applicant",
		},
		{
			name:  "an entry dated before the stage started",
			setup: base,
			bad:   Event{Kind: KindStageCompleted, Stage: "feasibility", OccurredOn: day(2026, time.January, 1)},
			want:  "is before",
		},
		{
			name: "anything after the stage is complete",
			setup: append(append([]entry{}, base...),
				entry{kind: KindStageCompleted, stage: "feasibility", on: day(2026, time.January, 9)}),
			bad:  Event{Kind: KindHeldForApplicant, Stage: "feasibility", OccurredOn: day(2026, time.January, 10), Document: "x"},
			want: "already completed",
		},
		{
			name:  "a stage the profile does not have",
			setup: base,
			bad:   Event{Kind: KindStageStarted, Stage: "invented-stage", OccurredOn: day(2026, time.January, 9)},
			want:  "is not a stage in the Test Licensee profile",
		},
		{
			name:  "a clock entry with no date",
			setup: base,
			bad:   Event{Kind: KindStageCompleted, Stage: "feasibility"},
			want:  "needs the date it happened",
		},
		{
			name:  "a document tick with no document",
			setup: base,
			bad:   Event{Kind: KindDocumentReady, Stage: "feasibility", OccurredOn: day(2026, time.January, 9)},
			want:  "which document",
		},
		{
			name:  "an empty note",
			setup: base,
			bad:   Event{Kind: KindNote, OccurredOn: day(2026, time.January, 9)},
			want:  "needs some text",
		},
		{
			name:  "a kind the tool does not record",
			setup: base,
			bad:   Event{Kind: "approved-by-magic", Stage: "feasibility", OccurredOn: day(2026, time.January, 9)},
			want:  "not something this tool records",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, id := build(t, testProfile(), tc.setup)
			app, _ := r.Application(id)
			before := len(app.History)

			_, err := r.Append(id, tc.bad)
			if err == nil {
				t.Fatalf("the entry was accepted; want a refusal mentioning %q", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("refusal was %q, want it to mention %q", err, tc.want)
			}
			app, _ = r.Application(id)
			if len(app.History) != before {
				t.Error("a refused entry still changed the history")
			}
		})
	}
}

// TestApplicationNeedsAProfile: there is no application without a profile,
// because without one there is no process to be partway through.
func TestApplicationNeedsAProfile(t *testing.T) {
	r := New()
	if _, err := r.AddApplication(Application{Reference: "JOB-1", Profile: "Nobody's DISCOM"}); err == nil {
		t.Error("an application against a profile that does not exist was accepted")
	}
	if _, err := r.PutProfile(testProfile()); err != nil {
		t.Fatal(err)
	}
	if _, err := r.AddApplication(Application{Profile: "Test Licensee"}); err == nil {
		t.Error("an application with no reference of its own was accepted")
	}
	if _, err := r.AddApplication(Application{Reference: "JOB-1", Profile: "Test Licensee"}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.AddApplication(Application{Reference: "job-1", Profile: "Test Licensee"}); err == nil {
		t.Error("a duplicate reference was accepted")
	}
	if _, err := r.AddApplication(Application{Reference: "JOB-2", Profile: "Test Licensee",
		Customer: Customer{CapacityWp: -1}}); err == nil {
		t.Error("a negative plant rating was accepted")
	}
}

// TestProfileEditCannotOrphanHistory: adding stages is fine; removing or
// renaming one the history refers to would be a delete path in disguise.
func TestProfileEditCannotOrphanHistory(t *testing.T) {
	r, id := build(t, testProfile(), []entry{
		{kind: KindStageStarted, stage: "agreement", on: day(2026, time.January, 5)},
	})

	shrunk := testProfile()
	shrunk.Stages = shrunk.Stages[:1] // drops "agreement", which the history uses
	if _, err := r.PutProfile(shrunk); err == nil {
		t.Error("a profile edit that orphans a history entry was accepted")
	}

	grown := testProfile()
	grown.Stages = append(grown.Stages, StageSpec{Key: "subsidy", Name: "Subsidy claim", StartsWith: PartyApplicant})
	if _, err := r.PutProfile(grown); err != nil {
		t.Errorf("adding a stage was refused: %v", err)
	}
	if err := r.RemoveProfile("Test Licensee"); err == nil {
		t.Error("a profile in use was removed")
	}

	app, _ := r.Application(id)
	if len(app.History) != 1 {
		t.Error("the history changed while the profile was edited")
	}
}

// TestNormaliseRepairsALoadedFile.
func TestNormaliseRepairsALoadedFile(t *testing.T) {
	r := &Register{Applications: []Application{{ID: "a7", Reference: " JOB-7 "}}}
	r.Normalise()

	if r.NextID != 8 {
		t.Errorf("NextID = %d, want 8 so the next application cannot reuse a7", r.NextID)
	}
	if r.Applications[0].Reference != "JOB-7" {
		t.Errorf("reference = %q, want it trimmed", r.Applications[0].Reference)
	}
	if r.Applications[0].History == nil || r.Profiles == nil {
		t.Error("nil slices were not repaired")
	}
}

// TestSetCustomerLeavesHistoryAlone: contact details are correctable; the
// record of what happened is not.
func TestSetCustomerLeavesHistoryAlone(t *testing.T) {
	r, id := build(t, testProfile(), []entry{
		{kind: KindStageStarted, stage: "feasibility", on: day(2026, time.January, 5)},
	})
	app, err := r.SetCustomer(id, Customer{Name: "Corrected Name", ConsumerNumber: "TEST-0002", CapacityWp: 3300})
	if err != nil {
		t.Fatalf("correcting the contact: %v", err)
	}
	if app.Customer.Name != "Corrected Name" || app.Customer.CapacityWp != 3300 {
		t.Errorf("contact details were not corrected: %+v", app.Customer)
	}
	if len(app.History) != 1 || app.History[0].OccurredOn != day(2026, time.January, 5) {
		t.Error("correcting the contact touched the history")
	}
	if _, err := r.SetCustomer(id, Customer{CapacityWp: -5}); err == nil {
		t.Error("a negative plant rating was accepted")
	}
	if _, err := r.SetCustomer("a99", Customer{}); err == nil {
		t.Error("an application that does not exist was updated")
	}
}
