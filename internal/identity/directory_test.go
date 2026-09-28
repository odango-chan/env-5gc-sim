package identity

import "testing"

func TestDirectoryLookupStatuses(t *testing.T) {
	d, err := NewDirectory("identity-empty")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Configure(ConfigureRequest{
		ExpectedRevision: "identity-empty",
		MappingRevision:  "rev-1",
		Entries: []Entry{
			{SubjectRef: "ue-a", Name: "Alice", Aliases: []string{"Phone A"}, IMSI: "001010000000001"},
			{SubjectRef: "ue-b", Name: "Bob", Aliases: []string{"Shared"}, IMSI: "001010000000002"},
			{SubjectRef: "ue-c", Name: "Carol", Aliases: []string{"Shared"}, IMSI: "001010000000003"},
		},
	}); err != nil {
		t.Fatal(err)
	}

	resolved, err := d.Lookup("alice")
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Status != StatusResolved || resolved.SubjectRef != "ue-a" ||
		resolved.IMSI != "001010000000001" || resolved.MappingRevision != "rev-1" ||
		resolved.MatchedBy != MatchedByName {
		t.Fatalf("unexpected resolved result: %#v", resolved)
	}

	alias, err := d.Lookup("Phone A")
	if err != nil {
		t.Fatal(err)
	}
	if alias.Status != StatusResolved || alias.MatchedBy != MatchedByAlias {
		t.Fatalf("unexpected alias result: %#v", alias)
	}

	missing, err := d.Lookup("Nobody")
	if err != nil {
		t.Fatal(err)
	}
	if missing.Status != StatusNotFound || missing.MappingRevision != "rev-1" || missing.IMSI != "" {
		t.Fatalf("unexpected not-found result: %#v", missing)
	}

	ambiguous, err := d.Lookup("shared")
	if err != nil {
		t.Fatal(err)
	}
	if ambiguous.Status != StatusAmbiguous || len(ambiguous.Candidates) != 2 || ambiguous.IMSI != "" {
		t.Fatalf("unexpected ambiguous result: %#v", ambiguous)
	}
}

func TestDirectoryDynamicRemapChangesIMSIAndRevision(t *testing.T) {
	d, _ := NewDirectory("identity-empty")
	_, err := d.Configure(ConfigureRequest{
		ExpectedRevision: "identity-empty",
		MappingRevision:  "rev-1",
		Entries: []Entry{{SubjectRef: "ue-a", Name: "Alice", IMSI: "001010000000001"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	before, _ := d.Lookup("Alice")

	_, err = d.Configure(ConfigureRequest{
		ExpectedRevision: "rev-1",
		MappingRevision:  "rev-2",
		Entries: []Entry{{SubjectRef: "ue-a", Name: "Alice", IMSI: "001010000000099"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	after, _ := d.Lookup("Alice")

	if before.SubjectRef != after.SubjectRef || before.CanonicalName != after.CanonicalName {
		t.Fatalf("logical identity changed: before=%#v after=%#v", before, after)
	}
	if before.IMSI == after.IMSI || after.IMSI != "001010000000099" {
		t.Fatalf("IMSI was not remapped: before=%#v after=%#v", before, after)
	}
	if before.MappingRevision == after.MappingRevision || after.MappingRevision != "rev-2" {
		t.Fatalf("mapping revision was not advanced: before=%#v after=%#v", before, after)
	}
}

func TestDirectoryRevisionFenceFailsClosed(t *testing.T) {
	d, _ := NewDirectory("identity-empty")
	if _, err := d.Configure(ConfigureRequest{
		ExpectedRevision: "stale",
		MappingRevision:  "rev-1",
		Entries: []Entry{{SubjectRef: "ue-a", Name: "Alice", IMSI: "001010000000001"}},
	}); err == nil {
		t.Fatal("expected revision mismatch")
	}
}
