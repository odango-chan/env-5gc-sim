package contracttest

import (
	"encoding/json"
	"fmt"
	"math/big"
	"sort"
	"strings"

	"github.com/odango-chan/ca-5gc-sim/internal/contractcodec"
)

type LockLookup interface {
	DigestForPath(path string) (string, bool)
}

func ValidateC2(value any, lock LockLookup) error {
	root, err := object(value, "root")
	if err != nil {
		return err
	}
	if root["kind"] != "FiveGCSimFactReadResult" {
		return nil
	}
	spec, err := object(root["spec"], "spec")
	if err != nil {
		return err
	}
	resolution, _ := spec["resolution"].(string)
	sfRaw, hasFact := spec["sourceFact"]
	if resolution == "UNAVAILABLE" || resolution == "INVALID_QUERY" {
		if hasFact {
			return fmt.Errorf("%s result must not contain sourceFact", resolution)
		}
		return nil
	}
	if !hasFact {
		return fmt.Errorf("%s result requires sourceFact", resolution)
	}
	sf, err := object(sfRaw, "sourceFact")
	if err != nil {
		return err
	}
	sfspec, err := object(sf["spec"], "sourceFact.spec")
	if err != nil {
		return err
	}
	for resultKey, factKey := range map[string]string{"worldRef": "worldRef", "worldGeneration": "worldGeneration", "evaluatedWorldRevision": "worldRevision", "resolution": "resolution"} {
		if fmt.Sprint(spec[resultKey]) != fmt.Sprint(sfspec[factKey]) {
			return fmt.Errorf("C2 %s/sourceFact %s mismatch", resultKey, factKey)
		}
	}
	left, err := contractcodec.SemanticCanonicalJSON(spec["subjectRef"])
	if err != nil {
		return err
	}
	right, err := contractcodec.SemanticCanonicalJSON(sfspec["subjectRef"])
	if err != nil {
		return err
	}
	if string(left) != string(right) {
		return fmt.Errorf("C2 subject mismatch")
	}
	wantFamily, wantType := expectedRecord(fmt.Sprint(spec["factSemantic"]))
	if fmt.Sprint(sfspec["recordFamily"]) != wantFamily || fmt.Sprint(sfspec["recordType"]) != wantType {
		return fmt.Errorf("C2 semantic/record mismatch")
	}
	if err := validateExplicitRefOrder(spec["correlationRefs"]); err != nil {
		return fmt.Errorf("result correlationRefs: %w", err)
	}
	if err := validateExplicitRefOrder(sfspec["correlationRefs"]); err != nil {
		return fmt.Errorf("sourceFact correlationRefs: %w", err)
	}
	if wantType == "PfcpResourceFact.v1" && resolution == "FOUND" {
		value, err := object(sfspec["value"], "sourceFact.value")
		if err != nil {
			return err
		}
		resources, ok := value["resources"].([]any)
		if !ok {
			return fmt.Errorf("PFCP resources missing")
		}
		count, err := integer(value["resourceCount"])
		if err != nil {
			return err
		}
		if count.Cmp(big.NewInt(int64(len(resources)))) != 0 {
			return fmt.Errorf("PFCP resourceCount does not match resources length")
		}
		prev := ""
		seen := map[string]struct{}{}
		for _, raw := range resources {
			m, err := object(raw, "PFCP resource")
			if err != nil {
				return err
			}
			ref, _ := m["pfcpResourceRef"].(string)
			if _, exists := seen[ref]; exists {
				return fmt.Errorf("duplicate PFCP resource ref %q", ref)
			}
			seen[ref] = struct{}{}
			if prev != "" && ref < prev {
				return fmt.Errorf("PFCP resources are not canonically ordered")
			}
			prev = ref
		}
	}
	if lock != nil {
		schemaRef, _ := sfspec["schemaRef"].(string)
		digest, ok := lock.DigestForPath(schemaRef)
		if !ok || sfspec["schemaDigest"] != digest {
			return fmt.Errorf("sourceFact schemaDigest mismatch")
		}
	}
	if got, ok := sfspec["contentDigest"].(string); ok && got != "" {
		want, err := contractcodec.SourceFactContentDigest(sf)
		if err != nil {
			return err
		}
		if got != want {
			return fmt.Errorf("sourceFact contentDigest mismatch")
		}
	}
	return nil
}

func ValidateC6(value any) error {
	root, err := object(value, "root")
	if err != nil {
		return err
	}
	if root["kind"] != "FiveGCSimOperationResult" {
		return nil
	}
	spec, err := object(root["spec"], "spec")
	if err != nil {
		return err
	}
	start, err := decimalRevision(spec["startWorldRevision"])
	if err != nil {
		return err
	}
	end, err := decimalRevision(spec["endWorldRevision"])
	if err != nil {
		return err
	}
	if end.Cmp(start) < 0 {
		return fmt.Errorf("endWorldRevision precedes startWorldRevision")
	}
	result := fmt.Sprint(spec["resultCode"])
	dispatch := fmt.Sprint(spec["backendEffectDispatch"])
	txs, hasTx := spec["protocolTransactionRefs"].([]any)
	if dispatch == "DISPATCHED" && (!hasTx || len(txs) == 0) {
		return fmt.Errorf("DISPATCHED result needs protocolTransactionRefs")
	}
	if dispatch == "NOT_DISPATCHED" && hasTx {
		return fmt.Errorf("NOT_DISPATCHED result must not contain protocolTransactionRefs")
	}
	if raw, exists := spec["protocolTransactions"]; exists {
		mappings, ok := raw.([]any)
		if !ok {
			return fmt.Errorf("protocolTransactions must be an array")
		}
		refs := map[string]struct{}{}
		for _, item := range txs {
			if ref, ok := item.(string); ok {
				refs[ref] = struct{}{}
			}
		}
		seen := map[string]struct{}{}
		for _, item := range mappings {
			mapping, ok := item.(map[string]any)
			if !ok {
				return fmt.Errorf("protocolTransactions item must be an object")
			}
			ref, ok := mapping["protocolTransactionRef"].(string)
			if !ok || ref == "" {
				return fmt.Errorf("protocolTransactions item needs protocolTransactionRef")
			}
			if _, ok := refs[ref]; !ok {
				return fmt.Errorf("protocolTransactions ref %q is not in protocolTransactionRefs", ref)
			}
			if _, ok := seen[ref]; ok {
				return fmt.Errorf("duplicate protocolTransactions ref %q", ref)
			}
			seen[ref] = struct{}{}
		}
	}
	if result == "INVALID_PRESTATE" && dispatch != "NOT_DISPATCHED" {
		return fmt.Errorf("INVALID_PRESTATE must be NOT_DISPATCHED")
	}
	if (result == "REJECTED" || result == "WAIT_EXPIRED") && dispatch != "DISPATCHED" {
		return fmt.Errorf("%s must be DISPATCHED", result)
	}
	if result == "COMPLETED" && dispatch == "NOT_DISPATCHED" {
		semantic := fmt.Sprint(spec["operationSemantic"])
		valid := ownerLocalOperationSemantic(semantic)
		if semantic == "PFCP_RESOURCE_CLEANUP" {
			valid = spec["reasonCode"] == "ALREADY_ABSENT" && start.Cmp(end) == 0
		}
		if !valid {
			return fmt.Errorf("unsupported COMPLETED+NOT_DISPATCHED result")
		}
	}
	if err := validateExplicitRefOrder(spec["callerCorrelationRefs"]); err != nil {
		return fmt.Errorf("callerCorrelationRefs: %w", err)
	}
	if result == "WAIT_EXPIRED" {
		for _, forbidden := range []string{"committed", "notCommitted", "shouldRetry", "retrySafe", "finalOutcome"} {
			if _, exists := spec[forbidden]; exists {
				return fmt.Errorf("WAIT_EXPIRED leaks forbidden truth field %s", forbidden)
			}
		}
	}
	if refs, ok := spec["sourceFactRefs"].([]any); ok {
		stringsOnly := make([]string, len(refs))
		seen := map[string]struct{}{}
		for i, raw := range refs {
			s, ok := raw.(string)
			if !ok {
				return fmt.Errorf("sourceFactRefs must contain strings")
			}
			if _, exists := seen[s]; exists {
				return fmt.Errorf("duplicate sourceFactRef")
			}
			seen[s] = struct{}{}
			stringsOnly[i] = s
		}
		if !sort.StringsAreSorted(stringsOnly) {
			return fmt.Errorf("sourceFactRefs are not canonical ordered")
		}
	}
	return nil
}

func ownerLocalOperationSemantic(semantic string) bool {
	switch semantic {
	case "UE_REGISTRATION_ENSURE", "PDU_SESSION_MODIFY_QOS", "EDGE_CACHE_ENSURE", "EDGE_CACHE_RECONCILE",
		"VIRTUAL_GROUP_CREATE", "VIRTUAL_GROUP_RECONCILE_CREATE", "VIRTUAL_GROUP_ASSIGN_MEMBERS",
		"VIRTUAL_GROUP_RECONCILE_MEMBERS", "VIRTUAL_GROUP_RELEASE", "VIRTUAL_GROUP_RECONCILE_RELEASE",
		"TRANSFER_QOS_BOOST", "TRANSFER_QOS_RECONCILE":
		return true
	default:
		return false
	}
}

func validateExplicitRefOrder(v any) error {
	if v == nil {
		return nil
	}
	refs, ok := v.([]any)
	if !ok {
		return fmt.Errorf("must be array")
	}
	prev := ""
	seen := map[string]struct{}{}
	for _, raw := range refs {
		m, ok := raw.(map[string]any)
		if !ok {
			return fmt.Errorf("entry must be object")
		}
		key := fmt.Sprint(m["authority"]) + "\x00" + fmt.Sprint(m["type"]) + "\x00" + fmt.Sprint(m["ref"])
		if _, exists := seen[key]; exists {
			return fmt.Errorf("duplicate explicit ref")
		}
		seen[key] = struct{}{}
		if prev != "" && key < prev {
			return fmt.Errorf("not canonical ordered")
		}
		prev = key
	}
	return nil
}

func expectedRecord(semantic string) (string, string) {
	switch semantic {
	case "UE_REGISTRATION":
		return "5gc.registration", "RegistrationFact.v1"
	case "UE_REGISTRATION_CONTEXT":
		return "5gc.registration_context", "RegistrationContextFact.v1"
	case "PDU_SESSION":
		return "5gc.pdu_session", "PduSessionFact.v1"
	case "PDU_SESSION_ACTIVITY":
		return "5gc.pdu_session_activity", "PduSessionActivityFact.v1"
	case "USER_PLANE_CONNECTIVITY":
		return "5gc.user_plane_connectivity", "UserPlaneConnectivityFact.v1"
	case "PFCP_RESOURCE":
		return "5gc.pfcp_resource", "PfcpResourceFact.v1"
	default:
		return "", ""
	}
}
func object(v any, name string) (map[string]any, error) {
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s must be object", name)
	}
	return m, nil
}
func integer(v any) (*big.Int, error) {
	switch x := v.(type) {
	case json.Number:
		return decimalRevision(string(x))
	case string:
		return decimalRevision(x)
	default:
		return nil, fmt.Errorf("expected integer, got %T", v)
	}
}
func decimalRevision(v any) (*big.Int, error) {
	s := fmt.Sprint(v)
	if s == "" || (len(s) > 1 && strings.HasPrefix(s, "0")) {
		return nil, fmt.Errorf("invalid unsigned decimal %q", s)
	}
	z := new(big.Int)
	if _, ok := z.SetString(s, 10); !ok || z.Sign() < 0 {
		return nil, fmt.Errorf("invalid unsigned decimal %q", s)
	}
	return z, nil
}
