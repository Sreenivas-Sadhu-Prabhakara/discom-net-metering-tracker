package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sreenivas-sadhu-prabhakara/discom-net-metering-tracker/internal/netmeter"
)

func testServer(t *testing.T) *Server {
	t.Helper()
	store, err := OpenStore(filepath.Join(t.TempDir(), "data.json"))
	if err != nil {
		t.Fatalf("opening the store: %v", err)
	}
	return NewServer(store, os.DirFS("web"))
}

func call(t *testing.T, s *Server, method, path string, body any) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = strings.NewReader(string(raw))
	}
	request := httptest.NewRequest(method, path, reader)
	recorder := httptest.NewRecorder()
	s.ServeHTTP(recorder, request)

	decoded := map[string]any{}
	if strings.HasPrefix(recorder.Header().Get("Content-Type"), "application/json") {
		if err := json.Unmarshal(recorder.Body.Bytes(), &decoded); err != nil {
			t.Fatalf("%s %s returned unreadable JSON: %v", method, path, err)
		}
	}
	return recorder, decoded
}

// TestStartsEmpty: no DISCOM profile is seeded, ever. An installer opening the
// tool for the first time sees an empty register and is told to enter their
// own licensee's procedure.
func TestStartsEmpty(t *testing.T) {
	s := testServer(t)
	recorder, state := call(t, s, "GET", "/api/state", nil)
	if recorder.Code != http.StatusOK {
		t.Fatalf("GET /api/state = %d", recorder.Code)
	}
	if profiles, _ := state["profiles"].([]any); len(profiles) != 0 {
		t.Errorf("the tool shipped with %d profiles; it must ship with none", len(profiles))
	}
	if board, _ := state["board"].([]any); len(board) != 0 {
		t.Errorf("the tool shipped with %d applications", len(board))
	}
	if state["dataFile"] == "" {
		t.Error("the state does not say where the data file is")
	}
}

// TestProfileTemplateHasNoFigures: the downloadable shape must stay a shape.
func TestProfileTemplateHasNoFigures(t *testing.T) {
	s := testServer(t)
	recorder, _ := call(t, s, "GET", "/api/profile-template.json", nil)
	if recorder.Code != http.StatusOK {
		t.Fatalf("GET /api/profile-template.json = %d", recorder.Code)
	}
	if !strings.Contains(recorder.Header().Get("Content-Disposition"), "discom-profile-template.json") {
		t.Errorf("the template is not offered as a download: %q", recorder.Header().Get("Content-Disposition"))
	}

	var template netmeter.Profile
	if err := json.Unmarshal(recorder.Body.Bytes(), &template); err != nil {
		t.Fatal(err)
	}
	if len(template.Figures()) != 0 {
		t.Errorf("the template carries %d figures", len(template.Figures()))
	}
	if template.Name != "" {
		t.Errorf("the template names %q as a DISCOM", template.Name)
	}
}

// TestFullFlow drives the API the way the interface does, and checks the one
// thing that matters at the end: the clock ran against the DISCOM for its own
// days only.
func TestFullFlow(t *testing.T) {
	s := testServer(t)

	profile := netmeter.Profile{
		Name: "Test Licensee", State: "Test State", Source: "the test's own fixture",
		Stages: []netmeter.StageSpec{
			{Key: "feasibility", Name: "Feasibility study", StartsWith: netmeter.PartyDiscom,
				SLADays: slaDays(15), SLASource: "fixture", SLAConfirmed: true,
				Documents: []string{"Application form"}},
			{Key: "meter", Name: "Meter installation", StartsWith: netmeter.PartyDiscom},
		},
	}
	if recorder, out := call(t, s, "PUT", "/api/profile", profile); recorder.Code != http.StatusOK {
		t.Fatalf("PUT /api/profile = %d: %v", recorder.Code, out)
	}

	recorder, created := call(t, s, "POST", "/api/application", map[string]any{
		"reference": "JOB-7", "profile": "Test Licensee",
		"customer": map[string]any{"name": "Test Applicant", "consumerNumber": "TEST-1", "phone": "919999999999", "capacityWp": 5400},
	})
	if recorder.Code != http.StatusOK {
		t.Fatalf("POST /api/application = %d: %v", recorder.Code, created)
	}
	id, _ := created["id"].(string)
	if id == "" {
		t.Fatal("the new application came back with no identifier")
	}

	for _, event := range []map[string]any{
		{"kind": "stage-started", "stage": "feasibility", "occurredOn": "2026-01-05"},
		{"kind": "held-for-applicant", "stage": "feasibility", "occurredOn": "2026-01-10", "document": "Structural stability certificate"},
	} {
		if recorder, out := call(t, s, "POST", "/api/event?id="+id, event); recorder.Code != http.StatusOK {
			t.Fatalf("POST /api/event %v = %d: %v", event["kind"], recorder.Code, out)
		}
	}

	recorder, out := call(t, s, "GET", "/api/application?id="+id+"&asOf=2026-02-04", nil)
	if recorder.Code != http.StatusOK {
		t.Fatalf("GET /api/application = %d: %v", recorder.Code, out)
	}
	summary, _ := out["summary"].(map[string]any)
	if summary["discomDays"] != float64(5) || summary["applicantDays"] != float64(25) {
		t.Fatalf("the clock split is %v/%v, want 5 DISCOM days and 25 applicant days",
			summary["discomDays"], summary["applicantDays"])
	}
	if summary["breaches"] != float64(0) {
		t.Errorf("a wait on the applicant was counted as a DISCOM breach: %v", summary["breaches"])
	}
	if summary["noSla"] != float64(0) {
		// The meter stage has no SLA but has not been reached, so it is "not
		// reached" rather than "no SLA set".
		t.Errorf("noSla = %v for a stage that has not been reached", summary["noSla"])
	}
	if message, _ := out["message"].(string); !strings.Contains(message, "not a live status") {
		t.Errorf("the prepared message does not disclaim being live: %q", message)
	}
	if history, _ := out["history"].([]any); len(history) != 2 {
		t.Errorf("history has %d entries", len(history))
	}
}

// TestStatusExportCarriesNoIdentifierInItsName: these files land in mail
// folders and download directories, where the file name is the part you can
// read without opening it.
func TestStatusExportCarriesNoIdentifierInItsName(t *testing.T) {
	s := testServer(t)
	seedOne(t, s)

	recorder := httptest.NewRecorder()
	s.ServeHTTP(recorder, httptest.NewRequest("GET", "/api/status.html?id=a1&asOf=2026-02-04", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("GET /api/status.html = %d: %s", recorder.Code, recorder.Body.String())
	}
	disposition := recorder.Header().Get("Content-Disposition")
	for _, identifier := range []string{"JOB-7", "Test Applicant", "TEST-1", "a1", "919999999999"} {
		if strings.Contains(disposition, identifier) {
			t.Errorf("the file name leaks %q: %s", identifier, disposition)
		}
	}
	if !strings.Contains(disposition, "net-metering-status-snapshot.html") {
		t.Errorf("unexpected file name: %s", disposition)
	}
	body := recorder.Body.String()
	if !strings.Contains(body, "snapshot, not a live page") {
		t.Error("the exported page does not say it is a snapshot")
	}
	if !strings.Contains(body, "Test Applicant") {
		t.Error("the exported page does not name the applicant it is for")
	}
}

// TestFailuresAreLoud: every way of asking for something that is not there
// must produce an error, never an empty success that reads as "nothing wrong".
func TestFailuresAreLoud(t *testing.T) {
	s := testServer(t)
	seedOne(t, s)

	cases := []struct {
		method, path string
		body         any
		wantStatus   int
		wantIn       string
	}{
		{"GET", "/api/application?id=a99", nil, http.StatusNotFound, "no application"},
		{"GET", "/api/application", nil, http.StatusBadRequest, "say which application"},
		{"GET", "/api/status.html?id=a99", nil, http.StatusNotFound, "no application"},
		{"GET", "/api/status.txt?id=a99", nil, http.StatusNotFound, "no application"},
		{"GET", "/api/board?asOf=yesterday", nil, http.StatusBadRequest, "is not a date"},
		{"POST", "/api/event?id=a1", map[string]any{"kind": "stage-started", "stage": "nope", "occurredOn": "2026-01-05"}, http.StatusBadRequest, "not a stage in"},
		{"POST", "/api/event?id=a1", map[string]any{"kind": "stage-started", "stage": "feasibility", "occurredOn": "2026-01-05", "magic": true}, http.StatusBadRequest, "could not read the request"},
		{"POST", "/api/application", map[string]any{"reference": "X", "profile": "Nobody"}, http.StatusBadRequest, "no DISCOM profile called"},
		{"DELETE", "/api/profile?name=Test+Licensee", nil, http.StatusBadRequest, "cannot be removed"},
		{"DELETE", "/api/profile", nil, http.StatusBadRequest, "say which profile"},
		{"PUT", "/api/customer?id=a99", map[string]any{"name": "X"}, http.StatusBadRequest, "no application"},
	}

	for _, tc := range cases {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			recorder, out := call(t, s, tc.method, tc.path, tc.body)
			if recorder.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body %s)", recorder.Code, tc.wantStatus, recorder.Body.String())
			}
			message, _ := out["error"].(string)
			if !strings.Contains(message, tc.wantIn) {
				t.Errorf("error was %q, want it to mention %q", message, tc.wantIn)
			}
		})
	}
}

// TestNoHistoryEditingRoute: there is no route that edits or deletes an entry,
// and the ones that exist refuse the methods that would imply there is.
func TestNoHistoryEditingRoute(t *testing.T) {
	s := testServer(t)
	seedOne(t, s)

	for _, method := range []string{"PUT", "DELETE", "PATCH"} {
		recorder := httptest.NewRecorder()
		s.ServeHTTP(recorder, httptest.NewRequest(method, "/api/event?id=a1", strings.NewReader("{}")))
		if recorder.Code == http.StatusOK {
			t.Errorf("%s /api/event succeeded; the history must be append-only", method)
		}
	}
}

// TestHeadersAndStaticUI.
func TestHeadersAndStaticUI(t *testing.T) {
	s := testServer(t)
	recorder := httptest.NewRecorder()
	s.ServeHTTP(recorder, httptest.NewRequest("GET", "/", nil))

	if recorder.Code != http.StatusOK {
		t.Fatalf("GET / = %d", recorder.Code)
	}
	if recorder.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Error("the nosniff header is missing")
	}
	if recorder.Header().Get("Cache-Control") != "no-store" {
		t.Error("a page holding a customer list is cacheable")
	}
	body := recorder.Body.String()
	if !strings.Contains(body, "Content-Security-Policy") || strings.Contains(body, "http://") {
		t.Error("the interface does not carry a policy, or references an outside origin")
	}
}

// TestStoreRoundTripAndAtomicity.
func TestStoreRoundTripAndAtomicity(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "data.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("opening the tool created a data file before anything was saved")
	}

	if err := store.Write(func(r *netmeter.Register) error {
		_, err := r.PutProfile(netmeter.Profile{Name: "L", Stages: []netmeter.StageSpec{{Name: "A"}}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Errorf("the data file holding customers' details is mode %o, want 600", mode)
	}

	reopened, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	var count int
	reopened.Read(func(r *netmeter.Register) { count = len(r.Profiles) })
	if count != 1 {
		t.Errorf("the reopened store has %d profiles, want 1", count)
	}

	// A write that fails leaves the file as it was.
	before, _ := os.ReadFile(path)
	if err := store.Write(func(r *netmeter.Register) error {
		_, err := r.PutProfile(netmeter.Profile{Name: ""})
		return err
	}); err == nil {
		t.Error("an invalid profile was saved")
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Error("a refused write changed the data file")
	}

	// A corrupt file must stop the tool rather than start it empty: an empty
	// register would look like an installer with no pending connections.
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(path); err == nil {
		t.Error("a corrupt data file opened as an empty register")
	}
}

func slaDays(n int) *int { return &n }

func seedOne(t *testing.T, s *Server) {
	t.Helper()
	profile := netmeter.Profile{
		Name: "Test Licensee", Source: "the test's own fixture",
		Stages: []netmeter.StageSpec{
			{Key: "feasibility", Name: "Feasibility study", StartsWith: netmeter.PartyDiscom,
				SLADays: slaDays(15), SLASource: "fixture", SLAConfirmed: true},
		},
	}
	if recorder, out := call(t, s, "PUT", "/api/profile", profile); recorder.Code != http.StatusOK {
		t.Fatalf("seeding the profile: %d %v", recorder.Code, out)
	}
	if recorder, out := call(t, s, "POST", "/api/application", map[string]any{
		"reference": "JOB-7", "profile": "Test Licensee",
		"customer": map[string]any{"name": "Test Applicant", "consumerNumber": "TEST-1", "phone": "919999999999", "capacityWp": 5400},
	}); recorder.Code != http.StatusOK {
		t.Fatalf("seeding the application: %d %v", recorder.Code, out)
	}
	if recorder, out := call(t, s, "POST", "/api/event?id=a1", map[string]any{
		"kind": "stage-started", "stage": "feasibility", "occurredOn": "2026-01-05",
	}); recorder.Code != http.StatusOK {
		t.Fatalf("seeding the first entry: %d %v", recorder.Code, out)
	}
}
