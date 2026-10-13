package operation

import (
	"context"
	"errors"

	"github.com/odango-chan/env-5gc-sim/internal/contract"
	"github.com/odango-chan/env-5gc-sim/internal/world"
)

func (s *Service) modifyQoS(ctx context.Context, req contract.OperationRequest, backend string, start uint64) (contract.OperationResult, *contract.OperationAcceptanceError) {
	subject := req.Spec.SubjectRef
	if subject.Kind != "PDU_SESSION" || subject.SUPI == "" || subject.PDUSessionID <= 0 || subject.PFCPResourceRef != "" ||
		subject.TransferID != "" || subject.GroupID != "" || subject.SenderSUPI != "" || len(subject.ReceiverSUPIs) != 0 {
		return contract.OperationResult{}, s.acceptanceError(req, "INVALID_PARAMETER", "PDU_SESSION subject required")
	}
	fiveQi := 0
	if req.Spec.Params != nil {
		params := req.Spec.Params
		if params.DNN != "" || params.SNSSAI != nil || params.SenderSUPI != "" || len(params.ReceiverSUPIs) != 0 || params.DurationSeconds != 0 || len(params.Members) != 0 {
			return contract.OperationResult{}, s.acceptanceError(req, "INVALID_PARAMETER", "modify QoS accepts only params.fiveQi")
		}
		fiveQi = req.Spec.Params.FiveQI
	}
	key := world.SessionKey{SUPI: subject.SUPI, PDUSessionID: subject.PDUSessionID}
	fence := world.Fence{WorldRef: req.Spec.WorldRef, WorldGeneration: req.Spec.WorldGeneration}
	_, err := s.store.Commit(ctx, fence, nil, func(st *world.State) error {
		if fiveQi <= 0 {
			return errInvalidPrestate
		}
		session, ok := st.Sessions[key]
		if !ok || session.Lifecycle != world.SessionEstablished {
			return errInvalidPrestate
		}
		session.RequiredFiveQI = fiveQi
		defaultFlowFound := false
		for i := range session.QoSFlows {
			if session.QoSFlows[i].QFI == world.DefaultQoSFlowQFI {
				session.QoSFlows[i].FiveQI = fiveQi
				defaultFlowFound = true
				break
			}
		}
		if !defaultFlowFound {
			session.QoSFlows = append(session.QoSFlows, world.QoSFlowState{QFI: world.DefaultQoSFlowQFI, FiveQI: fiveQi})
		}
		st.Sessions[key] = session
		return nil
	})
	if errors.Is(err, errInvalidPrestate) {
		return s.ownerResult(req, backend, start, "INVALID_PRESTATE", "INVALID_PRESTATE", nil), nil
	}
	if err != nil {
		return contract.OperationResult{}, s.acceptanceError(req, "WORLD_GENERATION_MISMATCH", err.Error())
	}
	return s.ownerResult(req, backend, start, "COMPLETED", "", nil), nil
}
