package netmeter

import (
	"strings"
	"testing"
	"time"
)

func days(n int) *int { return &n }

func day(y int, m time.Month, d int) Date { return NewDate(y, m, d) }

// testProfile is a profile with every shape the clock has to cope with: a
// DISCOM stage with an SLA, a stage with no SLA entered at all, and a stage
// that is the installer's own work and whose SLA is therefore measured against
// the installer. Every figure carries a source and is confirmed, so these
// cases test the clock rather than the DRAFT machinery.
func testProfile() Profile {
	return Profile{
		Name:   "Test Licensee",
		State:  "Test State",
		Source: "the test's own fixture, not a real procedure",
		Stages: []StageSpec{
			{Key: "feasibility", Name: "Feasibility study", StartsWith: PartyDiscom,
				SLADays: days(15), SLASource: "fixture", SLAConfirmed: true,
				Documents: []string{"Application form", "Sanctioned load proof"}},
			{Key: "agreement", Name: "Net-metering agreement", StartsWith: PartyDiscom,
				SLADays: days(30), SLASource: "fixture", SLAConfirmed: true},
			{Key: "install", Name: "Plant installation", StartsWith: PartyApplicant,
				SLADays: days(7), SLASource: "fixture", SLAConfirmed: true},
			{Key: "inspection", Name: "Inspection", StartsWith: PartyDiscom},
			{Key: "meter", Name: "Meter installation", StartsWith: PartyDiscom,
				SLADays: days(10), SLASource: "fixture", SLAConfirmed: true},
		},
	}
}

type entry struct {
	kind     EventKind
	stage    string
	on       Date
	document string
	note     string
}

func build(t *testing.T, profile Profile, entries []entry) (*Register, string) {
	t.Helper()
	r := New()
	if _, err := r.PutProfile(profile); err != nil {
		t.Fatalf("profile: %v", err)
	}
	app, err := r.AddApplication(Application{Reference: "JOB-1", Profile: profile.Name,
		Customer: Customer{Name: "Test Applicant", ConsumerNumber: "TEST-0001", CapacityWp: 5400}})
	if err != nil {
		t.Fatalf("application: %v", err)
	}
	for i, e := range entries {
		if _, err := r.Append(app.ID, Event{Kind: e.kind, Stage: e.stage, OccurredOn: e.on,
			Document: e.document, Note: e.note}); err != nil {
			t.Fatalf("entry %d (%s %s): %v", i, e.kind, e.stage, err)
		}
	}
	return r, app.ID
}

func statusOf(t *testing.T, r *Register, id string, asOf Date) Summary {
	t.Helper()
	app, ok := r.Application(id)
	if !ok {
		t.Fatalf("application %s vanished", id)
	}
	profile, ok := r.Profile(app.Profile)
	if !ok {
		t.Fatalf("profile %s vanished", app.Profile)
	}
	return Status(app, profile, asOf)
}

func stageOf(t *testing.T, summary Summary, key string) StageStatus {
	t.Helper()
	for _, stage := range summary.Stages {
		if stage.Key == key {
			return stage
		}
	}
	t.Fatalf("no stage %q in the summary", key)
	return StageStatus{}
}

// TestClock is the table of the situations the SLA clock exists to get right.
func TestClock(t *testing.T) {
	cases := []struct {
		name    string
		entries []entry
		asOf    Date
		stage   string

		wantState     StageState
		wantVerdict   Verdict
		wantDiscom    int
		wantApplicant int
		wantAgainst   int
		wantHolder    Party
		wantIn        []string // phrases the explanation must contain
		wantNotIn     []string // phrases it must never contain
	}{
		{
			// The case the whole tool is for: the DISCOM asked for a document
			// on day 5 and has been waiting for it ever since. Thirty days
			// have passed and the SLA is fifteen, but only five of those days
			// are the DISCOM's. This must not be a breach.
			name: "stage pending on the applicant is not a DISCOM breach",
			entries: []entry{
				{kind: KindStageStarted, stage: "feasibility", on: day(2026, time.January, 5)},
				{kind: KindHeldForApplicant, stage: "feasibility", on: day(2026, time.January, 10),
					document: "Structural stability certificate"},
			},
			asOf:          day(2026, time.February, 4),
			stage:         "feasibility",
			wantState:     StateInProgress,
			wantVerdict:   VerdictRunning,
			wantDiscom:    5,
			wantApplicant: 25,
			wantAgainst:   5,
			wantHolder:    PartyApplicant,
			wantIn: []string{"5 days ran against the DISCOM", "SLA of 15 days from the Test Licensee profile",
				"clock is paused", "Structural stability certificate", "25 days are not counted"},
			wantNotIn: []string{string(VerdictBreached)},
		},
		{
			// Handed over and handed back mid-stage: the applicant's 20 days
			// come out of the middle and the DISCOM's 16 straddle them. 16 is
			// one day past the 15-day SLA, and that one day is a real breach.
			name: "handover mid-stage splits the clock and the DISCOM's own days still breach",
			entries: []entry{
				{kind: KindStageStarted, stage: "feasibility", on: day(2026, time.January, 5)},
				{kind: KindHeldForApplicant, stage: "feasibility", on: day(2026, time.January, 15),
					document: "Load sanction letter"},
				{kind: KindReturnedToDiscom, stage: "feasibility", on: day(2026, time.February, 4)},
				{kind: KindStageCompleted, stage: "feasibility", on: day(2026, time.February, 10)},
			},
			asOf:          day(2026, time.February, 20),
			stage:         "feasibility",
			wantState:     StateCompleted,
			wantVerdict:   VerdictBreached,
			wantDiscom:    16,
			wantApplicant: 20,
			wantAgainst:   16,
			wantIn: []string{"16 days ran against the DISCOM", "1 day over",
				"20 days are not counted", "the application was with you (the applicant or installer)"},
			wantNotIn: []string{"36 days ran"},
		},
		{
			// No SLA entered. Forty days have run and the tool must say it
			// cannot judge them, not that they were fine.
			name: "stage with no SLA entered reads as no SLA set, never as on time",
			entries: []entry{
				{kind: KindStageStarted, stage: "inspection", on: day(2026, time.January, 5)},
			},
			asOf:        day(2026, time.February, 14),
			stage:       "inspection",
			wantState:   StateInProgress,
			wantVerdict: VerdictNoSLA,
			wantDiscom:  40,
			wantAgainst: 40,
			wantHolder:  PartyDiscom,
			wantIn: []string{"no SLA entered for this stage", "cannot say whether it is on time or late",
				"not reported as on time"},
			wantNotIn: []string{"within", "inside the SLA", "days to spare", "days left"},
		},
		{
			// Same-day completion is nought elapsed days, not one. An SLA of
			// fifteen days is met with fifteen days to spare.
			name: "stage completed the same day counts nought days",
			entries: []entry{
				{kind: KindStageStarted, stage: "feasibility", on: day(2026, time.March, 2)},
				{kind: KindStageCompleted, stage: "feasibility", on: day(2026, time.March, 2)},
			},
			asOf:        day(2026, time.March, 9),
			stage:       "feasibility",
			wantState:   StateCompleted,
			wantVerdict: VerdictWithin,
			wantDiscom:  0,
			wantAgainst: 0,
			wantIn:      []string{"0 days ran against the DISCOM", "15 days to spare"},
			wantNotIn:   []string{"1 day ran"},
		},
		{
			// The agreement stage was never recorded but the meter stage has
			// started. The gap is reported as a gap.
			name: "skipped stage is reported, not passed over",
			entries: []entry{
				{kind: KindStageStarted, stage: "feasibility", on: day(2026, time.January, 5)},
				{kind: KindStageCompleted, stage: "feasibility", on: day(2026, time.January, 12)},
				{kind: KindStageStarted, stage: "meter", on: day(2026, time.February, 1)},
			},
			asOf:        day(2026, time.February, 5),
			stage:       "agreement",
			wantState:   StateSkipped,
			wantVerdict: VerdictSkipped,
			wantIn: []string{"no start date and no completion date have been recorded",
				"makes no finding either way"},
			wantNotIn: []string{"within", "breached"},
		},
		{
			// A stage the application genuinely has not got to is different
			// from one it passed without a record, and says so.
			name: "stage not reached says so",
			entries: []entry{
				{kind: KindStageStarted, stage: "feasibility", on: day(2026, time.January, 5)},
			},
			asOf:        day(2026, time.January, 9),
			stage:       "meter",
			wantState:   StateNotReached,
			wantVerdict: VerdictNotReached,
			wantIn:      []string{"has not reached this stage", "SLA of 10 days"},
			wantNotIn:   []string{"within", "breached"},
		},
		{
			// The installer's own stage: the SLA is measured against the
			// installer, and the DISCOM's days inside it are the ones not
			// counted.
			name: "installer's own stage measures the installer",
			entries: []entry{
				{kind: KindStageStarted, stage: "install", on: day(2026, time.January, 5)},
				{kind: KindStageCompleted, stage: "install", on: day(2026, time.January, 17)},
			},
			asOf:          day(2026, time.January, 20),
			stage:         "install",
			wantState:     StateCompleted,
			wantVerdict:   VerdictBreached,
			wantApplicant: 12,
			wantAgainst:   12,
			wantIn:        []string{"12 days ran against you (the applicant or installer)", "5 days over"},
		},
		{
			// Asking about a day inside the stage rather than today.
			name: "as-of date inside the stage counts only to that day",
			entries: []entry{
				{kind: KindStageStarted, stage: "feasibility", on: day(2026, time.January, 5)},
			},
			asOf:        day(2026, time.January, 11),
			stage:       "feasibility",
			wantState:   StateInProgress,
			wantVerdict: VerdictRunning,
			wantDiscom:  6,
			wantAgainst: 6,
			wantHolder:  PartyDiscom,
			wantIn:      []string{"9 days left"},
		},
		{
			// Handed back and completed on the same day as the handover: no
			// applicant days at all.
			name: "handover and return on the same day costs nobody a day",
			entries: []entry{
				{kind: KindStageStarted, stage: "feasibility", on: day(2026, time.January, 5)},
				{kind: KindHeldForApplicant, stage: "feasibility", on: day(2026, time.January, 9), document: "Site photograph"},
				{kind: KindReturnedToDiscom, stage: "feasibility", on: day(2026, time.January, 9)},
				{kind: KindStageCompleted, stage: "feasibility", on: day(2026, time.January, 12)},
			},
			asOf:          day(2026, time.January, 20),
			stage:         "feasibility",
			wantState:     StateCompleted,
			wantVerdict:   VerdictWithin,
			wantDiscom:    7,
			wantApplicant: 0,
			wantAgainst:   7,
			wantIn:        []string{"7 days ran against the DISCOM"},
			wantNotIn:     []string{"not counted"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, id := build(t, testProfile(), tc.entries)
			summary := statusOf(t, r, id, tc.asOf)
			stage := stageOf(t, summary, tc.stage)

			if stage.State != tc.wantState {
				t.Errorf("state = %q, want %q", stage.State, tc.wantState)
			}
			if stage.Verdict != tc.wantVerdict {
				t.Errorf("verdict = %q, want %q", stage.Verdict, tc.wantVerdict)
			}
			if stage.DiscomDays != tc.wantDiscom {
				t.Errorf("DISCOM days = %d, want %d", stage.DiscomDays, tc.wantDiscom)
			}
			if stage.ApplicantDays != tc.wantApplicant {
				t.Errorf("applicant days = %d, want %d", stage.ApplicantDays, tc.wantApplicant)
			}
			if stage.AgainstDays != tc.wantAgainst {
				t.Errorf("days against the responsible party = %d, want %d", stage.AgainstDays, tc.wantAgainst)
			}
			if stage.Holder != tc.wantHolder {
				t.Errorf("holder = %q, want %q", stage.Holder, tc.wantHolder)
			}
			if stage.State == StateInProgress || stage.State == StateCompleted {
				if stage.ElapsedDays != stage.DiscomDays+stage.ApplicantDays {
					t.Errorf("elapsed %d does not equal %d + %d", stage.ElapsedDays, stage.DiscomDays, stage.ApplicantDays)
				}
			}
			for _, phrase := range tc.wantIn {
				if !strings.Contains(stage.Because, phrase) {
					t.Errorf("explanation is missing %q\ngot: %s", phrase, stage.Because)
				}
			}
			for _, phrase := range tc.wantNotIn {
				if strings.Contains(strings.ToLower(stage.Because), strings.ToLower(phrase)) {
					t.Errorf("explanation must not contain %q\ngot: %s", phrase, stage.Because)
				}
			}
			// Every verdict names the stage, the profile and the party.
			if !strings.Contains(stage.Because, stage.Name) {
				t.Errorf("explanation does not name the stage: %s", stage.Because)
			}
			if !strings.Contains(stage.Because, "Test Licensee") {
				t.Errorf("explanation does not name the profile the SLA came from: %s", stage.Because)
			}
			if stage.Profile != "Test Licensee" {
				t.Errorf("profile = %q, want the profile the SLA came from", stage.Profile)
			}
		})
	}
}

// TestNoSLAIsNeverOnTime is the single most important guarantee in the tool:
// an unset SLA must never produce a reassuring verdict, whatever the day count
// and whatever the stage state.
func TestNoSLAIsNeverOnTime(t *testing.T) {
	entries := []entry{
		{kind: KindStageStarted, stage: "inspection", on: day(2026, time.January, 5)},
		{kind: KindStageCompleted, stage: "inspection", on: day(2026, time.January, 6)},
	}
	r, id := build(t, testProfile(), entries)
	stage := stageOf(t, statusOf(t, r, id, day(2026, time.January, 20)), "inspection")

	if stage.Verdict != VerdictNoSLA {
		t.Fatalf("a completed stage with no SLA gave verdict %q, want %q", stage.Verdict, VerdictNoSLA)
	}
	if stage.SLASet {
		t.Error("SLASet is true for a stage with no SLA")
	}
	if !strings.Contains(stage.Because, "cannot say whether it is on time or late") {
		t.Errorf("explanation does not refuse to judge: %s", stage.Because)
	}
	if !strings.Contains(stage.Because, "not reported as on time") {
		t.Errorf("explanation does not say it is not being reported as on time: %s", stage.Because)
	}
	for _, reassuring := range []string{"within it", "days to spare", "days left"} {
		if strings.Contains(stage.Because, reassuring) {
			t.Errorf("explanation for an unset SLA reads as a pass (%q): %s", reassuring, stage.Because)
		}
	}
}

// TestUnconfirmedFiguresStampDraft: an SLA figure with no confirmed source
// makes every finding provisional, structurally, not just in the README.
func TestUnconfirmedFiguresStampDraft(t *testing.T) {
	profile := testProfile()
	profile.Stages[0].SLAConfirmed = false

	r, id := build(t, profile, []entry{
		{kind: KindStageStarted, stage: "feasibility", on: day(2026, time.January, 5)},
		{kind: KindStageCompleted, stage: "feasibility", on: day(2026, time.January, 30)},
	})
	summary := statusOf(t, r, id, day(2026, time.February, 1))

	if summary.ProfileVerified || !summary.Draft {
		t.Fatalf("an unconfirmed figure left the summary verified=%v draft=%v", summary.ProfileVerified, summary.Draft)
	}
	if len(summary.Unverified) != 1 || summary.Unverified[0].Field != "SLA days" {
		t.Fatalf("unverified figures = %+v, want the one unconfirmed SLA", summary.Unverified)
	}
	stage := stageOf(t, summary, "feasibility")
	if stage.Verdict != VerdictBreached {
		t.Fatalf("verdict = %q, want the breach to still be computed", stage.Verdict)
	}
	if !strings.Contains(stage.Because, "DRAFT") {
		t.Errorf("a breach on an unconfirmed SLA is not stamped DRAFT: %s", stage.Because)
	}

	// Confirming it clears the stamp and nothing else changes.
	profile.Stages[0].SLAConfirmed = true
	if _, err := r.PutProfile(profile); err != nil {
		t.Fatalf("confirming: %v", err)
	}
	summary = statusOf(t, r, id, day(2026, time.February, 1))
	if !summary.ProfileVerified || summary.Draft {
		t.Error("confirming every figure did not clear the draft stamp")
	}
	if stageOf(t, summary, "feasibility").Verdict != VerdictBreached {
		t.Error("confirming a figure changed the verdict")
	}
}

// TestSourcelessFigureCannotBeConfirmed: ticking the box without naming where
// the number came from is not a confirmation.
func TestSourcelessFigureCannotBeConfirmed(t *testing.T) {
	profile := testProfile()
	profile.Stages[1].SLASource = ""
	profile.Stages[1].SLAConfirmed = true
	if profile.Verified() {
		t.Error("a figure with no source counted as confirmed")
	}
	if len(profile.Unverified()) != 1 {
		t.Errorf("unverified = %d figures, want 1", len(profile.Unverified()))
	}
}

// TestBoardWorstFirst: the board puts breaches at the top and a broken
// application above everything, so nothing dangerous hides on page two.
func TestBoardWorstFirst(t *testing.T) {
	profile := testProfile()
	r := New()
	if _, err := r.PutProfile(profile); err != nil {
		t.Fatal(err)
	}
	for _, ref := range []string{"QUIET", "LATE"} {
		if _, err := r.AddApplication(Application{Reference: ref, Profile: profile.Name}); err != nil {
			t.Fatal(err)
		}
	}
	quiet, _ := r.Application("a1")
	late, _ := r.Application("a2")
	if _, err := r.Append(quiet.ID, Event{Kind: KindStageStarted, Stage: "feasibility", OccurredOn: day(2026, time.March, 1)}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Append(late.ID, Event{Kind: KindStageStarted, Stage: "feasibility", OccurredOn: day(2026, time.January, 1)}); err != nil {
		t.Fatal(err)
	}

	board := Board(r, day(2026, time.March, 5))
	if len(board) != 2 {
		t.Fatalf("board has %d rows, want 2", len(board))
	}
	if board[0].Reference != "LATE" {
		t.Errorf("board leads with %q, want the breached application first", board[0].Reference)
	}
	counts := Summarise(board)
	if counts.Breaches != 1 || counts.Applications != 2 {
		t.Errorf("counts = %+v, want 1 breach over 2 applications", counts)
	}
}

// TestMissingProfileIsLoud: an application whose profile is gone must be
// reported as unresolvable, never silently omitted from the board.
func TestMissingProfileIsLoud(t *testing.T) {
	r, _ := build(t, testProfile(), nil)
	r.Applications[0].Profile = "Deleted Licensee"

	board := Board(r, day(2026, time.March, 5))
	if len(board) != 1 {
		t.Fatalf("board has %d rows, want the broken application still listed", len(board))
	}
	if len(board[0].Warnings) == 0 {
		t.Fatal("an application with no resolvable profile produced no warning")
	}
	if !strings.Contains(board[0].Warnings[0], "No status can be computed") {
		t.Errorf("warning does not say the status is uncomputable: %s", board[0].Warnings[0])
	}
	if Summarise(board).Unresolved != 1 {
		t.Error("the unresolvable application is not counted as unresolved")
	}
}

// TestDocumentsDerivedFromHistory: the checklist is replayed, never stored.
func TestDocumentsDerivedFromHistory(t *testing.T) {
	r, id := build(t, testProfile(), []entry{
		{kind: KindStageStarted, stage: "feasibility", on: day(2026, time.January, 5)},
		{kind: KindDocumentReady, stage: "feasibility", on: day(2026, time.January, 6), document: "Application form"},
		{kind: KindDocumentReady, stage: "feasibility", on: day(2026, time.January, 7), document: "Wiring diagram"},
	})
	stage := stageOf(t, statusOf(t, r, id, day(2026, time.January, 8)), "feasibility")

	if len(stage.Documents) != 3 {
		t.Fatalf("documents = %+v, want both checklist items and the extra", stage.Documents)
	}
	if !stage.Documents[0].Ready || stage.Documents[0].ReadyOn != day(2026, time.January, 6) {
		t.Errorf("the ticked checklist item is %+v", stage.Documents[0])
	}
	if stage.Documents[1].Ready {
		t.Errorf("an untouched checklist item reads as ready: %+v", stage.Documents[1])
	}
	if !stage.Documents[2].Extra {
		t.Errorf("a document not on the checklist is not marked as extra: %+v", stage.Documents[2])
	}
}
