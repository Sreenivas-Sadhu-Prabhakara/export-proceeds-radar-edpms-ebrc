package main

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strings"

	"github.com/sreenivas-sadhu-prabhakara/export-proceeds-radar-edpms-ebrc/internal/radar"
)

// maxBodyBytes caps every request body. A CSV of a few thousand shipping
// bills is well inside it.
const maxBodyBytes = 4 << 20 // 4 MiB

// Server wires the local web interface and the JSON API over one Store.
// Everything is same-origin on the loopback address; nothing goes out.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux()}
	s.mux.Handle("GET /", http.FileServerFS(s.ui))

	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/radar", s.handleRadar)
	s.mux.HandleFunc("GET /api/suggest", s.handleSuggest)
	s.mux.HandleFunc("GET /api/radar.csv", s.handleRadarCSV)
	s.mux.HandleFunc("GET /api/bills.csv", s.handleBillsCSV)

	s.mux.HandleFunc("PUT /api/bill", s.handlePutBill)
	s.mux.HandleFunc("DELETE /api/bill", s.handleDeleteBill)
	s.mux.HandleFunc("PUT /api/remittance", s.handlePutRemittance)
	s.mux.HandleFunc("DELETE /api/remittance", s.handleDeleteRemittance)
	s.mux.HandleFunc("PUT /api/settings", s.handlePutSettings)
	s.mux.HandleFunc("POST /api/bills.csv", s.handleImportBills)
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	// A page in another tab can still send a simple POST to localhost. Every
	// write here needs a JSON or CSV body, but refuse a foreign Origin anyway.
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
			writeError(w, http.StatusForbidden, fmt.Errorf("requests from %s are not accepted", origin))
			return
		}
	}
	s.mux.ServeHTTP(w, r)
}

// ---------- reads ----------

type stateResponse struct {
	Today       radar.Date         `json:"today"`
	DataFile    string             `json:"dataFile"`
	Settings    radar.Settings     `json:"settings"`
	Bills       []radar.Bill       `json:"bills"`
	Remittances []remittanceView   `json:"remittances"`
	Defaults    defaults           `json:"defaults"`
	Buckets     []string           `json:"buckets"`
	DueDates    map[string]dueView `json:"dueDates"`
}

type remittanceView struct {
	radar.Remittance
	Unallocated radar.Amount `json:"unallocated"`
}

type dueView struct {
	Due       radar.Date `json:"due"`
	Basis     string     `json:"basis"`
	Unsettled bool       `json:"unsettled"`
}

type defaults struct {
	RealisationMonths    int   `json:"realisationMonths"`
	RealisationMonthsINR int   `json:"realisationMonthsINR"`
	Tiers                []int `json:"tiers"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	out := stateResponse{
		Today: radar.Today(), DataFile: s.store.Path(), Buckets: radar.Buckets,
		Defaults: defaults{radar.DefaultRealisationMonths, radar.DefaultRealisationMonthsINR, radar.DefaultTiers},
		DueDates: map[string]dueView{}, Remittances: []remittanceView{},
	}
	s.store.Read(func(reg *radar.Register) {
		out.Settings = reg.Settings
		out.Bills = append([]radar.Bill{}, reg.Bills...)
		for _, b := range reg.Bills {
			due, basis := reg.DueDate(b)
			out.DueDates[b.ID] = dueView{due, basis, reg.PeriodUnsettled(b)}
		}
		for _, rem := range reg.Remittances {
			out.Remittances = append(out.Remittances, remittanceView{rem, rem.Unallocated()})
		}
	})
	writeJSON(w, http.StatusOK, out)
}

type radarResponse struct {
	AsOf    radar.Date    `json:"asOf"`
	Rows    []radar.Row   `json:"rows"`
	Summary radar.Summary `json:"summary"`
	Nudges  []radar.Nudge `json:"nudges"`
}

func (s *Server) radar(r *http.Request) (radarResponse, error) {
	asOf, err := asOfParam(r)
	if err != nil {
		return radarResponse{}, err
	}
	out := radarResponse{AsOf: asOf}
	s.store.Read(func(reg *radar.Register) {
		out.Rows = reg.Radar(asOf)
		out.Summary = reg.Summarise(out.Rows, asOf)
		out.Nudges = reg.Nudges(out.Rows, asOf)
	})
	return out, nil
}

func (s *Server) handleRadar(w http.ResponseWriter, r *http.Request) {
	out, err := s.radar(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type suggestResponse struct {
	Allocations []radar.Allocation `json:"allocations"`
	Left        radar.Amount       `json:"left"`
}

func (s *Server) handleSuggest(w http.ResponseWriter, r *http.Request) {
	var out suggestResponse
	var err error
	s.store.Read(func(reg *radar.Register) {
		out.Allocations, out.Left, err = reg.Suggest(r.URL.Query().Get("remittance"))
	})
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleRadarCSV(w http.ResponseWriter, r *http.Request) {
	out, err := s.radar(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="export-proceeds-radar-%s.csv"`, out.AsOf))
	// The status line has gone with the first byte; a failed write can only stop.
	_ = radar.WriteRadarCSV(w, out.Rows)
}

func (s *Server) handleBillsCSV(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="shipping-bills.csv"`)
	s.store.Read(func(reg *radar.Register) { _ = radar.WriteBillsCSV(w, reg.Bills) })
}

// ---------- writes ----------

type putBillRequest struct {
	Bill       radar.Bill `json:"bill"`
	PreviousID string     `json:"previousId"`
}

func (s *Server) handlePutBill(w http.ResponseWriter, r *http.Request) {
	var in putBillRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved radar.Bill
	if err := s.store.Write(func(reg *radar.Register) (err error) {
		saved, err = reg.PutBill(in.Bill, in.PreviousID)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteBill(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if err := s.store.Write(func(reg *radar.Register) error { return reg.RemoveBill(id) }); err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"removed": id})
}

type putRemittanceRequest struct {
	Remittance radar.Remittance `json:"remittance"`
	PreviousID string           `json:"previousId"`
}

func (s *Server) handlePutRemittance(w http.ResponseWriter, r *http.Request) {
	var in putRemittanceRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved radar.Remittance
	if err := s.store.Write(func(reg *radar.Register) (err error) {
		saved, err = reg.PutRemittance(in.Remittance, in.PreviousID)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, remittanceView{saved, saved.Unallocated()})
}

func (s *Server) handleDeleteRemittance(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if err := s.store.Write(func(reg *radar.Register) error { return reg.RemoveRemittance(id) }); err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"removed": id})
}

func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var in radar.Settings
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	in.Exporter = strings.TrimSpace(in.Exporter)
	in.IEC = strings.ToUpper(strings.TrimSpace(in.IEC))
	if err := radar.ValidateSettings(in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(reg *radar.Register) error {
		reg.Settings = in
		reg.Normalise()
		return nil
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.handleState(w, r)
}

type importResponse struct {
	Read     int      `json:"read"`
	Bills    int      `json:"bills"`
	Warnings []string `json:"warnings"`
}

func (s *Server) handleImportBills(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, fmt.Errorf("that file is too large to import: %w", err))
		return
	}
	bills, warnings, err := radar.ReadBillsCSV(strings.NewReader(string(body)))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	more, err := s.store.MergeBills(bills)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	out := importResponse{Read: len(bills), Warnings: append(warnings, more...)}
	s.store.Read(func(reg *radar.Register) { out.Bills = len(reg.Bills) })
	writeJSON(w, http.StatusOK, out)
}

// ---------- plumbing ----------

func asOfParam(r *http.Request) (radar.Date, error) {
	parsed, err := radar.ParseDate(r.URL.Query().Get("asOf"))
	if err != nil {
		return radar.Date{}, err
	}
	if parsed.Zero() {
		return radar.Today(), nil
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
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
