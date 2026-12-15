package main

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sreenivas-sadhu-prabhakara/export-proceeds-radar-edpms-ebrc/internal/radar"
)

func newTestServer(t *testing.T) (*httptest.Server, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "radar-data.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	ui, err := fs.Sub(webFiles, "web")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(NewServer(store, ui))
	t.Cleanup(srv.Close)
	return srv, path
}

func call(t *testing.T, srv *httptest.Server, method, path, body string, out any) int {
	t.Helper()
	req, err := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if out != nil {
		if err := json.NewDecoder(res.Body).Decode(out); err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
	}
	return res.StatusCode
}

func TestEndToEnd(t *testing.T) {
	srv, path := newTestServer(t)

	if code := call(t, srv, "GET", "/", "", nil); code != 200 {
		t.Fatalf("index: %d", code)
	}

	bill := `{"bill":{"port":"INNSA1","number":"7001234","date":"2026-01-15","buyer":"Acme GmbH","currency":"EUR","value":"12000.00"}}`
	var saved map[string]any
	if code := call(t, srv, "PUT", "/api/bill", bill, &saved); code != 200 || saved["id"] != "INNSA1/7001234" {
		t.Fatalf("put bill %d %v", code, saved)
	}
	var errOut map[string]string
	if code := call(t, srv, "PUT", "/api/bill", `{"bill":{"port":"INNSA1","number":"x","date":"2026-02-30","currency":"EUR","value":"1"}}`, &errOut); code != 400 || errOut["error"] == "" {
		t.Fatalf("bad date accepted: %d %v", code, errOut)
	}
	if code := call(t, srv, "PUT", "/api/bill", `{"bill":{"port":"INNSA1","number":"y","date":"2026-02-01","currency":"EUR","value":0.5}}`, &errOut); code != 400 {
		t.Fatalf("float amount accepted: %d", code)
	}

	rem := `{"remittance":{"id":"IRM001","date":"2026-05-02","remitter":"Acme GmbH","currency":"EUR","amount":"5000","allocations":[]}}`
	if code := call(t, srv, "PUT", "/api/remittance", rem, nil); code != 200 {
		t.Fatalf("put remittance %d", code)
	}
	var sug struct {
		Allocations []struct {
			BillID string `json:"billId"`
			Amount string `json:"amount"`
		} `json:"allocations"`
		Left string `json:"left"`
	}
	if code := call(t, srv, "GET", "/api/suggest?remittance=IRM001", "", &sug); code != 200 || len(sug.Allocations) != 1 || sug.Allocations[0].Amount != "5000.00" || sug.Left != "0.00" {
		t.Fatalf("suggest %d %+v", code, sug)
	}
	mapped := `{"remittance":{"id":"IRM001","date":"2026-05-02","remitter":"Acme GmbH","currency":"EUR","amount":"5000","allocations":[{"billId":"INNSA1/7001234","amount":"5000.00"}]}}`
	if code := call(t, srv, "PUT", "/api/remittance", mapped, nil); code != 200 {
		t.Fatalf("map %d", code)
	}

	var view struct {
		Rows []struct {
			Stage           string `json:"stage"`
			DueDate         string `json:"dueDate"`
			Outstanding     string `json:"outstanding"`
			Percent         int    `json:"percent"`
			PeriodUnsettled bool   `json:"periodUnsettled"`
		} `json:"rows"`
		Summary struct {
			Counts    map[string]int `json:"counts"`
			Exposures []struct {
				Currency string `json:"currency"`
				Overdue  string `json:"overdue"`
			} `json:"exposures"`
		} `json:"summary"`
		Nudges []struct {
			Level string `json:"level"`
		} `json:"nudges"`
	}
	if code := call(t, srv, "GET", "/api/radar?asOf=2026-10-20", "", &view); code != 200 {
		t.Fatalf("radar %d", code)
	}
	if len(view.Rows) != 1 || view.Rows[0].Stage != "overdue" || view.Rows[0].DueDate != "2026-10-15" ||
		view.Rows[0].Outstanding != "7000.00" || view.Rows[0].Percent != 41 || !view.Rows[0].PeriodUnsettled {
		t.Fatalf("rows %+v", view.Rows)
	}
	if view.Summary.Counts["overdue"] != 1 || view.Summary.Exposures[0].Overdue != "7000.00" || view.Nudges[0].Level != "red" {
		t.Fatalf("summary %+v nudges %+v", view.Summary, view.Nudges)
	}
	if code := call(t, srv, "GET", "/api/radar?asOf=31-12-2026", "", &errOut); code != 400 {
		t.Fatalf("bad asOf %d", code)
	}

	// Guards come back as conflicts, not silent deletes.
	if code := call(t, srv, "DELETE", "/api/bill?id=INNSA1/7001234", "", &errOut); code != 409 {
		t.Fatalf("delete mapped bill %d", code)
	}

	// Settings: refused when silly, applied when sane.
	if code := call(t, srv, "PUT", "/api/settings", `{"exporter":"A","iec":"","realisationMonths":0,"realisationMonthsINR":12,"tiers":[30]}`, &errOut); code != 400 {
		t.Fatalf("bad settings %d", code)
	}
	var state struct {
		Settings struct {
			RealisationMonths    int   `json:"realisationMonths"`
			RealisationMonthsINR int   `json:"realisationMonthsINR"`
			Tiers                []int `json:"tiers"`
		} `json:"settings"`
		DueDates map[string]struct {
			Due       string `json:"due"`
			Unsettled bool   `json:"unsettled"`
		} `json:"dueDates"`
		Remittances []struct {
			Unallocated string `json:"unallocated"`
		} `json:"remittances"`
	}
	if code := call(t, srv, "PUT", "/api/settings", `{"exporter":"A","iec":"ab12345678","realisationMonths":15,"realisationMonthsINR":18,"tiers":[7,60]}`, &state); code != 200 {
		t.Fatalf("settings %d", code)
	}
	if state.Settings.RealisationMonths != 15 || state.Settings.RealisationMonthsINR != 18 || state.Settings.Tiers[0] != 60 ||
		state.DueDates["INNSA1/7001234"].Due != "2027-04-15" || state.Remittances[0].Unallocated != "0.00" {
		t.Fatalf("state %+v", state)
	}
	// Exported 2026-01-15, inside the window where RBI changed the general
	// period and changed it back: the client is told the date is unconfirmed.
	if !state.DueDates["INNSA1/7001234"].Unsettled {
		t.Error("the unconfirmed period must reach the client")
	}

	// CSV import merges, with per-line warnings.
	csv := "port,number,date,currency,value,buyer\nINMAA1,55,2026-03-01,USD,900.50,Zed\nINMAA1,56,2026-03-01,USD,abc,Zed\n"
	var imp struct {
		Read     int      `json:"read"`
		Bills    int      `json:"bills"`
		Warnings []string `json:"warnings"`
	}
	if code := call(t, srv, "POST", "/api/bills.csv", csv, &imp); code != 200 || imp.Read != 1 || imp.Bills != 2 || len(imp.Warnings) != 1 {
		t.Fatalf("import %d %+v", code, imp)
	}
	res, err := srv.Client().Get(srv.URL + "/api/radar.csv?asOf=2026-10-20")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.Header.Get("Content-Type") != "text/csv; charset=utf-8" || !strings.Contains(res.Header.Get("Content-Disposition"), "2026-10-20") {
		t.Fatalf("csv headers %v", res.Header)
	}

	// The data file exists, owner-only, and reloads to the same register.
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("data file mode %v", info.Mode().Perm())
	}
	again, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	again.Read(func(r *radar.Register) { n = len(r.Bills) + len(r.Remittances) })
	if n != 3 {
		t.Errorf("reloaded %d records", n)
	}
}

func TestForeignOriginRefused(t *testing.T) {
	srv, _ := newTestServer(t)
	req, _ := http.NewRequest("PUT", srv.URL+"/api/settings", strings.NewReader(`{}`))
	req.Header.Set("Origin", "https://evil.example")
	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("got %d", res.StatusCode)
	}
}

func TestOpenStoreRejectsCorruptFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(path); err == nil {
		t.Fatal("corrupt file opened")
	}
	empty := filepath.Join(t.TempDir(), "none.json")
	if _, err := OpenStore(empty); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(empty); !os.IsNotExist(err) {
		t.Error("opening created the file")
	}
}
