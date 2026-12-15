package netmeter

import (
	"fmt"
	"sort"
	"strings"
)

// EventKind is what an entry in an application's history says happened.
type EventKind string

const (
	// KindStageStarted: the application entered this stage on this date.
	KindStageStarted EventKind = "stage-started"
	// KindStageCompleted: the stage finished on this date.
	KindStageCompleted EventKind = "stage-completed"
	// KindHeldForApplicant: the DISCOM asked for something and the
	// application is now waiting on the applicant or the installer. The
	// DISCOM's clock pauses from this date.
	KindHeldForApplicant EventKind = "held-for-applicant"
	// KindReturnedToDiscom: what was asked for was supplied on this date and
	// the DISCOM's clock resumes.
	KindReturnedToDiscom EventKind = "returned-to-discom"
	// KindDocumentReady: a checklist document is in hand. No clock effect.
	KindDocumentReady EventKind = "document-ready"
	// KindNote: an observation — a counter visit, a phone call, a reference
	// number. No clock effect.
	KindNote EventKind = "note"
	// KindVoid may only be the kind of a correction, and means the entry it
	// supersedes should never have been recorded. The original stays visible
	// in the history, struck through; it simply stops counting.
	KindVoid EventKind = "void"
)

// clockKinds are the entries that move the SLA clock.
func (k EventKind) movesClock() bool {
	switch k {
	case KindStageStarted, KindStageCompleted, KindHeldForApplicant, KindReturnedToDiscom:
		return true
	}
	return false
}

// needsStage are the entries that must name a stage.
func (k EventKind) needsStage() bool {
	return k.movesClock() || k == KindDocumentReady
}

// Label is the entry kind in words.
func (k EventKind) Label() string {
	switch k {
	case KindStageStarted:
		return "stage started"
	case KindStageCompleted:
		return "stage completed"
	case KindHeldForApplicant:
		return "held — waiting on the applicant"
	case KindReturnedToDiscom:
		return "returned to the DISCOM"
	case KindDocumentReady:
		return "document in hand"
	case KindNote:
		return "note"
	case KindVoid:
		return "voided"
	default:
		return string(k)
	}
}

// ParseEventKind reads an entry kind.
func ParseEventKind(text string) (EventKind, error) {
	kind := EventKind(strings.ToLower(strings.TrimSpace(text)))
	switch kind {
	case KindStageStarted, KindStageCompleted, KindHeldForApplicant,
		KindReturnedToDiscom, KindDocumentReady, KindNote, KindVoid:
		return kind, nil
	default:
		return "", fmt.Errorf("%q is not something this tool records", text)
	}
}

// Event is one entry in an application's history.
//
// The history is the record a delay complaint rests on, so it is append-only.
// There is no edit path and no delete path in this tool, in the API or in the
// interface. A mistake is corrected by appending a new entry that names the
// entry it supersedes; both stay visible and the superseded one is marked.
//
// OccurredOn and RecordedAt are separate and separately labelled. OccurredOn
// is what the operator asserts — the date on the acknowledgement, the date the
// inspector called. RecordedAt is when this tool wrote the entry down, set by
// the tool and never by the operator, so a history cannot be back-dated.
type Event struct {
	Seq        int       `json:"seq"`
	Kind       EventKind `json:"kind"`
	Stage      string    `json:"stage"`
	OccurredOn Date      `json:"occurredOn"`
	RecordedAt Stamp     `json:"recordedAt"`
	Document   string    `json:"document"`
	Note       string    `json:"note"`
	// Supersedes is the sequence number this entry corrects, or 0.
	Supersedes int `json:"supersedes"`
	// By is whoever entered it, in the operator's own words.
	By string `json:"by"`
}

// Correction reports whether the entry supersedes an earlier one.
func (e Event) Correction() bool { return e.Supersedes > 0 }

// Customer is the connection the application is for.
//
// A name, a service address and a consumer number together identify a person
// at their home. This is personal data: it stays in the local file, it is
// never sent anywhere, and it never appears in the name of an exported file.
// Who can read the file is whoever can read the file — the README says so
// plainly.
type Customer struct {
	Name           string `json:"name"`
	Address        string `json:"address"`
	ConsumerNumber string `json:"consumerNumber"`
	Phone          string `json:"phone"`
	// CapacityWp is the plant's rating in watt-peak, a whole number. The
	// DISCOM reconciles this against the sanctioned load, so it is an integer
	// and never a float: 5.4 kWp is 5400 Wp.
	CapacityWp int64 `json:"capacityWp"`
}

// Application is one net-metering application for one connection.
type Application struct {
	ID        string `json:"id"`
	Reference string `json:"reference"`
	// Profile is the name of the DISCOM profile this application follows. The
	// stages, the timelines and the fees all come from there, and every
	// verdict says so.
	Profile   string   `json:"profile"`
	Customer  Customer `json:"customer"`
	OpenedOn  Date     `json:"openedOn"`
	CreatedAt Stamp    `json:"createdAt"`
	History   []Event  `json:"history"`
}

// Effective replays the history and returns the entries that still count:
// superseded entries are dropped, and a correction stands in the place of what
// it superseded. Voided entries leave nothing behind.
//
// "In the place of" is literal, and it matters. A correction is appended, so
// it carries the highest sequence number in the history, but it belongs where
// the entry it replaces sat. Correcting the start date of the first stage
// three entries later must not reorder the stage behind the hold that came
// after it — that would make the replay refuse a history that is perfectly
// coherent. So the replay is ordered by the sequence number of the original
// entry at the root of each correction chain.
//
// Nothing anywhere stores a derived state. Every stage position, every day
// count and every document tick in this tool is produced by this replay.
func (a Application) Effective() []Event {
	superseded := a.Superseded()
	byTime := map[int]int{}
	for _, event := range a.History {
		byTime[event.Seq] = a.rootSeq(event)
	}
	out := []Event{}
	for _, event := range a.History {
		if superseded[event.Seq] || event.Kind == KindVoid {
			continue
		}
		out = append(out, event)
	}
	sort.SliceStable(out, func(i, j int) bool { return byTime[out[i].Seq] < byTime[out[j].Seq] })
	return out
}

// rootSeq walks a correction chain back to the entry it ultimately replaces,
// which is where the correction belongs in the replay. The walk is bounded by
// the length of the history, so a file hand-edited into a cycle cannot hang
// the tool.
func (a Application) rootSeq(event Event) int {
	seq := event.Seq
	for hops := 0; event.Supersedes > 0 && hops <= len(a.History); hops++ {
		previous, ok := a.event(event.Supersedes)
		if !ok {
			break
		}
		seq = previous.Seq
		event = previous
	}
	return seq
}

// Superseded is the set of sequence numbers that have been corrected, so the
// interface can show the original struck through rather than hide it.
func (a Application) Superseded() map[int]bool {
	out := map[int]bool{}
	for _, event := range a.History {
		if event.Supersedes > 0 {
			out[event.Supersedes] = true
		}
	}
	return out
}

func (a Application) event(seq int) (Event, bool) {
	for _, event := range a.History {
		if event.Seq == seq {
			return event, true
		}
	}
	return Event{}, false
}

// Register is everything the tool holds: the DISCOM profiles the operator has
// entered, and the applications in flight.
type Register struct {
	Profiles     []Profile     `json:"profiles"`
	Applications []Application `json:"applications"`
	NextID       int           `json:"nextId"`
}

// New is an empty register. It is empty on purpose: no profile is seeded,
// because no profile this tool could seed would be the user's DISCOM.
func New() *Register {
	return &Register{Profiles: []Profile{}, Applications: []Application{}, NextID: 1}
}

// Normalise repairs a loaded file: nil slices, missing stage keys, missing
// identifiers, a NextID behind the applications already in the file.
func (r *Register) Normalise() {
	if r.Profiles == nil {
		r.Profiles = []Profile{}
	}
	if r.Applications == nil {
		r.Applications = []Application{}
	}
	for i := range r.Profiles {
		r.Profiles[i].Normalise()
	}
	highest := 0
	for i := range r.Applications {
		app := &r.Applications[i]
		app.Reference = strings.TrimSpace(app.Reference)
		app.Profile = strings.TrimSpace(app.Profile)
		if app.History == nil {
			app.History = []Event{}
		}
		var n int
		if _, err := fmt.Sscanf(app.ID, "a%d", &n); err == nil && n > highest {
			highest = n
		}
	}
	if r.NextID <= highest {
		r.NextID = highest + 1
	}
	if r.NextID < 1 {
		r.NextID = 1
	}
}

// Profile finds a profile by name.
func (r *Register) Profile(name string) (Profile, bool) {
	for _, profile := range r.Profiles {
		if strings.EqualFold(profile.Name, strings.TrimSpace(name)) {
			return profile, true
		}
	}
	return Profile{}, false
}

// PutProfile adds or replaces a profile.
//
// It refuses to drop or rename a stage that an application's history already
// refers to. The history is append-only; letting a profile edit orphan an
// entry would be a delete path with extra steps.
func (r *Register) PutProfile(profile Profile) (Profile, error) {
	if err := profile.Validate(); err != nil {
		return Profile{}, err
	}
	existing, found := r.Profile(profile.Name)
	if found {
		keys := map[string]bool{}
		for _, stage := range profile.Stages {
			keys[stage.Key] = true
		}
		for _, app := range r.Applications {
			if !strings.EqualFold(app.Profile, existing.Name) {
				continue
			}
			for _, event := range app.History {
				if event.Stage == "" || keys[event.Stage] {
					continue
				}
				name := event.Stage
				if stage, ok := existing.Stage(event.Stage); ok {
					name = stage.Name
				}
				return Profile{}, fmt.Errorf(
					"stage %q is already referred to by the history of application %s, so it cannot be removed or renamed; add stages instead",
					name, app.Reference)
			}
		}
	}
	profile.RecordedAt = Now()
	for i := range r.Profiles {
		if strings.EqualFold(r.Profiles[i].Name, profile.Name) {
			r.Profiles[i] = profile
			return profile, nil
		}
	}
	r.Profiles = append(r.Profiles, profile)
	return profile, nil
}

// RemoveProfile deletes a profile that no application uses.
func (r *Register) RemoveProfile(name string) error {
	for _, app := range r.Applications {
		if strings.EqualFold(app.Profile, strings.TrimSpace(name)) {
			return fmt.Errorf("application %s follows %q, so the profile cannot be removed", app.Reference, name)
		}
	}
	for i := range r.Profiles {
		if strings.EqualFold(r.Profiles[i].Name, strings.TrimSpace(name)) {
			r.Profiles = append(r.Profiles[:i], r.Profiles[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("there is no profile called %q", name)
}

// Application finds an application by its identifier.
func (r *Register) Application(id string) (Application, bool) {
	for _, app := range r.Applications {
		if app.ID == strings.TrimSpace(id) {
			return app, true
		}
	}
	return Application{}, false
}

func (r *Register) application(id string) (*Application, bool) {
	for i := range r.Applications {
		if r.Applications[i].ID == strings.TrimSpace(id) {
			return &r.Applications[i], true
		}
	}
	return nil, false
}

// AddApplication opens an application against a profile the operator has
// already entered. There is no application without a profile, because without
// one there are no stages to be at and no timeline to be measured against.
func (r *Register) AddApplication(app Application) (Application, error) {
	app.Reference = strings.TrimSpace(app.Reference)
	app.Profile = strings.TrimSpace(app.Profile)
	app.Customer.Name = strings.TrimSpace(app.Customer.Name)
	app.Customer.Address = strings.TrimSpace(app.Customer.Address)
	app.Customer.ConsumerNumber = strings.TrimSpace(app.Customer.ConsumerNumber)
	app.Customer.Phone = strings.TrimSpace(app.Customer.Phone)

	if app.Reference == "" {
		return Application{}, fmt.Errorf("an application needs your own reference for it, such as the job number")
	}
	profile, found := r.Profile(app.Profile)
	if !found {
		return Application{}, fmt.Errorf("there is no DISCOM profile called %q: enter the DISCOM's stages first", app.Profile)
	}
	app.Profile = profile.Name
	if app.Customer.CapacityWp < 0 {
		return Application{}, fmt.Errorf("a plant cannot be %d watt-peak", app.Customer.CapacityWp)
	}
	if !app.OpenedOn.Zero() && app.OpenedOn.After(Today()) {
		return Application{}, fmt.Errorf("the application cannot have been opened on %s, which is in the future", app.OpenedOn)
	}
	for _, existing := range r.Applications {
		if strings.EqualFold(existing.Reference, app.Reference) {
			return Application{}, fmt.Errorf("reference %q is already on the register", app.Reference)
		}
	}

	app.ID = fmt.Sprintf("a%d", r.NextID)
	r.NextID++
	app.CreatedAt = Now()
	app.History = []Event{}
	r.Applications = append(r.Applications, app)
	return app, nil
}

// SetCustomer corrects the connection's contact details.
//
// This is not part of the history and is not append-only: a misspelt name or a
// changed phone number is not an event in the progress of the application, and
// freezing a typo in a customer's name helps nobody. Everything that bears on
// a delay — every date, every handover — is in the history and cannot be
// touched.
func (r *Register) SetCustomer(id string, customer Customer) (Application, error) {
	app, found := r.application(id)
	if !found {
		return Application{}, fmt.Errorf("there is no application %q on the register", id)
	}
	if customer.CapacityWp < 0 {
		return Application{}, fmt.Errorf("a plant cannot be %d watt-peak", customer.CapacityWp)
	}
	customer.Name = strings.TrimSpace(customer.Name)
	customer.Address = strings.TrimSpace(customer.Address)
	customer.ConsumerNumber = strings.TrimSpace(customer.ConsumerNumber)
	customer.Phone = strings.TrimSpace(customer.Phone)
	app.Customer = customer
	return *app, nil
}

// Append adds an entry to an application's history.
//
// Everything is validated against the replayed timeline before anything is
// written, so a rejected entry leaves the history exactly as it was. The
// checks are deliberately strict: a handover that cannot have happened, a
// stage completed before it started or an entry dated in the future would each
// produce a confident, wrong day count.
func (r *Register) Append(id string, event Event) (Event, error) {
	app, found := r.application(id)
	if !found {
		return Event{}, fmt.Errorf("there is no application %q on the register", id)
	}
	profile, found := r.Profile(app.Profile)
	if !found {
		return Event{}, fmt.Errorf("application %s follows profile %q, which is not on the register any more", app.Reference, app.Profile)
	}

	kind, err := ParseEventKind(string(event.Kind))
	if err != nil {
		return Event{}, err
	}
	event.Kind = kind
	event.Stage = strings.TrimSpace(event.Stage)
	event.Document = strings.TrimSpace(event.Document)
	event.Note = strings.TrimSpace(event.Note)
	event.By = strings.TrimSpace(event.By)

	if kind == KindVoid && event.Supersedes == 0 {
		return Event{}, fmt.Errorf("an entry can only be voided by correcting it: name the entry it supersedes")
	}
	if event.Supersedes > 0 {
		target, ok := app.event(event.Supersedes)
		if !ok {
			return Event{}, fmt.Errorf("there is no entry %d in this history to correct", event.Supersedes)
		}
		if app.Superseded()[event.Supersedes] {
			return Event{}, fmt.Errorf("entry %d has already been corrected; correct the correction instead", event.Supersedes)
		}
		if kind == KindVoid {
			// A void keeps the original's stage so the history reads
			// sensibly; it contributes nothing to the replay.
			event.Stage = target.Stage
		}
	}

	if kind.needsStage() {
		if event.Stage == "" {
			return Event{}, fmt.Errorf("a %q entry has to say which stage it is about", kind.Label())
		}
		if _, ok := profile.Stage(event.Stage); !ok {
			return Event{}, fmt.Errorf("%q is not a stage in the %s profile", event.Stage, profile.Name)
		}
		if event.OccurredOn.Zero() {
			return Event{}, fmt.Errorf("a %q entry needs the date it happened", kind.Label())
		}
	}
	if kind == KindDocumentReady && event.Document == "" {
		return Event{}, fmt.Errorf("say which document is in hand")
	}
	if kind == KindNote && event.Note == "" {
		return Event{}, fmt.Errorf("a note needs some text")
	}
	if !event.OccurredOn.Zero() && event.OccurredOn.After(Today()) {
		return Event{}, fmt.Errorf("%s is in the future: record it when it has happened", event.OccurredOn)
	}

	event.Seq = 1
	for _, existing := range app.History {
		if existing.Seq >= event.Seq {
			event.Seq = existing.Seq + 1
		}
	}
	event.RecordedAt = Now()

	candidate := *app
	candidate.History = append(append([]Event{}, app.History...), event)
	if err := validateTimeline(candidate, profile); err != nil {
		return Event{}, err
	}

	app.History = candidate.History
	return event, nil
}

// validateTimeline replays a candidate history and refuses anything the clock
// cannot be computed from.
func validateTimeline(app Application, profile Profile) error {
	type stageState struct {
		started   bool
		completed bool
		holder    Party
		last      Date
		name      string
	}
	states := map[string]*stageState{}

	for _, event := range app.Effective() {
		if !event.Kind.movesClock() {
			continue
		}
		spec, ok := profile.Stage(event.Stage)
		if !ok {
			return fmt.Errorf("%q is not a stage in the %s profile", event.Stage, profile.Name)
		}
		state, seen := states[event.Stage]
		if !seen {
			state = &stageState{name: spec.Name}
			states[event.Stage] = state
		}

		if event.Kind != KindStageStarted && !state.started {
			return fmt.Errorf("%q has no start date recorded, so %q cannot be recorded against it", spec.Name, event.Kind.Label())
		}
		if state.completed {
			return fmt.Errorf("%q is already completed; nothing further can be recorded against it", spec.Name)
		}
		if state.started && event.OccurredOn.Before(state.last) {
			return fmt.Errorf("%q: %s is before %s, which is already recorded against that stage", spec.Name, event.OccurredOn, state.last)
		}

		switch event.Kind {
		case KindStageStarted:
			if state.started {
				return fmt.Errorf("%q already has a start date of %s", spec.Name, state.last)
			}
			state.started = true
			state.holder = spec.StartsWith
		case KindHeldForApplicant:
			if state.holder == PartyApplicant {
				return fmt.Errorf("%q is already waiting on the applicant since %s", spec.Name, state.last)
			}
			state.holder = PartyApplicant
		case KindReturnedToDiscom:
			if state.holder != PartyApplicant {
				return fmt.Errorf("%q is not waiting on the applicant, so there is nothing to hand back", spec.Name)
			}
			state.holder = PartyDiscom
		case KindStageCompleted:
			state.completed = true
		}
		state.last = event.OccurredOn
	}
	return nil
}
