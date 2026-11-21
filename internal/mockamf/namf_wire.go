package mockamf

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"strings"

	"github.com/odango-chan/env-5gc-sim/internal/mockamf/n2transfer"
)

// This file models the 3GPP wire contract used by the Mock AMF, taken from the
// pinned OpenAPI release in the target OpenAMSM snapshot
// (lib/sbi/support/r16-20230226-openapitools-6.4.0/modified/TS29518_Namf_Communication.yaml
// and TS29502_Nsmf_PDUSession.yaml, TS29571_CommonData.yaml). Field names,
// required fields and enum values are contract data, not preferences.

// N1N2MessageTransferCause values from TS 29.518.
const (
	causeAttemptingToReachUE   = "ATTEMPTING_TO_REACH_UE"
	causeTransferInitiated     = "N1_N2_TRANSFER_INITIATED"
	causeWaitingForAsync       = "WAITING_FOR_ASYNCHRONOUS_TRANSFER"
	causeUENotResponding       = "UE_NOT_RESPONDING"
	causeN1MsgNotTransferred   = "N1_MSG_NOT_TRANSFERRED"
	causeN2MsgNotTransferred   = "N2_MSG_NOT_TRANSFERRED"
	causeUENotReachableSession = "UE_NOT_REACHABLE_FOR_SESSION"
)

// Supported inline causes for a synchronous transfer result.
var syncTransferCauses = map[string]struct{}{
	causeTransferInitiated:   {},
	causeN1MsgNotTransferred: {},
	causeN2MsgNotTransferred: {},
}

// asyncTransferCauses are legal on a 202 asynchronous acceptance.
var asyncTransferCauses = map[string]struct{}{
	causeAttemptingToReachUE: {},
	causeWaitingForAsync:     {},
}

// Content type values used by the SBI binary parts.
const (
	mimeJSON       = "application/json"
	mime5GNAS      = "application/vnd.3gpp.5gnas"
	mimeNGAP       = "application/vnd.3gpp.ngap"
	multipartMixed = "multipart/related"
)

// refToBinaryData is TS 29.571 RefToBinaryData.
type refToBinaryData struct {
	ContentID *string `json:"contentId"`
}

func (r *refToBinaryData) contentID() string {
	if r == nil || r.ContentID == nil {
		return ""
	}
	return strings.TrimSpace(*r.ContentID)
}

// n1MessageContainer is TS 29.518 N1MessageContainer.
type n1MessageContainer struct {
	N1MessageClass    *string          `json:"n1MessageClass"`
	N1MessageContent  *refToBinaryData `json:"n1MessageContent"`
	NFID              *string          `json:"nfId"`
	ServiceInstanceID *string          `json:"serviceInstanceId"`
}

// n2InfoContainer is TS 29.518 N2InfoContainer. Only the SM variant is modelled;
// the other alternatives are detected and rejected explicitly.
type n2InfoContainer struct {
	N2InformationClass *string          `json:"n2InformationClass"`
	SMInfo             *n2SMInformation `json:"smInfo"`
	RANInfo            json.RawMessage  `json:"ranInfo"`
	NRPPaInfo          json.RawMessage  `json:"nrppaInfo"`
	PWSInfo            json.RawMessage  `json:"pwsInfo"`
	V2XInfo            json.RawMessage  `json:"v2xInfo"`
}

// n2SMInformation is TS 29.518 N2SmInformation.
type n2SMInformation struct {
	PDUSessionID  *int            `json:"pduSessionId"`
	N2InfoContent *n2InfoContent  `json:"n2InfoContent"`
	SNSSAI        json.RawMessage `json:"sNssai"`
	SubjectToHO   *bool           `json:"subjectToHo"`
}

// n2InfoContent is TS 29.518 N2InfoContent.
type n2InfoContent struct {
	NGAPMessageType *int             `json:"ngapMessageType"`
	NGAPIEType      *string          `json:"ngapIeType"`
	NGAPData        *refToBinaryData `json:"ngapData"`
}

// n1n2MessageTransfer is TS 29.518 N1N2MessageTransferReqData. Every r16 root
// field is modelled so that an unknown property is a contract violation rather
// than a silent drop.
type n1n2MessageTransfer struct {
	N1MessageContainer *n1MessageContainer `json:"n1MessageContainer"`
	N2InfoContainer    *n2InfoContainer    `json:"n2InfoContainer"`
	MTData             *refToBinaryData    `json:"mtData"`
	SkipInd            *bool               `json:"skipInd"`
	LastMsgIndication  *bool               `json:"lastMsgIndication"`
	PDUSessionID       *int                `json:"pduSessionId"`
	LCSCorrelationID   *string             `json:"lcsCorrelationId"`
	PPI                *string             `json:"ppi"`
	ARP                *arp                `json:"arp"`
	FiveQI             *int                `json:"5qi"`
	FailureTxfNotifURI *string             `json:"n1n2FailureTxfNotifURI"`
	SMFReallocationInd *bool               `json:"smfReallocationInd"`
	AreaOfValidity     json.RawMessage     `json:"areaOfValidity"`
	SupportedFeatures  *string             `json:"supportedFeatures"`
	OldGuami           json.RawMessage     `json:"oldGuami"`
	MAAcceptedInd      *bool               `json:"maAcceptedInd"`
	ExtBufSupport      *bool               `json:"extBufSupport"`
	TargetAccess       *string             `json:"targetAccess"`
}

// arp is the subset of TS 29.571 Arp needed to report it without acting on it.
type arp struct {
	PriorityLevel *int    `json:"priorityLevel"`
	PreemptCap    *string `json:"preemptCap"`
	PreemptVuln   *string `json:"preemptVuln"`
}

// n1n2Response is TS 29.518 N1N2MessageTransferRspData; cause is required.
type n1n2Response struct {
	Cause             string  `json:"cause"`
	SupportedFeatures *string `json:"supportedFeatures,omitempty"`
}

// n1n2TransferError is TS 29.518 N1N2MessageTransferError; error is required.
type n1n2TransferError struct {
	Error   problemDetails        `json:"error"`
	ErrInfo *n1n2MsgTxfrErrDetail `json:"errInfo,omitempty"`
}

// n1n2MsgTxfrErrDetail is TS 29.518 N1N2MsgTxfrErrDetail.
type n1n2MsgTxfrErrDetail struct {
	RetryAfter      *int `json:"retryAfter,omitempty"`
	HighestPriority *int `json:"highestPriority,omitempty"`
	Arp             *arp `json:"arp,omitempty"`
}

// problemDetails is TS 29.571 ProblemDetails.
type problemDetails struct {
	Type              string `json:"type,omitempty"`
	Title             string `json:"title"`
	Status            int    `json:"status"`
	Detail            string `json:"detail,omitempty"`
	Instance          string `json:"instance,omitempty"`
	Cause             string `json:"cause,omitempty"`
	SupportedFeatures string `json:"supportedFeatures,omitempty"`
}

// n1n2MsgTxfrFailureNotification is TS 29.518 N1N2MsgTxfrFailureNotification.
// Both properties are required.
type n1n2MsgTxfrFailureNotification struct {
	Cause          string `json:"cause"`
	N1N2MsgDataURI string `json:"n1n2MsgDataUri"`
}

// smContextStatusNotification is TS 29.502 SmContextStatusNotification.
type smContextStatusNotification struct {
	StatusInfo                 *statusInfo     `json:"statusInfo"`
	SmallDataRateStatus        json.RawMessage `json:"smallDataRateStatus"`
	ApnRateStatus              json.RawMessage `json:"apnRateStatus"`
	DDNFailureStatus           *bool           `json:"ddnFailureStatus"`
	NotifyCorrelationIDsForDDN []string        `json:"notifyCorrelationIdsForddnFailure"`
	NewSMFID                   *string         `json:"newSmfId"`
	NewSMFSetID                *string         `json:"newSmfSetId"`
	OldSMFID                   *string         `json:"oldSmfId"`
	OldSMContextRef            *string         `json:"oldSmContextRef"`
	AltAnchorSMFURI            *string         `json:"altAnchorSmfUri"`
	AltAnchorSMFID             *string         `json:"altAnchorSmfId"`
}

// statusInfo is TS 29.502 StatusInfo; resourceStatus is required.
type statusInfo struct {
	ResourceStatus    *string         `json:"resourceStatus"`
	Cause             *string         `json:"cause"`
	CNassistedRanPara json.RawMessage `json:"cnAssistedRanPara"`
	AnType            *string         `json:"anType"`
}

// ResourceStatus values from TS 29.502.
const (
	resourceStatusReleased    = "RELEASED"
	resourceStatusUnchanged   = "UNCHANGED"
	resourceStatusTransferred = "TRANSFERRED"
	resourceStatusUpdated     = "UPDATED"
	resourceStatusAltAnchor   = "ALT_ANCHOR_SMF"
)

var resourceStatusValues = map[string]struct{}{
	resourceStatusReleased:    {},
	resourceStatusUnchanged:   {},
	resourceStatusTransferred: {},
	resourceStatusUpdated:     {},
	resourceStatusAltAnchor:   {},
}

// decodeStrictJSON decodes exactly one JSON value and rejects unknown
// properties.
//
// The whole input must be consumed. Only trailing whitespace is acceptable:
// json.Decoder reports a clean end of input (and trailing whitespace) as
// io.EOF, so every other outcome of the verification decode is a rejection.
// In particular a second JSON value and illegal trailing octets must not be
// treated as "no more values" — the previous struct{}/DisallowUnknownFields
// probe reported such inputs as success because it only tolerated unknown
// fields, not an exhaustive parse.
func decodeStrictJSON(data []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	var extra json.RawMessage
	switch err := dec.Decode(&extra); {
	case err == nil:
		return fmt.Errorf("trailing JSON value after object")
	case errors.Is(err, io.EOF):
		return nil
	default:
		return fmt.Errorf("trailing data after JSON object: %w", err)
	}
}

// mediaType normalizes a Content-Type header.
func mediaType(contentType string) (string, map[string]string, error) {
	mt, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		return "", nil, err
	}
	return strings.ToLower(strings.TrimSpace(mt)), params, nil
}

func isJSONMediaType(mt string) bool {
	return mt == mimeJSON || mt == "application/problem+json"
}

func is5GNASMediaType(mt string) bool { return mt == mime5GNAS }

func isNGAPMediaType(mt string) bool { return mt == mimeNGAP }

// nas5gsmHeader is the mandatory TS 24.501 §8.3.1 5GSM message header. The Mock
// AMF does not implement a 5GSM payload decoder; it only proves that the N1
// octets are a well-formed 5GSM message for this PDU session.
type nas5gsmHeader struct {
	ExtendedProtocolDiscriminator uint8
	PDUSessionID                  uint8
	PTI                           uint8
	MessageType                   uint8
}

const nas5gsmEPD = 0x2e

func parseNAS5GSMHeader(data []byte) (nas5gsmHeader, error) {
	var h nas5gsmHeader
	if len(data) < 4 {
		return h, fmt.Errorf("N1 message is %d octets; 5GSM header needs at least 4", len(data))
	}
	h.ExtendedProtocolDiscriminator = data[0]
	h.PDUSessionID = data[1] & 0x0f
	h.PTI = data[2]
	h.MessageType = data[3]
	if h.ExtendedProtocolDiscriminator != nas5gsmEPD {
		return h, fmt.Errorf("N1 extended protocol discriminator 0x%02x is not 5GSM (0x2e)", data[0])
	}
	if h.PDUSessionID < 1 || h.PDUSessionID > 15 {
		return h, fmt.Errorf("N1 PDU session identity %d outside 1..15", h.PDUSessionID)
	}
	return h, nil
}

// binaryPart is one resolved binary MIME part.
type binaryPart struct {
	ContentID   string
	ContentType string
	Data        []byte
}

func (b binaryPart) digest() string {
	return sha256Hex(b.Data)
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// resolvedN1N2 is one validated Namf N1N2MessageTransfer request.
type resolvedN1N2 struct {
	SUPI              string
	PSI               uint8
	N1                *binaryPart
	N2                *binaryPart
	N2Transfer        n2transfer.SetupRequest
	N2Modify          *n2transfer.ModifyRequest
	NGAPIEType        string
	FailureURI        string
	SkipInd           bool
	LastMsgIndication bool
	NotActedOn        []string
	Parts             []Part
}
