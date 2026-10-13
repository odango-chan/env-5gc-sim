package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/odango-chan/env-5gc-sim/internal/app"
	"github.com/odango-chan/env-5gc-sim/internal/contract"
	"github.com/odango-chan/env-5gc-sim/internal/observability"
)

type Server struct {
	app *app.App
	mux *http.ServeMux
}

type managedDrainRequest struct {
	APIVersion      string `json:"apiVersion"`
	Kind            string `json:"kind"`
	ContractVersion string `json:"contractVersion"`
	Spec            struct {
		OperationID                string `json:"operationId"`
		ExpectedProcessInstanceRef string `json:"expectedProcessInstanceRef"`
	} `json:"spec"`
}

func New(a *app.App) *Server {
	s := &Server{
		app: a,
		mux: http.NewServeMux(),
	}
	s.routes()
	return s
}
func (s *Server) Handler() http.Handler { return s.mux }
func (s *Server) routes() {
	s.mux.HandleFunc("GET /identity", s.identity)
	s.mux.HandleFunc("GET /healthz", s.health)
	s.mux.HandleFunc("GET /management/v1/identity", s.managedIdentity)
	s.mux.HandleFunc("GET /management/v1/healthz", s.managedHealth)
	s.mux.HandleFunc("GET /management/v1/readyz", s.managedReady)
	s.mux.HandleFunc("POST /management/v1/drain", s.managedDrain)
	s.mux.HandleFunc("GET /management/v1/operations/{operationId}", s.managedOperation)
	s.mux.HandleFunc("GET /v1/world", s.world)
	s.mux.HandleFunc("POST /v1/facts/read", s.factRead)
	s.mux.HandleFunc("POST /v1/operations", s.operation)
	s.mux.HandleFunc("POST /internal/v1/world/reset", s.reset)
	s.mux.HandleFunc("POST /internal/fabric/delivery", s.fabricDelivery)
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
	s.emit(observability.Event{Level: observability.Debug, Subject: observability.Subject{System: true}, Layer: observability.LayerAPI, Direction: observability.Ingress, Name: "GET /identity"})
	writeJSON(w, http.StatusOK, s.app.Identity())
}
func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	s.emit(observability.Event{Level: observability.Debug, Subject: observability.Subject{System: true}, Layer: observability.LayerAPI, Direction: observability.Ingress, Name: "GET /healthz"})
	h := s.app.Health()
	status := http.StatusServiceUnavailable
	if h.Spec.Ready {
		status = http.StatusOK
	}
	writeJSON(w, status, h)
}

func (s *Server) managedIdentity(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.app.ManagedNodeIdentity())
}

func (s *Server) managedHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.app.ManagedNodeHealth())
}

func (s *Server) managedReady(w http.ResponseWriter, r *http.Request) {
	status := http.StatusServiceUnavailable
	if s.app.ManagedReady() {
		status = http.StatusOK
	}
	writeJSON(w, status, s.app.ManagedNodeReadiness())
}

func writeManagedNodeError(w http.ResponseWriter, status int, code, summary string) {
	writeJSON(w, status, map[string]any{
		"apiVersion":      "sandbox.control/v1alpha1",
		"kind":            "ManagedNodeError",
		"contractVersion": "managed-node.drain/v1",
		"spec": map[string]any{
			"code":    code,
			"summary": summary,
		},
	})
}

func (s *Server) managedDrain(w http.ResponseWriter, r *http.Request) {
	var req managedDrainRequest
	if err := strictDecode(r, &req); err != nil {
		writeManagedNodeError(w, http.StatusBadRequest, "MALFORMED_REQUEST", err.Error())
		return
	}
	if req.APIVersion != "sandbox.control/v1alpha1" ||
		req.Kind != "ManagedNodeDrainRequest" ||
		req.ContractVersion != "managed-node.drain/v1" ||
		req.Spec.OperationID == "" ||
		req.Spec.ExpectedProcessInstanceRef == "" {
		writeManagedNodeError(w, http.StatusBadRequest, "MALFORMED_REQUEST", "invalid ManagedNodeDrainRequest")
		return
	}
	op, code := s.app.BeginManagedDrain(req.Spec.OperationID, req.Spec.ExpectedProcessInstanceRef)
	if code != "" {
		status := http.StatusBadRequest
		if code == "PROCESS_INSTANCE_MISMATCH" || code == "OPERATION_CONFLICT" {
			status = http.StatusConflict
		}
		writeManagedNodeError(w, status, code, code)
		return
	}
	writeJSON(w, http.StatusAccepted, op)
}

func (s *Server) managedOperation(w http.ResponseWriter, r *http.Request) {
	op, ok := s.app.ManagedDrainOperation(r.PathValue("operationId"))
	if !ok {
		writeManagedNodeError(w, http.StatusNotFound, "OPERATION_NOT_FOUND", "operation not found")
		return
	}
	writeJSON(w, http.StatusOK, op)
}
func (s *Server) world(w http.ResponseWriter, r *http.Request) {
	s.emit(observability.Event{Level: observability.Debug, Subject: observability.Subject{System: true}, Layer: observability.LayerAPI, Direction: observability.Ingress, Name: "GET /v1/world"})
	writeJSON(w, http.StatusOK, s.app.World())
}
func (s *Server) factRead(w http.ResponseWriter, r *http.Request) {
	if !s.app.ManagedReady() {
		code := "SERVICE_NOT_READY"
		summary := "required owner bindings are not ready"
		if s.app.ManagementDraining() {
			code = "SERVICE_DRAINING"
			summary = "managed-node drain has closed fact admission"
		}
		writeJSON(w, http.StatusServiceUnavailable, s.app.ProcessError(code, summary))
		return
	}
	var req contract.FactReadRequest
	if err := strictDecode(r, &req); err != nil {
		s.emit(observability.Event{Level: observability.Debug, Subject: observability.Subject{System: true}, Layer: observability.LayerAPI, Direction: observability.Ingress, Name: "POST /v1/facts/read", Fields: observability.Fields("reason", "MALFORMED_REQUEST")})
		writeJSON(w, http.StatusBadRequest, s.app.ProcessError("MALFORMED_REQUEST", err.Error()))
		return
	}
	s.emit(observability.Event{Level: observability.Debug, Subject: observability.ForSubject(req.Spec.SubjectRef), Layer: observability.LayerAPI, Direction: observability.Ingress, Name: req.Spec.FactSemantic})
	started := time.Now()
	res, ae := s.app.Read(r.Context(), req)
	if ae != nil {
		s.emit(factReadTerminal(req, "REJECTED", ae.Spec.Code, "", started))
		writeJSON(w, acceptanceStatus(ae.Spec.Code), ae)
		return
	}
	s.emit(factReadTerminal(req, res.Spec.Resolution, res.Spec.ReasonCode, res.Spec.EvaluatedWorldRevision, started))
	writeJSON(w, http.StatusOK, res)
}

func factReadTerminal(req contract.FactReadRequest, resolution, reason, revision string, started time.Time) observability.Event {
	fields := observability.Fields("factSemantic", req.Spec.FactSemantic, "resolution", resolution, "duration", time.Since(started).String())
	if req.Spec.SubjectRef.SUPI != "" {
		fields = append(fields, observability.Field{Key: "supi", Value: req.Spec.SubjectRef.SUPI})
	}
	if req.Spec.SubjectRef.PDUSessionID > 0 {
		key := "pdu"
		if req.Spec.FactSemantic == "PDU_SESSION_ACTIVITY" {
			key = "pduSessionId"
		}
		fields = append(fields, observability.Field{Key: key, Value: strconv.Itoa(req.Spec.SubjectRef.PDUSessionID)})
	}
	if revision != "" {
		fields = append(fields, observability.Field{Key: "rev", Value: revision})
	}
	if reason != "" {
		fields = append(fields, observability.Field{Key: "reason", Value: reason})
	}
	direction := observability.Egress
	if resolution == "REJECTED" || resolution == "UNAVAILABLE" || resolution == "INDETERMINATE" {
		direction = observability.Notice
	}
	level := observability.Debug
	if req.Spec.FactSemantic == "PDU_SESSION_ACTIVITY" {
		level = observability.Info
	}
	return observability.Event{Level: level, Subject: observability.ForSubject(req.Spec.SubjectRef), Layer: observability.LayerAPI, Direction: direction, Name: req.Spec.FactSemantic, Fields: fields}
}
func (s *Server) operation(w http.ResponseWriter, r *http.Request) {
	var req contract.OperationRequest
	if err := strictDecode(r, &req); err != nil {
		s.emit(observability.Event{Level: observability.Info, Subject: observability.Subject{System: true}, Layer: observability.LayerAPI, Direction: observability.Notice, Name: "POST /v1/operations", Fields: observability.Fields("reason", "MALFORMED_REQUEST")})
		writeJSON(w, http.StatusBadRequest, s.app.ProcessError("MALFORMED_REQUEST", err.Error()))
		return
	}
	s.emit(observability.Event{Level: observability.Info, Subject: observability.ForOperation(req), Layer: observability.LayerAPI, Direction: observability.Ingress, Name: req.Spec.OperationSemantic, Fields: operationFields(req)})
	ctx := context.WithoutCancel(r.Context())
	res, ae, pe := s.app.Execute(ctx, req)
	if pe != nil {
		s.emit(apiTerminal(req, "REJECTED", pe.Spec.Code, ""))
		writeJSON(w, http.StatusServiceUnavailable, *pe)
		return
	}
	if ae != nil {
		s.emit(apiTerminal(req, "REJECTED", ae.Spec.Code, ""))
		writeJSON(w, acceptanceStatus(ae.Spec.Code), ae)
		return
	}
	s.emit(apiTerminal(req, res.Spec.ResultCode, res.Spec.ReasonCode, res.Spec.StartWorldRevision+"->"+res.Spec.EndWorldRevision))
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
		s.emit(observability.Event{Level: observability.Info, Subject: observability.Subject{System: true}, Layer: observability.LayerAPI, Direction: observability.Notice, Name: "POST /internal/v1/world/reset", Fields: observability.Fields("reason", "MALFORMED_REQUEST")})
		writeJSON(w, http.StatusBadRequest, s.app.ProcessError("MALFORMED_REQUEST", err.Error()))
		return
	}
	s.emit(observability.Event{Level: observability.Info, Subject: observability.Subject{System: true}, Layer: observability.LayerAPI, Direction: observability.Ingress, Name: "WORLD_RESET", Fields: observability.Fields("generation", req.Spec.ExpectedWorldGeneration+"->"+req.Spec.NewWorldGeneration)})
	res, pe := s.app.Reset(context.WithoutCancel(r.Context()), req)
	if pe != nil {
		s.emit(observability.Event{Level: observability.Info, Subject: observability.Subject{System: true}, Layer: observability.LayerAPI, Direction: observability.Notice, Name: "WORLD_RESET", Fields: observability.Fields("result", "REJECTED", "reason", pe.Spec.Code)})
		writeJSON(w, processStatus(pe.Spec.Code), *pe)
		return
	}
	s.emit(observability.Event{Level: observability.Info, Subject: observability.Subject{System: true}, Layer: observability.LayerAPI, Direction: observability.Egress, Name: "WORLD_RESET", Fields: observability.Fields("result", "COMPLETED", "generation", req.Spec.ExpectedWorldGeneration+"->"+req.Spec.NewWorldGeneration)})
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) emit(e observability.Event) { s.app.Logger().Emit(e) }

func operationFields(req contract.OperationRequest) []observability.Field {
	fields := make([]observability.Field, 0, 6)
	add := func(k, v string) {
		if v != "" {
			fields = append(fields, observability.Field{Key: k, Value: v})
		}
	}
	if req.Spec.SubjectRef.PDUSessionID > 0 {
		add("pdu", strconv.Itoa(req.Spec.SubjectRef.PDUSessionID))
	}
	if req.Spec.Params != nil {
		add("dnn", req.Spec.Params.DNN)
		if req.Spec.Params.SNSSAI != nil {
			add("sst", strconv.Itoa(req.Spec.Params.SNSSAI.SST))
			add("sd", req.Spec.Params.SNSSAI.SD)
		}
		if req.Spec.Params.FiveQI > 0 {
			add("5qi", strconv.Itoa(req.Spec.Params.FiveQI))
		}
	}
	add("transfer", req.Spec.SubjectRef.TransferID)
	add("group", req.Spec.SubjectRef.GroupID)
	return fields
}

func apiTerminal(req contract.OperationRequest, result, reason, revision string) observability.Event {
	fields := observability.Fields("result", result)
	if revision != "" {
		fields = append(fields, observability.Field{Key: "rev", Value: revision})
	}
	if reason != "" {
		fields = append(fields, observability.Field{Key: "reason", Value: reason})
	}
	direction := observability.Egress
	if result != "COMPLETED" {
		direction = observability.Notice
	}
	return observability.Event{Level: observability.Info, Subject: observability.ForOperation(req), Layer: observability.LayerAPI, Direction: direction, Name: req.Spec.OperationSemantic, Fields: fields}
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
