package identity

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
)

const (
	StatusResolved  = "RESOLVED"
	StatusNotFound  = "NOT_FOUND"
	StatusAmbiguous = "AMBIGUOUS"

	MatchedByName  = "NAME"
	MatchedByAlias = "ALIAS"
)

var imsiPattern = regexp.MustCompile(`^[0-9]{15}$`)

type Entry struct {
	SubjectRef string   `json:"subjectRef"`
	Name       string   `json:"name"`
	Aliases    []string `json:"aliases,omitempty"`
	IMSI       string   `json:"imsi"`
}

type ConfigureRequest struct {
	ExpectedRevision string  `json:"expectedRevision,omitempty"`
	MappingRevision  string  `json:"mappingRevision"`
	Entries          []Entry `json:"entries"`
}

type ConfigureResult struct {
	PreviousRevision string `json:"previousRevision"`
	MappingRevision  string `json:"mappingRevision"`
	EntryCount        int    `json:"entryCount"`
}

type Candidate struct {
	SubjectRef    string `json:"subjectRef"`
	CanonicalName string `json:"canonicalName"`
}

type LookupResult struct {
	Status          string      `json:"status"`
	Reference       string      `json:"reference"`
	SubjectRef      string      `json:"subjectRef,omitempty"`
	CanonicalName   string      `json:"canonicalName,omitempty"`
	MatchedBy       string      `json:"matchedBy,omitempty"`
	IMSI            string      `json:"imsi,omitempty"`
	MappingRevision string      `json:"mappingRevision"`
	Candidates      []Candidate `json:"candidates,omitempty"`
}

type Directory struct {
	mu       sync.RWMutex
	revision string
	entries  map[string]Entry
}

func NewDirectory(initialRevision string) (*Directory, error) {
	initialRevision = strings.TrimSpace(initialRevision)
	if initialRevision == "" {
		return nil, fmt.Errorf("identity mapping revision is required")
	}
	return &Directory{revision: initialRevision, entries: map[string]Entry{}}, nil
}

func (d *Directory) Revision() string {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.revision
}

func (d *Directory) Configure(req ConfigureRequest) (ConfigureResult, error) {
	revision := strings.TrimSpace(req.MappingRevision)
	if revision == "" {
		return ConfigureResult{}, fmt.Errorf("mappingRevision is required")
	}
	if len(req.Entries) == 0 {
		return ConfigureResult{}, fmt.Errorf("at least one identity entry is required")
	}

	next := make(map[string]Entry, len(req.Entries))
	for i, raw := range req.Entries {
		entry, err := canonicalEntry(raw)
		if err != nil {
			return ConfigureResult{}, fmt.Errorf("entries[%d]: %w", i, err)
		}
		if _, exists := next[entry.SubjectRef]; exists {
			return ConfigureResult{}, fmt.Errorf("duplicate subjectRef %q", entry.SubjectRef)
		}
		next[entry.SubjectRef] = entry
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	if req.ExpectedRevision != "" && req.ExpectedRevision != d.revision {
		return ConfigureResult{}, fmt.Errorf(
			"identity revision mismatch: expected %q, current %q",
			req.ExpectedRevision,
			d.revision,
		)
	}
	if revision == d.revision {
		return ConfigureResult{}, fmt.Errorf(
			"new mappingRevision %q must differ from current revision",
			revision,
		)
	}
	previous := d.revision
	d.revision = revision
	d.entries = next
	return ConfigureResult{
		PreviousRevision: previous,
		MappingRevision:  revision,
		EntryCount:        len(next),
	}, nil
}

func (d *Directory) Clear(mappingRevision string) error {
	mappingRevision = strings.TrimSpace(mappingRevision)
	if mappingRevision == "" {
		return fmt.Errorf("mappingRevision is required")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.revision = mappingRevision
	d.entries = map[string]Entry{}
	return nil
}

func (d *Directory) Lookup(reference string) (LookupResult, error) {
	reference = strings.TrimSpace(reference)
	if reference == "" {
		return LookupResult{}, fmt.Errorf("reference is required")
	}
	key := normalize(reference)

	d.mu.RLock()
	defer d.mu.RUnlock()

	type match struct {
		entry Entry
		by    string
	}
	var matches []match
	for _, entry := range d.entries {
		by := ""
		if normalize(entry.Name) == key {
			by = MatchedByName
		} else {
			for _, alias := range entry.Aliases {
				if normalize(alias) == key {
					by = MatchedByAlias
					break
				}
			}
		}
		if by != "" {
			matches = append(matches, match{entry: entry, by: by})
		}
	}
	sort.Slice(matches, func(i, j int) bool {
		return matches[i].entry.SubjectRef < matches[j].entry.SubjectRef
	})

	result := LookupResult{
		Reference:       reference,
		MappingRevision: d.revision,
	}
	switch len(matches) {
	case 0:
		result.Status = StatusNotFound
		return result, nil
	case 1:
		result.Status = StatusResolved
		result.SubjectRef = matches[0].entry.SubjectRef
		result.CanonicalName = matches[0].entry.Name
		result.MatchedBy = matches[0].by
		result.IMSI = matches[0].entry.IMSI
		return result, nil
	default:
		result.Status = StatusAmbiguous
		result.Candidates = make([]Candidate, 0, len(matches))
		for _, item := range matches {
			result.Candidates = append(result.Candidates, Candidate{
				SubjectRef:    item.entry.SubjectRef,
				CanonicalName: item.entry.Name,
			})
		}
		return result, nil
	}
}

func canonicalEntry(entry Entry) (Entry, error) {
	entry.SubjectRef = strings.TrimSpace(entry.SubjectRef)
	entry.Name = strings.TrimSpace(entry.Name)
	entry.IMSI = strings.TrimSpace(entry.IMSI)
	if entry.SubjectRef == "" {
		return Entry{}, fmt.Errorf("subjectRef is required")
	}
	if entry.Name == "" {
		return Entry{}, fmt.Errorf("name is required")
	}
	if !imsiPattern.MatchString(entry.IMSI) {
		return Entry{}, fmt.Errorf("imsi must be exactly 15 decimal digits")
	}

	seen := map[string]struct{}{}
	aliases := make([]string, 0, len(entry.Aliases))
	for _, raw := range entry.Aliases {
		alias := strings.TrimSpace(raw)
		if alias == "" {
			return Entry{}, fmt.Errorf("aliases must be non-empty")
		}
		key := normalize(alias)
		if _, ok := seen[key]; ok {
			return Entry{}, fmt.Errorf("duplicate alias %q", alias)
		}
		seen[key] = struct{}{}
		aliases = append(aliases, alias)
	}
	sort.Strings(aliases)
	entry.Aliases = aliases
	return entry, nil
}

func normalize(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}
