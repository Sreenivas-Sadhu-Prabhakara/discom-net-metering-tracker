package netmeter

import (
	"fmt"
	"sort"
	"strings"
)

// StageState is where a stage of an application has got to.
type StageState string

const (
	// StateNotReached: nothing has been recorded against this stage and no
	// later stage has started either. It is simply ahead of the application.
	StateNotReached StageState = "not reached"
	// StateSkipped: a later stage has started but this one never did. That is
	// either a DISCOM that merged two steps or a missing entry, and either way
	// it is reported, because a stage with no record is not a stage that went
	// well.
	StateSkipped StageState = "skipped"
	// StateInProgress: started, not completed.
	StateInProgress StageState = "in progress"
	// StateCompleted: finished.
	StateCompleted StageState = "completed"
)

// Verdict is what the tool is prepared to say about a stage's timeliness.
//
// There is no bare "ok". Where no SLA has been entered the verdict says so,
// because a stage with no timeline is not a stage that met one — reading an
// empty configuration as "on time" is the way this kind of tool lies.
type Verdict string

const (
	// VerdictNoSLA: a day count exists, but there is no SLA to compare it to.
	VerdictNoSLA Verdict = "no SLA set"
	// VerdictWithin: completed inside the SLA.
	VerdictWithin Verdict = "within the SLA"
	// VerdictRunning: still inside the SLA, still running.
	VerdictRunning Verdict = "inside the SLA so far"
	// VerdictBreached: more days have run against the responsible party than
	// the SLA allows.
	VerdictBreached Verdict = "SLA breached"
	// VerdictNotReached: no clock has started.
	VerdictNotReached Verdict = "not reached"
	// VerdictSkipped: no record for a stage the application has passed.
	VerdictSkipped Verdict = "no record for this stage"
)

// Breach reports whether the verdict is one that supports a complaint.
func (v Verdict) Breach() bool { return v == VerdictBreached }

// DocumentState is a checklist item on a stage and whether it is in hand.
type DocumentState struct {
	Name    string `json:"name"`
	Ready   bool   `json:"ready"`
	ReadyOn Date   `json:"readyOn"`
	// Extra marks a document recorded against the stage that is not on the
	// profile's checklist for it.
	Extra bool `json:"extra"`
}

// StageStatus is one stage of one application, with the clock split by whose
// court the ball was in.
//
// Every field a reader needs to check the verdict is here: the stage, the SLA
// it was compared against, the profile that SLA came from, whether that figure
// has been confirmed, and which party the clock was running against. A verdict
// without those is a number somebody has to take on trust.
type StageStatus struct {
	Key   string     `json:"key"`
	Name  string     `json:"name"`
	Order int        `json:"order"`
	State StageState `json:"state"`

	Started   Date `json:"started"`
	Completed Date `json:"completed"`
	// Holder is whose court the ball is in now; empty unless in progress.
	Holder Party `json:"holder"`
	// HeldSince is when the current holder took it.
	HeldSince Date `json:"heldSince"`

	// DiscomDays and ApplicantDays split the elapsed days by who was holding
	// the application. They always add up to ElapsedDays.
	DiscomDays    int `json:"discomDays"`
	ApplicantDays int `json:"applicantDays"`
	ElapsedDays   int `json:"elapsedDays"`

	// Against is the party the stage's SLA is measured against — the DISCOM
	// for a DISCOM stage, the installer for a stage that is the installer's
	// own work. AgainstDays is that party's days; NotCountedDays is the
	// other's, excluded from the comparison.
	Against        Party `json:"against"`
	AgainstDays    int   `json:"againstDays"`
	NotCountedDays int   `json:"notCountedDays"`

	SLADays      *int   `json:"slaDays"`
	SLASet       bool   `json:"slaSet"`
	SLASource    string `json:"slaSource"`
	SLAConfirmed bool   `json:"slaConfirmed"`

	Verdict Verdict `json:"verdict"`
	// OverBy is days past the SLA when breached, days left when running.
	OverBy    int             `json:"overBy"`
	DaysLeft  int             `json:"daysLeft"`
	Documents []DocumentState `json:"documents"`
	// OpenRequests is what the DISCOM has asked for and not yet had back.
	OpenRequests []string `json:"openRequests"`

	// Profile and ProfileVerified name where the SLA came from and whether
	// the operator has confirmed it against the current document.
	Profile         string `json:"profile"`
	ProfileVerified bool   `json:"profileVerified"`
	Draft           bool   `json:"draft"`
	// Because is the whole verdict in one sentence, naming the stage, the SLA,
	// the profile and the party. It is what the status export prints and what
	// a complaint would quote.
	Because string `json:"because"`
	AsOf    Date   `json:"asOf"`
}

// Summary is an application's position across all its stages.
type Summary struct {
	ID        string   `json:"id"`
	Reference string   `json:"reference"`
	Profile   string   `json:"profile"`
	Customer  Customer `json:"customer"`
	AsOf      Date     `json:"asOf"`

	Stages []StageStatus `json:"stages"`
	// Current is the key of the stage in progress, or empty.
	Current     string `json:"current"`
	CurrentName string `json:"currentName"`
	Holder      Party  `json:"holder"`

	DiscomDays    int `json:"discomDays"`
	ApplicantDays int `json:"applicantDays"`
	Breaches      int `json:"breaches"`
	NoSLA         int `json:"noSla"`
	Skipped       int `json:"skipped"`

	Completed       bool     `json:"completed"`
	OpenRequests    []string `json:"openRequests"`
	ProfileVerified bool     `json:"profileVerified"`
	Draft           bool     `json:"draft"`
	Unverified      []Figure `json:"unverified"`
	FeePaise        int64    `json:"feePaise"`
	FeeComplete     bool     `json:"feeComplete"`
	// Warnings are the things that must not be quiet: a skipped stage, an
	// application whose profile has gone missing.
	Warnings []string `json:"warnings"`
}

// Status computes an application's whole position as of a given day.
//
// Nothing is cached and nothing is stored: this replays the append-only
// history every time, which is why a correction appended now changes every
// number that depended on the entry it superseded.
func Status(app Application, profile Profile, asOf Date) Summary {
	if asOf.Zero() {
		asOf = Today()
	}
	events := app.Effective()
	verified := profile.Verified()

	// Which stages have any clock entry, so a gap can be told from the end of
	// the line.
	touched := map[string]bool{}
	furthest := -1
	for _, event := range events {
		if !event.Kind.movesClock() {
			continue
		}
		touched[event.Stage] = true
		if order := profile.StageOrder(event.Stage); order > furthest {
			furthest = order
		}
	}

	out := Summary{
		ID: app.ID, Reference: app.Reference, Profile: profile.Name,
		Customer: app.Customer, AsOf: asOf,
		ProfileVerified: verified, Draft: !verified,
		Unverified: profile.Unverified(),
		Stages:     []StageStatus{}, OpenRequests: []string{}, Warnings: []string{},
	}
	out.FeePaise, out.FeeComplete = profile.TotalFeePaise()

	for order, spec := range profile.Stages {
		status := stageStatus(spec, order, events, profile, asOf, touched[spec.Key], furthest)
		out.Stages = append(out.Stages, status)

		out.DiscomDays += status.DiscomDays
		out.ApplicantDays += status.ApplicantDays
		switch {
		case status.Verdict.Breach():
			out.Breaches++
		case status.Verdict == VerdictNoSLA:
			out.NoSLA++
		}
		if status.State == StateSkipped {
			out.Skipped++
			out.Warnings = append(out.Warnings, fmt.Sprintf(
				"%q has no entry in this history even though the application has moved past it. This tool cannot say what happened during that stage — either the DISCOM merged it into another step, or an entry is missing. It is not reported as on time.",
				spec.Name))
		}
		if status.State == StateInProgress {
			if out.Current == "" {
				out.Current = status.Key
				out.CurrentName = status.Name
				out.Holder = status.Holder
			}
			out.OpenRequests = append(out.OpenRequests, status.OpenRequests...)
		}
	}

	out.Completed = len(profile.Stages) > 0
	for _, status := range out.Stages {
		if status.State != StateCompleted {
			out.Completed = false
			break
		}
	}
	return out
}

// stageStatus works out one stage.
func stageStatus(spec StageSpec, order int, events []Event, profile Profile, asOf Date, touched bool, furthest int) StageStatus {
	status := StageStatus{
		Key: spec.Key, Name: spec.Name, Order: order,
		SLADays: spec.SLADays, SLASet: spec.SLASet(),
		SLASource: spec.SLASource, SLAConfirmed: spec.SLAConfirmed,
		Against: spec.StartsWith,
		Profile: profile.Name, ProfileVerified: profile.Verified(),
		Draft:     !profile.Verified(),
		AsOf:      asOf,
		Documents: []DocumentState{}, OpenRequests: []string{},
	}

	// Documents first: they are recorded whether or not the stage has a clock.
	type readyDoc struct {
		name string
		on   Date
	}
	ready := map[string]readyDoc{}
	for _, event := range events {
		if event.Kind == KindDocumentReady && event.Stage == spec.Key {
			ready[strings.ToLower(event.Document)] = readyDoc{name: event.Document, on: event.OccurredOn}
		}
	}
	listed := map[string]bool{}
	for _, name := range spec.Documents {
		key := strings.ToLower(name)
		listed[key] = true
		got, ok := ready[key]
		status.Documents = append(status.Documents, DocumentState{Name: name, Ready: ok, ReadyOn: got.on})
	}
	extras := []string{}
	for key := range ready {
		if !listed[key] {
			extras = append(extras, key)
		}
	}
	sort.Strings(extras)
	for _, key := range extras {
		status.Documents = append(status.Documents, DocumentState{
			Name: ready[key].name, Ready: true, ReadyOn: ready[key].on, Extra: true})
	}

	if !touched {
		if order < furthest {
			status.State = StateSkipped
			status.Verdict = VerdictSkipped
			status.Because = fmt.Sprintf(
				"%s: no start date and no completion date have been recorded, yet a later stage has. The %s profile sets %s for this stage; with no dates there is nothing to compare it to, so this tool makes no finding either way.",
				spec.Name, profile.Name, slaPhrase(spec))
			return status
		}
		status.State = StateNotReached
		status.Verdict = VerdictNotReached
		status.Because = fmt.Sprintf(
			"%s: the application has not reached this stage, so no clock has started. The %s profile sets %s for it.",
			spec.Name, profile.Name, slaPhrase(spec))
		return status
	}

	// Walk the stage's clock entries, accruing days to whoever was holding the
	// application over each span.
	holder := spec.StartsWith
	var cursor Date
	started := false
	pending := []string{}

	for _, event := range events {
		if event.Stage != spec.Key || !event.Kind.movesClock() {
			continue
		}
		if !started {
			if event.Kind != KindStageStarted {
				continue // validateTimeline prevents this; belt and braces.
			}
			started = true
			status.Started = event.OccurredOn
			status.HeldSince = event.OccurredOn
			cursor = event.OccurredOn
			continue
		}
		accrue(&status, holder, cursor, event.OccurredOn)
		cursor = event.OccurredOn
		switch event.Kind {
		case KindHeldForApplicant:
			holder = PartyApplicant
			status.HeldSince = event.OccurredOn
			if event.Document != "" {
				pending = append(pending, event.Document)
			}
		case KindReturnedToDiscom:
			holder = PartyDiscom
			status.HeldSince = event.OccurredOn
			pending = nil
		case KindStageCompleted:
			status.State = StateCompleted
			status.Completed = event.OccurredOn
		}
	}

	if status.State != StateCompleted {
		status.State = StateInProgress
		status.Holder = holder
		end := asOf
		if end.Before(cursor) {
			// Asking about a day before the last thing recorded: count to the
			// last recorded day rather than inventing negative days.
			end = cursor
		}
		accrue(&status, holder, cursor, end)
		if holder == PartyApplicant {
			status.OpenRequests = append(status.OpenRequests, pending...)
		}
	}

	status.ElapsedDays = status.DiscomDays + status.ApplicantDays
	if spec.StartsWith == PartyApplicant {
		status.AgainstDays, status.NotCountedDays = status.ApplicantDays, status.DiscomDays
	} else {
		status.AgainstDays, status.NotCountedDays = status.DiscomDays, status.ApplicantDays
	}

	days, hasSLA := spec.SLA()
	switch {
	case !hasSLA:
		status.Verdict = VerdictNoSLA
	case status.State == StateCompleted && status.AgainstDays <= days:
		status.Verdict = VerdictWithin
		status.DaysLeft = days - status.AgainstDays
	case status.AgainstDays > days:
		status.Verdict = VerdictBreached
		status.OverBy = status.AgainstDays - days
	default:
		status.Verdict = VerdictRunning
		status.DaysLeft = days - status.AgainstDays
	}
	status.Because = because(status, spec, profile)
	return status
}

// accrue adds the days between two dates to one party's column.
func accrue(status *StageStatus, holder Party, from, to Date) {
	days := from.DaysUntil(to)
	if days <= 0 {
		return
	}
	if holder == PartyApplicant {
		status.ApplicantDays += days
		return
	}
	status.DiscomDays += days
}

// slaPhrase describes a stage's SLA, including when there is not one.
func slaPhrase(spec StageSpec) string {
	days, ok := spec.SLA()
	if !ok {
		return "no SLA at all (none has been entered)"
	}
	return fmt.Sprintf("an SLA of %d days", days)
}

// because writes the verdict out in full: the stage, the day count, the SLA it
// was compared against, the profile that SLA came from, the party the clock
// ran against, and what was excluded because the other party was holding it.
func because(status StageStatus, spec StageSpec, profile Profile) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s: ", status.Name)

	ran := fmt.Sprintf("%d %s ran against %s", status.AgainstDays, plural(status.AgainstDays, "day", "days"), status.Against.Label())
	switch status.State {
	case StateCompleted:
		fmt.Fprintf(&b, "started %s, completed %s. %s", status.Started, status.Completed, ran)
	default:
		fmt.Fprintf(&b, "started %s, still open on %s. %s", status.Started, status.AsOf, ran)
	}

	switch status.Verdict {
	case VerdictNoSLA:
		fmt.Fprintf(&b, ", but the %s profile has no SLA entered for this stage, so this tool cannot say whether it is on time or late. It is not reported as on time.", profile.Name)
	case VerdictBreached:
		fmt.Fprintf(&b, ", against an SLA of %d days from the %s profile — %d %s over.",
			*spec.SLADays, profile.Name, status.OverBy, plural(status.OverBy, "day", "days"))
	case VerdictWithin:
		fmt.Fprintf(&b, ", against an SLA of %d days from the %s profile — within it, with %d %s to spare.",
			*spec.SLADays, profile.Name, status.DaysLeft, plural(status.DaysLeft, "day", "days"))
	case VerdictRunning:
		fmt.Fprintf(&b, ", against an SLA of %d days from the %s profile — %d %s left.",
			*spec.SLADays, profile.Name, status.DaysLeft, plural(status.DaysLeft, "day", "days"))
	}

	if status.NotCountedDays > 0 {
		other := PartyApplicant
		if status.Against == PartyApplicant {
			other = PartyDiscom
		}
		fmt.Fprintf(&b, " A further %d %s %s not counted, because over %s the application was with %s.",
			status.NotCountedDays, plural(status.NotCountedDays, "day", "days"),
			plural(status.NotCountedDays, "is", "are"),
			plural(status.NotCountedDays, "that day", "those days"), other.Label())
	}
	if status.State == StateInProgress && status.Holder == PartyApplicant {
		fmt.Fprintf(&b, " The clock is paused: the application has been waiting on %s since %s.", status.Holder.Label(), status.HeldSince)
		if len(status.OpenRequests) > 0 {
			fmt.Fprintf(&b, " Outstanding: %s.", strings.Join(status.OpenRequests, "; "))
		}
	}
	if status.SLASet && !status.SLAConfirmed {
		b.WriteString(" DRAFT: that SLA figure has not been confirmed against the current regulation or procedure, so this finding is provisional.")
	} else if status.SLASet {
		fmt.Fprintf(&b, " SLA source: %s.", status.SLASource)
	}
	return b.String()
}

func plural(n int, one, many string) string {
	if n == 1 || n == -1 {
		return one
	}
	return many
}

// Board is every application's position, worst first: breaches, then stages
// with no SLA to judge them by, then the ones that have been waiting longest
// on the DISCOM. An application whose profile has gone missing is reported at
// the top as a failure rather than dropped from the list.
func Board(r *Register, asOf Date) []Summary {
	out := []Summary{}
	for _, app := range r.Applications {
		profile, found := r.Profile(app.Profile)
		if !found {
			out = append(out, Summary{
				ID: app.ID, Reference: app.Reference, Profile: app.Profile,
				Customer: app.Customer, AsOf: asOf, Draft: true,
				Stages: []StageStatus{}, OpenRequests: []string{}, Unverified: []Figure{},
				Warnings: []string{fmt.Sprintf(
					"The %q profile this application follows is not on the register, so none of its stages, timelines or documents can be resolved. No status can be computed for it.",
					app.Profile)},
			})
			continue
		}
		out = append(out, Status(app, profile, asOf))
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if (len(a.Warnings) > 0) != (len(b.Warnings) > 0) {
			return len(a.Warnings) > 0
		}
		if a.Breaches != b.Breaches {
			return a.Breaches > b.Breaches
		}
		if a.Completed != b.Completed {
			return b.Completed
		}
		if a.NoSLA != b.NoSLA {
			return a.NoSLA > b.NoSLA
		}
		return a.DiscomDays > b.DiscomDays
	})
	return out
}

// Counts is the headline tally over a board.
type Counts struct {
	Applications int `json:"applications"`
	Breaches     int `json:"breaches"`
	NoSLA        int `json:"noSla"`
	Skipped      int `json:"skipped"`
	WaitingOnYou int `json:"waitingOnYou"`
	Unresolved   int `json:"unresolved"`
	Completed    int `json:"completed"`
	Draft        int `json:"draft"`
}

// Summarise tallies a board. Nothing here reads as "all clear": a zero breach
// count sits next to the number of stages with no SLA to judge and the number
// of applications whose figures are still unconfirmed, because those are the
// reasons a zero might not mean what it looks like.
func Summarise(board []Summary) Counts {
	counts := Counts{Applications: len(board)}
	for _, summary := range board {
		counts.Breaches += summary.Breaches
		counts.NoSLA += summary.NoSLA
		counts.Skipped += summary.Skipped
		if len(summary.Warnings) > 0 && summary.Profile != "" && len(summary.Stages) == 0 {
			counts.Unresolved++
		}
		if summary.Holder == PartyApplicant {
			counts.WaitingOnYou++
		}
		if summary.Completed {
			counts.Completed++
		}
		if summary.Draft {
			counts.Draft++
		}
	}
	return counts
}
