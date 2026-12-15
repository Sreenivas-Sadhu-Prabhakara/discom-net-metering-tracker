package netmeter

import (
	"fmt"
	"strings"
)

// Party is whose court the ball is in.
//
// This is the distinction the whole tool turns on. Waiting is not delay. A
// month in which the DISCOM sat on a complete application is the DISCOM's
// month; a month in which the DISCOM was waiting for a structural stability
// certificate the installer had not produced is the installer's month. Lumping
// the two together produces a complaint that collapses the moment the DISCOM
// opens its own file.
type Party string

const (
	// PartyDiscom: the application is with the licensee and the clock runs.
	PartyDiscom Party = "discom"
	// PartyApplicant: the applicant or the installer owes something, and the
	// DISCOM's clock is paused until it is handed back.
	PartyApplicant Party = "applicant"
)

// Label is the party in words, for a status line a customer reads.
func (p Party) Label() string {
	switch p {
	case PartyDiscom:
		return "the DISCOM"
	case PartyApplicant:
		return "you (the applicant or installer)"
	default:
		return string(p)
	}
}

// ParseParty reads a party, defaulting an empty value to the DISCOM.
func ParseParty(text string) (Party, error) {
	switch Party(strings.ToLower(strings.TrimSpace(text))) {
	case "", PartyDiscom:
		return PartyDiscom, nil
	case PartyApplicant:
		return PartyApplicant, nil
	default:
		return "", fmt.Errorf("%q is not a party: use %q or %q", text, PartyDiscom, PartyApplicant)
	}
}

// StageSpec is one step of one DISCOM's net-metering process, as that DISCOM's
// own published procedure sets it out and as the operator has entered it.
//
// Nothing here is shipped with a value. There are dozens of distribution
// licensees in India, each with its own application forms, its own fees, its
// own inspection stages and its own timelines, and those timelines are fixed
// by state electricity regulatory commission regulations that are amended.
// A plausible-looking number in this field would be wrong for almost every
// user of the tool and would be trusted anyway, so the tool holds no numbers
// of its own: the operator reads their DISCOM's procedure and types what it
// says, next to a note of where they read it.
type StageSpec struct {
	// Key is the stable identifier the history refers to. Once an entry
	// references a key, the key cannot be renamed or dropped.
	Key string `json:"key"`
	// Name is the stage in the DISCOM's own words.
	Name string `json:"name"`
	// StartsWith is the party holding the application when the stage opens.
	// Most stages open with the DISCOM; a stage like "install the plant" opens
	// with the installer and its clock is the installer's own commitment.
	StartsWith Party `json:"startsWith"`

	// SLADays is the number of days the stage is meant to take, or nil when
	// the operator has not entered one. Nil is a real, reported state: a stage
	// with no SLA entered is reported as having no SLA set, never as on time.
	SLADays *int `json:"slaDays"`
	// SLASource is where the operator read that number: the regulation,
	// schedule, circular or procedure document, with its date.
	SLASource string `json:"slaSource"`
	// SLAConfirmed is the operator ticking "I have checked this against the
	// current document". Until every entered figure is confirmed, the profile
	// is unverified and everything computed from it is stamped DRAFT.
	SLAConfirmed bool `json:"slaConfirmed"`

	// FeePaise is any fee or charge payable at this stage, in paise. Money is
	// whole paise throughout; there is no floating point anywhere near it.
	FeePaise *int64 `json:"feePaise"`
	// FeeSource is the tariff order, schedule of charges or circular the fee
	// came from.
	FeeSource string `json:"feeSource"`
	// FeeConfirmed works like SLAConfirmed.
	FeeConfirmed bool `json:"feeConfirmed"`

	// FormRef is the form or annexure the DISCOM calls for at this stage, in
	// the DISCOM's own numbering as the operator copied it.
	FormRef string `json:"formRef"`
	// Documents is the checklist the DISCOM asks for at this stage.
	Documents []string `json:"documents"`
	// Note is anything else the operator wants on the stage.
	Note string `json:"note"`
}

// SLASet reports whether an SLA has been entered for this stage at all.
func (s StageSpec) SLASet() bool { return s.SLADays != nil }

// SLA is the entered SLA in days; the second result is false when none is set.
func (s StageSpec) SLA() (int, bool) {
	if s.SLADays == nil {
		return 0, false
	}
	return *s.SLADays, true
}

// Profile is one DISCOM's process as the operator has recorded it.
//
// The tool ships with none. An empty tool is the honest starting point: the
// operator populates the profile for the licensee they are actually dealing
// with, from that licensee's own procedure, and the tool is then right for
// them rather than plausibly wrong for everybody.
type Profile struct {
	Name   string `json:"name"`
	State  string `json:"state"`
	Note   string `json:"note"`
	Source string `json:"source"`
	// EffectiveFrom is the date the recorded procedure took effect, as the
	// document the operator read gives it.
	EffectiveFrom Date        `json:"effectiveFrom"`
	Stages        []StageSpec `json:"stages"`
	RecordedAt    Stamp       `json:"recordedAt"`
}

// Figure is one entered number and its provenance, for the unverified list the
// interface shows and the status export reproduces.
type Figure struct {
	StageKey  string `json:"stageKey"`
	StageName string `json:"stageName"`
	Field     string `json:"field"`
	Value     string `json:"value"`
	Source    string `json:"source"`
	Confirmed bool   `json:"confirmed"`
}

// Figures lists every number entered on the profile with its source and
// whether it has been confirmed.
func (p Profile) Figures() []Figure {
	out := []Figure{}
	for _, stage := range p.Stages {
		if days, ok := stage.SLA(); ok {
			out = append(out, Figure{
				StageKey: stage.Key, StageName: stage.Name, Field: "SLA days",
				Value: fmt.Sprintf("%d days", days), Source: strings.TrimSpace(stage.SLASource),
				Confirmed: stage.SLAConfirmed && strings.TrimSpace(stage.SLASource) != "",
			})
		}
		if stage.FeePaise != nil {
			out = append(out, Figure{
				StageKey: stage.Key, StageName: stage.Name, Field: "fee",
				Value: Rupees(*stage.FeePaise), Source: strings.TrimSpace(stage.FeeSource),
				Confirmed: stage.FeeConfirmed && strings.TrimSpace(stage.FeeSource) != "",
			})
		}
	}
	return out
}

// Unverified is every entered figure that has no source, or has one the
// operator has not confirmed against the current document.
func (p Profile) Unverified() []Figure {
	out := []Figure{}
	for _, f := range p.Figures() {
		if !f.Confirmed {
			out = append(out, f)
		}
	}
	return out
}

// Verified reports whether every entered figure carries a confirmed source.
// While this is false, every status and every breach verdict drawn from the
// profile is stamped DRAFT and the status export refuses to drop the stamp.
func (p Profile) Verified() bool { return len(p.Unverified()) == 0 }

// Stage finds a stage by key.
func (p Profile) Stage(key string) (StageSpec, bool) {
	for _, stage := range p.Stages {
		if stage.Key == key {
			return stage, true
		}
	}
	return StageSpec{}, false
}

// StageOrder is the position of a key in the process, or -1.
func (p Profile) StageOrder(key string) int {
	for i, stage := range p.Stages {
		if stage.Key == key {
			return i
		}
	}
	return -1
}

// TotalFeePaise adds the entered fees. The second result is false when at
// least one stage has no fee entered, so the interface can say "at least" with
// a reason rather than presenting a part sum as the whole cost.
func (p Profile) TotalFeePaise() (int64, bool) {
	var total int64
	complete := true
	for _, stage := range p.Stages {
		if stage.FeePaise == nil {
			complete = false
			continue
		}
		total += *stage.FeePaise
	}
	return total, complete
}

// Normalise fills in defaults and trims the text the operator typed.
func (p *Profile) Normalise() {
	p.Name = strings.TrimSpace(p.Name)
	p.State = strings.TrimSpace(p.State)
	p.Note = strings.TrimSpace(p.Note)
	p.Source = strings.TrimSpace(p.Source)
	if p.Stages == nil {
		p.Stages = []StageSpec{}
	}
	for i := range p.Stages {
		stage := &p.Stages[i]
		stage.Name = strings.TrimSpace(stage.Name)
		stage.Key = strings.TrimSpace(stage.Key)
		if stage.Key == "" {
			stage.Key = slug(stage.Name)
		}
		if stage.StartsWith == "" {
			stage.StartsWith = PartyDiscom
		}
		stage.SLASource = strings.TrimSpace(stage.SLASource)
		stage.FeeSource = strings.TrimSpace(stage.FeeSource)
		stage.FormRef = strings.TrimSpace(stage.FormRef)
		stage.Note = strings.TrimSpace(stage.Note)
		documents := []string{}
		for _, doc := range stage.Documents {
			if trimmed := strings.TrimSpace(doc); trimmed != "" {
				documents = append(documents, trimmed)
			}
		}
		stage.Documents = documents
	}
}

// Validate refuses a profile that cannot be reasoned about: no name, no
// stages, duplicate or empty stage keys, a negative SLA or fee.
func (p *Profile) Validate() error {
	p.Normalise()
	if p.Name == "" {
		return fmt.Errorf("a profile needs the DISCOM's name")
	}
	if len(p.Stages) == 0 {
		return fmt.Errorf("a profile needs at least one stage: type the stages your DISCOM's procedure lists")
	}
	seen := map[string]bool{}
	for _, stage := range p.Stages {
		if stage.Name == "" {
			return fmt.Errorf("every stage needs a name")
		}
		if stage.Key == "" {
			return fmt.Errorf("stage %q produced no identifier: give it a name with letters or digits in it", stage.Name)
		}
		if seen[stage.Key] {
			return fmt.Errorf("two stages share the identifier %q: give them different names", stage.Key)
		}
		seen[stage.Key] = true
		if _, err := ParseParty(string(stage.StartsWith)); err != nil {
			return fmt.Errorf("stage %q: %w", stage.Name, err)
		}
		if days, ok := stage.SLA(); ok && days < 0 {
			return fmt.Errorf("stage %q: an SLA cannot be %d days", stage.Name, days)
		}
		if stage.FeePaise != nil && *stage.FeePaise < 0 {
			return fmt.Errorf("stage %q: a fee cannot be negative", stage.Name)
		}
	}
	return nil
}

// BlankTemplate is the shape of a profile with every value left empty.
//
// It is deliberately not an example. A sample profile with realistic-looking
// stage names, fees and timelines gets copied and filed, and the numbers in it
// would be nobody's actual DISCOM's numbers. The template shows the fields and
// nothing else; the stage names below are the only content, and they are the
// generic sequence named in CEA and state net-metering regulation —
// feasibility, agreement, installation, inspection, meter, commissioning —
// with no timeline, no fee and no form number attached to any of them.
func BlankTemplate() Profile {
	stages := []string{
		"Application and feasibility study",
		"Technical feasibility approval",
		"Net-metering agreement",
		"Plant installation by the installer",
		"Inspection by the DISCOM or the electrical inspectorate",
		"Net meter installation and testing",
		"Commissioning and synchronisation",
	}
	profile := Profile{
		Name:   "",
		State:  "",
		Source: "",
		Note:   "Type your DISCOM's own stages, timelines, fees and forms here, from its published procedure. Nothing in this template is a figure: every SLA and fee is empty because only your DISCOM's document can supply it.",
	}
	for _, name := range stages {
		profile.Stages = append(profile.Stages, StageSpec{
			Key:        slug(name),
			Name:       name,
			StartsWith: PartyDiscom,
			SLADays:    nil,
			SLASource:  "",
			FeePaise:   nil,
			FeeSource:  "",
			FormRef:    "",
			Documents:  []string{},
		})
	}
	// The installation stage is the installer's own work, not the licensee's.
	for i := range profile.Stages {
		if strings.HasPrefix(profile.Stages[i].Key, "plant-installation") {
			profile.Stages[i].StartsWith = PartyApplicant
		}
	}
	return profile
}

// slug turns a stage name into a stable identifier.
func slug(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		default:
			if !dash && b.Len() > 0 {
				b.WriteByte('-')
				dash = true
			}
		}
	}
	return strings.Trim(b.String(), "-")
}

// Rupees formats paise as rupees for display. Money is stored and added as
// whole paise; this is the only place it becomes a string, and it never
// becomes a float.
func Rupees(paise int64) string {
	sign := ""
	if paise < 0 {
		sign = "-"
		paise = -paise
	}
	return fmt.Sprintf("%s₹%d.%02d", sign, paise/100, paise%100)
}
