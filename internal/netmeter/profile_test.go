package netmeter

import (
	"strings"
	"testing"
	"time"
)

// TestBlankTemplateCarriesNoFigures is the guard on the thing that would make
// this tool actively harmful: a template with plausible timelines, fees or form
// numbers in it. Operators copy what they are given. The template has stage
// names and nothing else.
func TestBlankTemplateCarriesNoFigures(t *testing.T) {
	template := BlankTemplate()

	if template.Name != "" || template.State != "" {
		t.Error("the template names a DISCOM; it must not")
	}
	if len(template.Stages) == 0 {
		t.Fatal("the template has no stages at all")
	}
	for _, stage := range template.Stages {
		if stage.SLADays != nil {
			t.Errorf("stage %q ships with an SLA of %d days", stage.Name, *stage.SLADays)
		}
		if stage.FeePaise != nil {
			t.Errorf("stage %q ships with a fee", stage.Name)
		}
		if stage.FormRef != "" {
			t.Errorf("stage %q ships with a form reference %q", stage.Name, stage.FormRef)
		}
		if len(stage.Documents) != 0 {
			t.Errorf("stage %q ships with a document checklist", stage.Name)
		}
		if stage.Key == "" {
			t.Errorf("stage %q has no identifier", stage.Name)
		}
	}
	if len(template.Figures()) != 0 {
		t.Errorf("the template has %d figures in it; it must have none", len(template.Figures()))
	}
	// The installation stage is the installer's own work, so its clock is the
	// installer's; everything else starts with the licensee.
	installer := 0
	for _, stage := range template.Stages {
		if stage.StartsWith == PartyApplicant {
			installer++
		}
	}
	if installer != 1 {
		t.Errorf("%d stages start with the installer, want exactly the installation stage", installer)
	}
}

// TestVerifiedNeedsASourceAndATick.
func TestVerifiedNeedsASourceAndATick(t *testing.T) {
	fee := int64(25000)
	profile := Profile{Name: "L", Stages: []StageSpec{
		{Key: "a", Name: "A", SLADays: days(15), SLASource: "a circular, dated", SLAConfirmed: true},
		{Key: "b", Name: "B", FeePaise: &fee, FeeSource: "a schedule of charges", FeeConfirmed: true},
		{Key: "c", Name: "C"}, // no figures at all: nothing to verify
	}}
	if !profile.Verified() {
		t.Fatalf("a fully sourced profile is unverified: %+v", profile.Unverified())
	}
	if len(profile.Figures()) != 2 {
		t.Errorf("figures = %d, want the SLA and the fee", len(profile.Figures()))
	}

	profile.Stages[0].SLAConfirmed = false
	if profile.Verified() {
		t.Error("an unticked figure counted as verified")
	}
	profile.Stages[0].SLAConfirmed = true
	profile.Stages[1].FeeSource = "   "
	if profile.Verified() {
		t.Error("a fee with no source counted as verified")
	}
	if got := profile.Unverified()[0].Field; got != "fee" {
		t.Errorf("unverified figure is %q, want the fee", got)
	}
}

// TestZeroSLAIsAFigure: nought days is a real SLA ("same day"), and must not
// be confused with no SLA at all.
func TestZeroSLAIsAFigure(t *testing.T) {
	stage := StageSpec{Key: "a", Name: "A", SLADays: days(0)}
	if !stage.SLASet() {
		t.Fatal("an SLA of nought days reads as no SLA")
	}
	if got, ok := stage.SLA(); !ok || got != 0 {
		t.Errorf("SLA = %d, %v", got, ok)
	}
	if !strings.Contains(slaPhrase(stage), "0 days") {
		t.Errorf("an SLA of nought days describes itself as %q", slaPhrase(stage))
	}
	empty := StageSpec{Key: "b", Name: "B"}
	if empty.SLASet() || !strings.Contains(slaPhrase(empty), "none has been entered") {
		t.Errorf("an unset SLA describes itself as %q", slaPhrase(empty))
	}
}

func TestProfileValidate(t *testing.T) {
	cases := []struct {
		name    string
		profile Profile
		want    string
	}{
		{"no name", Profile{Stages: []StageSpec{{Name: "A"}}}, "needs the DISCOM's name"},
		{"no stages", Profile{Name: "L"}, "at least one stage"},
		{"a nameless stage", Profile{Name: "L", Stages: []StageSpec{{Name: " "}}}, "every stage needs a name"},
		{"two stages that slug the same", Profile{Name: "L", Stages: []StageSpec{{Name: "Meter install"}, {Name: "meter  install"}}}, "share the identifier"},
		{"a negative SLA", Profile{Name: "L", Stages: []StageSpec{{Name: "A", SLADays: days(-1)}}}, "cannot be -1 days"},
		{"an unknown party", Profile{Name: "L", Stages: []StageSpec{{Name: "A", StartsWith: "the regulator"}}}, "is not a party"},
		{"a name with no letters", Profile{Name: "L", Stages: []StageSpec{{Name: "···"}}}, "produced no identifier"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			profile := tc.profile
			err := profile.Validate()
			if err == nil {
				t.Fatalf("accepted; want a refusal mentioning %q", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("refusal was %q, want it to mention %q", err, tc.want)
			}
		})
	}

	ok := Profile{Name: " BESCOM ", Stages: []StageSpec{{Name: " Feasibility study ", Documents: []string{" Form ", "  "}}}}
	if err := ok.Validate(); err != nil {
		t.Fatalf("a good profile was refused: %v", err)
	}
	if ok.Name != "BESCOM" || ok.Stages[0].Key != "feasibility-study" {
		t.Errorf("normalising gave %q / %q", ok.Name, ok.Stages[0].Key)
	}
	if len(ok.Stages[0].Documents) != 1 || ok.Stages[0].Documents[0] != "Form" {
		t.Errorf("document list normalised to %+v", ok.Stages[0].Documents)
	}
	if ok.Stages[0].StartsWith != PartyDiscom {
		t.Errorf("a stage with no party defaulted to %q", ok.Stages[0].StartsWith)
	}
}

// TestMoneyIsWholePaise: fees are whole paise and are rendered, never computed,
// as a decimal. No float goes anywhere near them.
func TestMoneyIsWholePaise(t *testing.T) {
	if Rupees(125075) != "₹1250.75" {
		t.Errorf("Rupees(125075) = %q", Rupees(125075))
	}
	if Rupees(5) != "₹0.05" || Rupees(-105) != "-₹1.05" {
		t.Errorf("Rupees rounds badly: %q %q", Rupees(5), Rupees(-105))
	}
}

// TestTotalFeeSaysWhenItIsPartial: a part sum must never be presented as the
// whole cost of an application.
func TestTotalFeeSaysWhenItIsPartial(t *testing.T) {
	a, b := int64(25000), int64(100000)
	profile := Profile{Name: "L", Stages: []StageSpec{
		{Key: "a", Name: "A", FeePaise: &a}, {Key: "b", Name: "B", FeePaise: &b},
	}}
	if total, complete := profile.TotalFeePaise(); total != 125000 || !complete {
		t.Errorf("total = %d, complete = %v", total, complete)
	}
	profile.Stages = append(profile.Stages, StageSpec{Key: "c", Name: "C"})
	if total, complete := profile.TotalFeePaise(); total != 125000 || complete {
		t.Errorf("with a stage that has no fee entered: total = %d, complete = %v", total, complete)
	}
}

func TestCapacityKWp(t *testing.T) {
	cases := map[int64]string{5400: "5.4 kWp", 3000: "3 kWp", 10500: "10.5 kWp", 1234: "1.234 kWp", 0: "", 999: "0.999 kWp"}
	for wp, want := range cases {
		if got := CapacityKWp(wp); got != want {
			t.Errorf("CapacityKWp(%d) = %q, want %q", wp, got, want)
		}
	}
}

func TestPartyLabels(t *testing.T) {
	if _, err := ParseParty("DISCOM"); err != nil {
		t.Errorf("ParseParty(\"DISCOM\"): %v", err)
	}
	if got, _ := ParseParty(""); got != PartyDiscom {
		t.Errorf("an empty party defaulted to %q", got)
	}
	if _, err := ParseParty("the inspector"); err == nil {
		t.Error("an unknown party was accepted")
	}
	if !strings.Contains(PartyApplicant.Label(), "installer") {
		t.Errorf("the applicant label reads %q", PartyApplicant.Label())
	}
}

func TestEventKindLabels(t *testing.T) {
	if _, err := ParseEventKind("STAGE-STARTED"); err != nil {
		t.Errorf("ParseEventKind is case sensitive: %v", err)
	}
	if _, err := ParseEventKind("fixed"); err == nil {
		t.Error("an unknown entry kind was accepted")
	}
	if KindHeldForApplicant.Label() == string(KindHeldForApplicant) {
		t.Error("the hold entry has no readable label")
	}
	if !KindStageStarted.movesClock() || KindNote.movesClock() {
		t.Error("the wrong entry kinds move the clock")
	}
}

func TestProfileRecordedAtIsSetOnSave(t *testing.T) {
	r := New()
	saved, err := r.PutProfile(Profile{Name: "L", Stages: []StageSpec{{Name: "A"}},
		EffectiveFrom: day(2026, time.April, 1)})
	if err != nil {
		t.Fatal(err)
	}
	if saved.RecordedAt.IsZero() {
		t.Error("a saved profile has no recording time")
	}
	if saved.EffectiveFrom != day(2026, time.April, 1) {
		t.Error("the effective date of the procedure was not kept")
	}
	if _, found := r.Profile("l"); !found {
		t.Error("profiles are not found case-insensitively")
	}
	if err := r.RemoveProfile("nobody"); err == nil {
		t.Error("removing a profile that does not exist succeeded")
	}
	if err := r.RemoveProfile("L"); err != nil {
		t.Errorf("removing an unused profile: %v", err)
	}
}
