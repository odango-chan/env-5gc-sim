package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/odango-chan/ca-5gc-sim/internal/app"
	"github.com/odango-chan/ca-5gc-sim/internal/contract"
	"github.com/odango-chan/ca-5gc-sim/internal/identitymcp"
)

type Server struct {
	app             *app.App
	mux             *http.ServeMux
	identityLookup  http.Handler
	identityControl http.Handler
}

func New(a *app.App) *Server {
	s := &Server{
		app:             a,
		mux:             http.NewServeMux(),
		identityLookup:  identitymcp.NewProviderHandler(a.IdentityDirectory()),
		identityControl: identitymcp.NewControlHandler(a.IdentityDirectory()),
	}
	s.routes()
	return s
}
func (s *Server) Handler() http.Handler { return s.mux }
func (s *Server) routes() {
	s.mux.HandleFunc("GET /identity", s.identity)
	s.mux.HandleFunc("GET /healthz", s.health)
	s.mux.HandleFunc("GET /v1/world", s.world)
	s.mux.HandleFunc("POST /v1/facts/read", s.factRead)
	s.mux.HandleFunc("POST /v1/operations", s.operation)
	s.mux.HandleFunc("POST /internal/v1/world/reset", s.reset)
	s.mux.HandleFunc("POST /internal/fabric/delivery", s.fabricDelivery)
	s.mux.Handle("/provider/mcp/identity", s.identityLookup)
	s.mux.Handle("/internal/mcp/identity-control", s.identityControl)
}
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func strictDecode(r *http.Request, v any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return errors.New("trailing JSON document")
		}
		return err
	}
	return nil
}
func (s *Server) identity(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.app.Identity())
}
func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	h := s.app.Health()
	status := http.StatusServiceUnavailable
	if h.Spec.Ready {
		status = http.StatusOK
	}
	writeJSON(w, status, h)
}
func (s *Server) world(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.app.World())
}
func (s *Server) factRead(w http.ResponseWriter, r *http.Request) {
	if !s.app.Ready() {
		writeJSON(w, http.StatusServiceUnavailable, s.app.ProcessError("SERVICE_NOT_READY", "required owner bindings are not ready"))
		return
	}
	var req contract.FactReadRequest
	if err := strictDecode(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, s.app.ProcessError("MALFORMED_REQUEST", err.Error()))
		return
	}
	res, ae := s.app.Read(r.Context(), req)
	if ae != nil {
		writeJSON(w, acceptanceStatus(ae.Spec.Code), ae)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
func (s *Server) operation(w http.ResponseWriter, r *http.Request) {
	var req contract.OperationRequest
	if err := strictDecode(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, s.app.ProcessError("MALFORMED_REQUEST", err.Error()))
		return
	}
	ctx := context.WithoutCancel(r.Context())
	res, ae, pe := s.app.Execute(ctx, req)
	if pe != nil {
		writeJSON(w, http.StatusServiceUnavailable, *pe)
		return
	}
	if ae != nil {
		writeJSON(w, acceptanceStatus(ae.Spec.Code), ae)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
func (s *Server) fabricDelivery(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, s.app.ProcessError("MALFORMED_REQUEST", err.Error()))
		return
	}
	ack, err := s.app.HandleFabricDelivery(context.WithoutCancel(r.Context()), raw)
	if err != nil {
		writeJSON(w, http.StatusConflict, s.app.ProcessError("BINDING_UNAVAILABLE", err.Error()))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(ack)
}

func (s *Server) reset(w http.ResponseWriter, r *http.Request) {
	var req contract.WorldResetRequest
	if err := strictDecode(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, s.app.ProcessError("MALFORMED_REQUEST", err.Error()))
		return
	}
	res, pe := s.app.Reset(context.WithoutCancel(r.Context()), req)
	if pe != nil {
		writeJSON(w, processStatus(pe.Spec.Code), *pe)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
func acceptanceStatus(code string) int {
	switch code {
	case "WORLD_NOT_FOUND":
		return http.StatusNotFound
	case "WORLD_GENERATION_MISMATCH", "EXPECTED_REVISION_MISMATCH":
		return http.StatusConflict
	default:
		return http.StatusBadRequest
	}
}
func processStatus(code string) int {
	switch code {
	case "WORLD_REF_MISMATCH", "WORLD_GENERATION_MISMATCH", "RESET_BUSY":
		return http.StatusConflict
	case "SERVICE_NOT_READY", "SERVICE_DRAINING", "BINDING_UNAVAILABLE":
		return http.StatusServiceUnavailable
	default:
		return http.StatusBadRequest
	}
}
