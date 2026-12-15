package main

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strings"

	"github.com/sreenivas-sadhu-prabhakara/discom-net-metering-tracker/internal/netmeter"
)

// maxBodyBytes caps every request body. The interface never sends anything
// large; a profile with fifty stages is well inside this.
const maxBodyBytes = 1 << 20 // 1 MiB

// Server wires the local web interface and the JSON API over one Store.
//
// Everything is same-origin: the interface is served from the binary and talks
// to /api on the same loopback address. There is no other origin involved and
// no outbound request of any kind.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// A local tool still sets the headers that stop a stray page in another
	// tab from reading somebody's customer list.
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.Handle("GET /", http.FileServerFS(s.ui))

	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/board", s.handleBoard)
	s.mux.HandleFunc("GET /api/application", s.handleApplication)
	s.mux.HandleFunc("GET /api/profile-template.json", s.handleTemplate)
	s.mux.HandleFunc("GET /api/status.html", s.handleStatusPage)
	s.mux.HandleFunc("GET /api/status.txt", s.handleStatusMessage)

	s.mux.HandleFunc("PUT /api/profile", s.handlePutProfile)
	s.mux.HandleFunc("DELETE /api/profile", s.handleDeleteProfile)
	s.mux.HandleFunc("POST /api/application", s.handleAddApplication)
	s.mux.HandleFunc("PUT /api/customer", s.handlePutCustomer)
	s.mux.HandleFunc("POST /api/event", s.handleAppendEvent)
}

// ---------- reads ----------

type stateResponse struct {
	Today    netmeter.Date      `json:"today"`
	DataFile string             `json:"dataFile"`
	Profiles []netmeter.Profile `json:"profiles"`
	Board    []netmeter.Summary `json:"board"`
	Counts   netmeter.Counts    `json:"counts"`
	Kinds    []kindInfo         `json:"kinds"`
	Template netmeter.Profile   `json:"template"`
}

type kindInfo struct {
	Kind  netmeter.EventKind `json:"kind"`
	Label string             `json:"label"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	asOf, err := asOfParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	out := stateResponse{
		Today:    netmeter.Today(),
		DataFile: s.store.Path(),
		Profiles: []netmeter.Profile{},
		Template: netmeter.BlankTemplate(),
	}
	for _, kind := range []netmeter.EventKind{
		netmeter.KindStageStarted, netmeter.KindStageCompleted,
		netmeter.KindHeldForApplicant, netmeter.KindReturnedToDiscom,
		netmeter.KindDocumentReady, netmeter.KindNote,
	} {
		out.Kinds = append(out.Kinds, kindInfo{Kind: kind, Label: kind.Label()})
	}
	s.store.Read(func(register *netmeter.Register) {
		out.Profiles = append(out.Profiles, register.Profiles...)
		out.Board = netmeter.Board(register, asOf)
	})
	out.Counts = netmeter.Summarise(out.Board)
	writeJSON(w, http.StatusOK, out)
}

type boardResponse struct {
	AsOf   netmeter.Date      `json:"asOf"`
	Board  []netmeter.Summary `json:"board"`
	Counts netmeter.Counts    `json:"counts"`
}

func (s *Server) handleBoard(w http.ResponseWriter, r *http.Request) {
	asOf, err := asOfParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	out := boardResponse{AsOf: asOf, Board: []netmeter.Summary{}}
	s.store.Read(func(register *netmeter.Register) {
		out.Board = netmeter.Board(register, asOf)
	})
	out.Counts = netmeter.Summarise(out.Board)
	writeJSON(w, http.StatusOK, out)
}

// historyEntry is one entry of the append-only history as the interface shows
// it: the entry exactly as recorded, plus whether a later correction has
// superseded it. Superseded entries are shown, not hidden — that is the point
// of an append-only record.
type historyEntry struct {
	netmeter.Event
	Superseded bool   `json:"superseded"`
	StageName  string `json:"stageName"`
	KindLabel  string `json:"kindLabel"`
}

type applicationResponse struct {
	AsOf        netmeter.Date        `json:"asOf"`
	Application netmeter.Application `json:"application"`
	Profile     netmeter.Profile     `json:"profile"`
	Summary     netmeter.Summary     `json:"summary"`
	History     []historyEntry       `json:"history"`
	Message     string               `json:"message"`
	Found       bool                 `json:"found"`
}

func (s *Server) handleApplication(w http.ResponseWriter, r *http.Request) {
	asOf, err := asOfParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("say which application with ?id="))
		return
	}

	var out applicationResponse
	var lookupErr error
	s.store.Read(func(register *netmeter.Register) {
		app, found := register.Application(id)
		if !found {
			lookupErr = fmt.Errorf("there is no application %q on the register", id)
			return
		}
		profile, found := register.Profile(app.Profile)
		if !found {
			// Loudly, not as an empty application: without the profile there
			// are no stages and no timelines, so there is no status at all.
			lookupErr = fmt.Errorf("application %s follows the profile %q, which is not on the register, so none of its stages or timelines can be resolved",
				app.Reference, app.Profile)
			return
		}
		superseded := app.Superseded()
		out = applicationResponse{
			AsOf: asOf, Application: app, Profile: profile, Found: true,
			Summary: netmeter.Status(app, profile, asOf),
			History: []historyEntry{},
		}
		for _, event := range app.History {
			name := event.Stage
			if stage, ok := profile.Stage(event.Stage); ok {
				name = stage.Name
			}
			out.History = append(out.History, historyEntry{
				Event: event, Superseded: superseded[event.Seq],
				StageName: name, KindLabel: event.Kind.Label(),
			})
		}
		out.Message = netmeter.StatusMessage(out.Summary, asOf)
	})
	if lookupErr != nil {
		writeError(w, http.StatusNotFound, lookupErr)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// handleTemplate serves the shape of a profile with every figure empty. It is
// a shape, not an example: a sample profile with realistic-looking timelines
// and fees would be copied and filed, and would be nobody's real licensee.
func (s *Server) handleTemplate(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="discom-profile-template.json"`)
	writeJSON(w, http.StatusOK, netmeter.BlankTemplate())
}

// summaryFor is the shared lookup behind both status exports.
func (s *Server) summaryFor(r *http.Request) (netmeter.Summary, netmeter.Date, error) {
	asOf, err := asOfParam(r)
	if err != nil {
		return netmeter.Summary{}, asOf, err
	}
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id == "" {
		return netmeter.Summary{}, asOf, fmt.Errorf("say which application with ?id=")
	}
	var summary netmeter.Summary
	var lookupErr error
	s.store.Read(func(register *netmeter.Register) {
		app, found := register.Application(id)
		if !found {
			lookupErr = fmt.Errorf("there is no application %q on the register", id)
			return
		}
		profile, found := register.Profile(app.Profile)
		if !found {
			lookupErr = fmt.Errorf("application %s follows the profile %q, which is not on the register: no status can be produced for it",
				app.Reference, app.Profile)
			return
		}
		summary = netmeter.Status(app, profile, asOf)
	})
	return summary, asOf, lookupErr
}

// handleStatusPage produces the self-contained snapshot the installer sends.
//
// The file name carries no customer identifier: not the name, not the consumer
// number, not the installer's own job reference. These files end up in mail
// folders and download directories, and a file name is the one part of a file
// that is visible without opening it.
func (s *Server) handleStatusPage(w http.ResponseWriter, r *http.Request) {
	summary, asOf, err := s.summaryFor(r)
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	page, err := netmeter.StatusPage(summary, asOf)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="net-metering-status-snapshot.html"`)
	_, _ = w.Write(page)
}

// handleStatusMessage produces the same position as a few lines of text, for
// an installer who would rather paste an update into a message. The tool sends
// nothing; the installer sends it from their own device.
func (s *Server) handleStatusMessage(w http.ResponseWriter, r *http.Request) {
	summary, asOf, err := s.summaryFor(r)
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = io.WriteString(w, netmeter.StatusMessage(summary, asOf))
}

// ---------- writes ----------

func (s *Server) handlePutProfile(w http.ResponseWriter, r *http.Request) {
	var in netmeter.Profile
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved netmeter.Profile
	if err := s.store.Write(func(register *netmeter.Register) error {
		var err error
		saved, err = register.PutProfile(in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteProfile(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	if name == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("say which profile with ?name="))
		return
	}
	if err := s.store.Write(func(register *netmeter.Register) error {
		return register.RemoveProfile(name)
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"removed": name})
}

func (s *Server) handleAddApplication(w http.ResponseWriter, r *http.Request) {
	var in netmeter.Application
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved netmeter.Application
	if err := s.store.Write(func(register *netmeter.Register) error {
		var err error
		saved, err = register.AddApplication(in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handlePutCustomer(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	var in netmeter.Customer
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved netmeter.Application
	if err := s.store.Write(func(register *netmeter.Register) error {
		var err error
		saved, err = register.SetCustomer(id, in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

// handleAppendEvent is the only way anything enters an application's history,
// and there is deliberately no counterpart that edits or removes one.
func (s *Server) handleAppendEvent(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	var in netmeter.Event
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved netmeter.Event
	if err := s.store.Write(func(register *netmeter.Register) error {
		var err error
		saved, err = register.Append(id, in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

// ---------- plumbing ----------

// asOfParam reads the day being asked about. The interface normally leaves it
// off and gets today, but it can be set to look back at where an application
// stood on the day a complaint was filed.
func asOfParam(r *http.Request) (netmeter.Date, error) {
	raw := r.URL.Query().Get("asOf")
	if strings.TrimSpace(raw) == "" {
		return netmeter.Today(), nil
	}
	parsed, err := netmeter.ParseDate(raw)
	if err != nil {
		return netmeter.Date{}, err
	}
	if parsed.Zero() {
		return netmeter.Today(), nil
	}
	return parsed, nil
}

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
