package observability

import (
	"io"
	"strings"
	"sync"
	"time"
)

type Console struct {
	mu     sync.Mutex
	Writer io.Writer
	Level  Level
	Now    func() time.Time
}

func NewConsole(w io.Writer, level Level) *Console {
	return &Console{Writer: w, Level: level, Now: time.Now}
}

func (c *Console) Emit(e Event) {
	if c == nil || c.Writer == nil || e.Level > c.Level {
		return
	}
	if e.Time.IsZero() {
		if c.Now != nil {
			e.Time = c.Now()
		} else {
			e.Time = time.Now()
		}
	}
	line := Format(e)
	c.mu.Lock()
	defer c.mu.Unlock()
	_, _ = io.WriteString(c.Writer, line+"\n")
}

func Format(e Event) string {
	if e.Time.IsZero() {
		e.Time = time.Now()
	}
	parts := []string{e.Time.Format("15:04:05.000"), FormatSubject(e.Subject), string(e.Layer), string(e.Direction), cleanName(e.Name)}
	for _, f := range e.Fields {
		if f.Key == "" {
			continue
		}
		parts = append(parts, clean(f.Key)+"="+clean(f.Value))
	}
	return strings.Join(parts, " ")
}

func FormatSubject(s Subject) string {
	if s.System {
		return "SYSTEM"
	}
	if s.TransferID != "" {
		return "TRANSFER:" + clean(s.TransferID)
	}
	if s.SenderSUPI != "" || len(s.ReceiverSUPIs) > 0 {
		left := ""
		if s.SenderSUPI != "" {
			left = resolved(s.SenderSUPI, s.Resolver)
		}
		receivers := make([]string, 0, len(s.ReceiverSUPIs))
		for _, id := range s.ReceiverSUPIs {
			if id != "" {
				receivers = append(receivers, resolved(id, s.Resolver))
			}
		}
		right := strings.Join(receivers, ",")
		if len(receivers) > 1 {
			right = "[" + right + "]"
		}
		if left == "" {
			return right
		}
		if right == "" {
			return left
		}
		return left + "→" + right
	}
	if len(s.SUPIs) > 0 {
		ids := make([]string, 0, len(s.SUPIs))
		for _, id := range s.SUPIs {
			if id != "" {
				ids = append(ids, resolved(id, s.Resolver))
			}
		}
		if len(ids) == 0 {
			return "SYSTEM"
		}
		return strings.Join(ids, "→")
	}
	if s.SUPI != "" {
		return resolved(s.SUPI, s.Resolver)
	}
	if s.GroupID != "" {
		return "GROUP:" + clean(s.GroupID)
	}
	return "SYSTEM"
}

func resolved(s string, r AliasResolver) string {
	if r != nil {
		if alias, ok := r.AliasForSUPI(s); ok && strings.TrimSpace(alias) != "" {
			return clean(alias)
		}
	}
	return clean(s)
}

func clean(s string) string {
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' {
			return ' '
		}
		return r
	}, s)), "_")
}

func cleanName(s string) string {
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' {
			return ' '
		}
		return r
	}, s)), " ")
}
