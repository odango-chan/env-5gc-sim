package mockamf

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// SendFailureNotification posts a TS 29.518 N1N2MsgTxfrFailureNotification to
// the n1n2FailureTxfNotifURI supplied by the NF that issued the transfer.
//
// Direction matters: the Mock AMF is the AMF, so it *sends* this notification.
// It never accepts an inbound failure notification on a Namf_Communication path.
func (p *Peer) SendFailureNotification(ctx context.Context, supi string, psi uint8) (int, error) {
	key := sessionKey(supi, psi)
	p.mu.Lock()
	s, ok := p.sessions[key]
	if !ok {
		p.mu.Unlock()
		return 0, fmt.Errorf("%w: no SM Context for %s", ErrNotFound, key)
	}
	if s.N1N2 == nil || s.N1N2.Disposition != dispositionPendingAsync {
		state := "none"
		if s.N1N2 != nil {
			state = s.N1N2.Disposition
		}
		p.mu.Unlock()
		return 0, fmt.Errorf("%w: %s has N1N2 disposition %s, not %s",
			ErrInvalidInput, key, state, dispositionPendingAsync)
	}
	event := *s.N1N2
	transactionID := s.TransactionID
	failureURI := event.FailureURI
	msgDataURI := event.MsgDataURI
	p.mu.Unlock()

	if failureURI == "" {
		return 0, fmt.Errorf("%w: the N1N2 transfer carried no n1n2FailureTxfNotifURI", ErrInvalidInput)
	}
	if msgDataURI == "" {
		return 0, fmt.Errorf("%w: no N1N2 message data URI was issued for this transfer", ErrInvalidInput)
	}
	if err := p.checkCallbackHost(failureURI); err != nil {
		return 0, err
	}

	cause := p.cfg.policyFor(supi, psi).failureCause()
	payload, err := json.Marshal(n1n2MsgTxfrFailureNotification{
		Cause:          cause,
		N1N2MsgDataURI: msgDataURI,
	})
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, failureURI, strings.NewReader(string(payload)))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", mimeJSON)
	req.Header.Set("Accept", mimeJSON)
	// The failure notification targets the SMF's own notification entry point,
	// which is not an indirect facade hop, so only the mandatory User-Agent is
	// added.
	p.applySBIHeaders(req, false)
	resp, err := p.client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("%w: %v", ErrTransport, err)
	}
	if err := requireHTTP2(resp); err != nil {
		resp.Body.Close()
		return 0, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))

	p.mu.Lock()
	if current, ok := p.sessions[key]; ok && current.TransactionID == transactionID && current.N1N2 != nil {
		current.Failure = &FailureNotificationRecord{
			SentAt:        p.now(),
			TransactionID: transactionID,
			Cause:         cause,
			MsgDataURI:    msgDataURI,
			Target:        sanitizeURI(failureURI),
			Status:        resp.StatusCode,
		}
		p.event(Event{Type: "namf.failure_notification.sent", SUPI: supi, PSI: psi, Detail: map[string]any{
			"status": resp.StatusCode, "cause": cause, "target": sanitizeURI(failureURI),
			"transactionId": transactionID, "n1n2MsgDataUri": msgDataURI,
		}})
	}
	p.mu.Unlock()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp.StatusCode, fmt.Errorf("%w: failure notification returned %d", ErrTransport, resp.StatusCode)
	}
	return resp.StatusCode, nil
}

// checkCallbackHost prevents callback-driven SSRF: the scheme must be http(s)
// and the host must be allowlisted by configuration or by an already-trusted
// configured apiRoot.
func (p *Peer) checkCallbackHost(raw string) error {
	u, err := parseAbsoluteHTTPURI(raw)
	if err != nil {
		return err
	}
	allowed := map[string]struct{}{}
	for _, h := range p.cfg.AllowedCallbackHosts {
		allowed[strings.ToLower(strings.TrimSpace(h))] = struct{}{}
	}
	for _, root := range []string{p.cfg.AMFApiRoot, p.cfg.NsmfApiRoot} {
		if ru, ok := parseHost(root); ok {
			allowed[ru] = struct{}{}
		}
	}
	if _, ok := allowed[strings.ToLower(u.Hostname())]; !ok {
		return fmt.Errorf("%w: callback host %q is not allowlisted", ErrInvalidInput, u.Hostname())
	}
	return nil
}

// parseAbsoluteHTTPURI accepts only absolute http(s) URIs without embedded
// credentials.
func parseAbsoluteHTTPURI(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, fmt.Errorf("%w: invalid callback URI", ErrInvalidInput)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("%w: callback scheme %q is not http(s)", ErrInvalidInput, u.Scheme)
	}
	if u.Host == "" || u.Hostname() == "" {
		return nil, fmt.Errorf("%w: callback URI has no host", ErrInvalidInput)
	}
	if u.User != nil {
		return nil, fmt.Errorf("%w: callback URI must not carry userinfo", ErrInvalidInput)
	}
	return u, nil
}

func parseHost(root string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(root))
	if err != nil || u.Hostname() == "" {
		return "", false
	}
	return u.Hostname(), true
}
